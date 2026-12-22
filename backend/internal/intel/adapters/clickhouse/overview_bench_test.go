package clickhouse_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	intelch "github.com/intelcron/intelcron/internal/intel/adapters/clickhouse"
	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/database"
	"github.com/intelcron/intelcron/internal/platform/migrate"
)

// benchQueries: 300 Queries over 4 Connectors and 6 Labels (some with two), tracking their Connector's default types
// (only those match an Asset).
type benchQueries struct{}

func (benchQueries) Queries(context.Context) ([]query.QueryInfo, error) {
	out := make([]query.QueryInfo, 300)
	connectors := []string{"shodan", "censys", "urlscan", "virustotal"}
	tracked := [][]string{{"ip", "port"}, {"ip", "port"}, {"url", "domain"}, {"hash"}}
	labels := []string{"NL", "OT", "Ransomware", "ICS", "DE", "Finance"}
	for i := range out {
		ls := []string{labels[i%6]}
		if i%5 == 0 {
			ls = append(ls, labels[(i+1)%6])
		}
		out[i] = query.QueryInfo{
			ID:           benchQueryID(i),
			Name:         fmt.Sprintf("Q%d", i),
			Connector:    connectors[i%4],
			Labels:       ls,
			TrackedTypes: tracked[i%4],
		}
	}
	return out, nil
}

func (benchQueries) DeletedQueries(context.Context) ([]query.QueryInfo, error) { return nil, nil }

func benchQueryID(i int) string { return fmt.Sprintf("019c0000-0000-7000-8000-%012d", i) }

const benchOrg = "019c0000-0000-7000-8000-000000000001"

// TestOverviewAt10MillionObservables times the Observables overview (ADR-0013, PRODUCT.md performance target: under 1 s
// at 10 million Observables on the minimum setup) against a real ClickHouse. Opt-in, as it loads 10 million rows:
//
//	INTELCRON_CLICKHOUSE_HOST=localhost INTELCRON_CLICKHOUSE_USER=intelcron INTELCRON_CLICKHOUSE_PASSWORD=intelcron \
//	INTELCRON_CLICKHOUSE_DATABASE=intelcron_bench INTELCRON_BENCH=1 \
//	  go test -run TestOverviewAt10MillionObservables -v ./internal/intel/adapters/clickhouse/
//
// It creates and drops the database INTELCRON_CLICKHOUSE_DATABASE names; point it at the dev ClickHouse (`task up`),
// which has the low-memory settings of the minimum setup.
func TestOverviewAt10MillionObservables(t *testing.T) {
	if os.Getenv("INTELCRON_BENCH") == "" {
		t.Skip("set INTELCRON_BENCH=1 and INTELCRON_CLICKHOUSE_* to run the 10 million Observable benchmark")
	}
	settings, err := config.ClickHouseSettings(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	dbName := settings.Database
	adminSettings := settings
	adminSettings.Database = "default"
	admin, err := database.OpenClickHouse(adminSettings)
	if err != nil {
		t.Fatal(err)
	}
	// A cleanup, not a defer: cleanups run after the test function returns, so a deferred Close would shut the
	// connection before the cleanup below drops the database. Registered first, it runs last.
	t.Cleanup(func() { _ = admin.Close() })
	if err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+dbName+" SYNC"); err != nil {
		t.Fatal(err)
	}
	if err := admin.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("INTELCRON_BENCH_KEEP") == "" {
		t.Cleanup(func() { _ = admin.Exec(context.WithoutCancel(ctx), "DROP DATABASE IF EXISTS "+dbName+" SYNC") })
	}

	sqlDB := database.OpenClickHouseDB(settings)
	defer func() { _ = sqlDB.Close() }()
	if err := migrate.ClickHouse(ctx, sqlDB, settings, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	ch, err := database.OpenClickHouse(settings)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ch.Close() }()

	// 10 million Observables (half IPs, then ports, domains, URLs), found by one or two of the 300 Queries, last
	// observed over the past year; 1,000 False positive marks.
	start := time.Now()
	for c := range 5 {
		if err := ch.Exec(ctx, fmt.Sprintf(`INSERT INTO org_observable_state
SELECT toUUID('%s'), type, value, ts - toIntervalDay(30), ts, qs, toUInt16(length(qs)), now64(6) FROM (
    SELECT number AS n,
        multiIf(n %% 10 < 5, 'ip', n %% 10 < 8, 'port', n %% 10 < 9, 'domain', 'url') AS type,
        multiIf(type = 'ip', IPv4NumToString(toUInt32(3000000000 + n)), type = 'port', concat(toString(n), '/tcp'),
                type = 'domain', concat('host', toString(n), '.example.org'),
                concat('https://site', toString(n), '.example.org/login')) AS value,
        now64(3) - toIntervalSecond(cityHash64(n) %% 31536000) AS ts,
        arrayMap(x -> toUUID(concat('019c0000-0000-7000-8000-', leftPad(toString(x), 12, '0'))),
                 if(n %% 5 < 2, [n %% 300, (n + 7) %% 300], [n %% 300])) AS qs
    FROM numbers(%d, 2000000))`, benchOrg, c*2_000_000)); err != nil {
			t.Fatal(err)
		}
	}
	if err := ch.Exec(ctx, fmt.Sprintf(`INSERT INTO false_positives
SELECT toUUID('%s'), 'ip', IPv4NumToString(toUInt32(3000000000 + number * 10)),
       if(number %% 3 = 0, toUUID('00000000-0000-0000-0000-000000000000'),
          toUUID(concat('019c0000-0000-7000-8000-', leftPad(toString((number * 10) %% 300), 12, '0')))),
       'cdn', 0, now64(6) FROM numbers(1000)`, benchOrg)); err != nil {
		t.Fatal(err)
	}
	// Asset matches (ADR-0021): every 20th IP (250,000, as ranges of about 80,000 Assets would give) and every 50th
	// domain (20,000).
	if err := ch.Exec(ctx, fmt.Sprintf(`INSERT INTO asset_matches
SELECT toUUID('%[1]s'), 'ip', IPv4NumToString(toUInt32(3000000000 + n)),
       toUUID(concat('019c0001-0000-7000-8000-', leftPad(toString(intDiv(n, 2000)), 12, '0'))), 0, now64(6)
FROM (SELECT number * 20 AS n FROM numbers(500000))
UNION ALL
SELECT toUUID('%[1]s'), 'domain', concat('host', toString(n), '.example.org'),
       toUUID(concat('019c0002-0000-7000-8000-', leftPad(toString(n), 12, '0'))), 0, now64(6)
FROM (SELECT number * 10 + 8 AS n FROM numbers(1000000)) WHERE intDiv(n, 10) %% 50 = 0`, benchOrg)); err != nil {
		t.Fatal(err)
	}
	t.Logf("loaded 10 million Observables and their Asset matches in %s", time.Since(start).Round(time.Second))

	list := query.ListOrgObservables{
		Queries: benchQueries{},
		Store:   intelch.NewOrgObservables(ch),
		Assets:  intelch.NewAssetMatches(ch),
		Now:     time.Now,
	}
	signedIn := auth.WithPrincipal(ctx, auth.Principal{UserID: "u", OrgID: benchOrg, Role: auth.RoleViewer})
	for _, req := range []struct {
		name string
		r    query.OrgObservableRequest
	}{
		{"default page (last observed first, False positives hidden)", query.OrgObservableRequest{}},
		{"sorted by Queries, page 200", query.OrgObservableRequest{Sort: "queries.desc", Page: 200}},
		{
			"filtered: Connector + Label + type",
			query.OrgObservableRequest{Connectors: "shodan", Labels: "NL", Types: "ip"},
		},
		{"search a URL (type url)", query.OrgObservableRequest{Q: "site12345", Types: "url"}},
		{"search an IP (type ip)", query.OrgObservableRequest{Q: "178.209.1", Types: "ip"}},
		{"only False positives", query.OrgObservableRequest{FP: "only"}},
		{"matches an Asset", query.OrgObservableRequest{Asset: "match"}},
		{
			"matches an Asset + Connector + Label",
			query.OrgObservableRequest{Asset: "match", Connectors: "shodan", Labels: "NL"},
		},
	} {
		var best time.Duration
		var page query.OrgObservablePage
		for range 3 { // the best of three: the first run warms the caches
			began := time.Now()
			if page, err = list.Handle(signedIn, req.r); err != nil {
				t.Fatalf("%s: %v", req.name, err)
			}
			if d := time.Since(began); best == 0 || d < best {
				best = d
			}
		}
		t.Logf(
			"%-60s %6d ms  (total %d, False positives %d, matching an Asset %d)",
			req.name,
			best.Milliseconds(),
			page.Total,
			page.FalsePositives,
			page.AssetMatches,
		)
		if best > time.Second {
			t.Errorf("%s: %s, want under 1 s (PRODUCT.md performance target)", req.name, best)
		}
	}
	// A Unified view of 10 member Queries with 300,000 Observables each (3 million rows, a third shared with the next
	// member), read at request time from query_observable_state (U2). Logged only: there is no target yet.
	start = time.Now()
	if err := ch.Exec(
		ctx,
		fmt.Sprintf(
			`INSERT INTO query_observable_state
    (org_id, query_id, type, value, first_seen, last_seen, first_run, last_run, runs_seen, version)
SELECT toUUID('%s'), toUUID(concat('019c0000-0000-7000-8000-', leftPad(toString(m), 12, '0'))), 'ip',
       IPv4NumToString(toUInt32(3000000000 + m * 200000 + n)), now64(3) - toIntervalDay(n %% 60), now64(3),
       toUUID('019c0000-0000-7000-8000-0000000000aa'), toUUID('019c0000-0000-7000-8000-0000000000aa'), 1, now64(3)
FROM (SELECT number %% 10 AS m, intDiv(number, 10) AS n FROM numbers(3000000))`,
			benchOrg,
		),
	); err != nil {
		t.Fatal(err)
	}
	t.Logf("loaded a 10-member view with 3 million Observable rows in %s", time.Since(start).Round(time.Second))
	members := make([]domain.ViewMember, 10)
	for i := range members {
		members[i] = domain.ViewMember{QueryID: benchQueryID(i), Name: fmt.Sprintf("Q%d", i), Connector: "shodan",
			TrackedTypes: []string{"ip", "port"}, AddedAt: time.Now().Add(-24 * time.Hour)}
	}
	views := intelch.NewViewObservables(ch)
	timed := func(name string, f func() error) {
		var best time.Duration
		for range 3 {
			began := time.Now()
			if err := f(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if d := time.Since(began); best == 0 || d < best {
				best = d
			}
		}
		t.Logf("%-60s %6d ms", name, best.Milliseconds())
	}
	ipOnly := []domain.ObservableType{domain.IP}
	timed("view Observables: first page (last seen first) and count", func() error {
		_, _, err := views.ListViewObservables(
			ctx,
			benchOrg,
			members,
			domain.ViewObservableFilter{
				Types:      ipOnly,
				FP:         domain.FPHide,
				SortField:  "lastSeen",
				Descending: true,
				Limit:      50,
			},
		)
		return err
	})
	timed("view Observables: matching an Asset, first page and count", func() error {
		_, _, err := views.ListViewObservables(
			ctx,
			benchOrg,
			members,
			domain.ViewObservableFilter{
				Types:      ipOnly,
				FP:         domain.FPHide,
				AssetMatch: true,
				SortField:  "lastSeen",
				Descending: true,
				Limit:      50,
			},
		)
		return err
	})
	timed("view Observables: facets", func() error {
		_, _, err := views.ViewObservableFacets(ctx, benchOrg, members, ipOnly, domain.FPHide)
		return err
	})
	timed("view summary (key numbers, who found what)", func() error {
		_, err := views.ViewSummary(ctx, benchOrg, members, ipOnly, time.Now().Add(-7*24*time.Hour))
		return err
	})
	timed("overview counts for this view", func() error {
		_, err := views.ViewObservableCounts(
			ctx,
			benchOrg,
			[]domain.ViewFacts{{ID: "019c0000-0000-7000-8000-0000000000bb", Members: members}},
		)
		return err
	})

	var peak uint64
	if err := ch.QueryRow(ctx, `SELECT max(memory_usage) FROM system.query_log
WHERE current_database = ? AND type = 'QueryFinish' AND event_time >= now() - 600 AND query_kind = 'Select'`,
		dbName).Scan(&peak); err == nil {
		t.Logf("largest memory use of one overview query: %d MiB", peak>>20)
	}
}
