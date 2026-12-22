package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	identitypg "github.com/intelcron/intelcron/internal/identity/adapters/postgres"
	identitycmd "github.com/intelcron/intelcron/internal/identity/app/command"
	intelch "github.com/intelcron/intelcron/internal/intel/adapters/clickhouse"
	intelpg "github.com/intelcron/intelcron/internal/intel/adapters/postgres"
	intelcmd "github.com/intelcron/intelcron/internal/intel/app/command"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
	monitoringpg "github.com/intelcron/intelcron/internal/monitoring/adapters/postgres"
	monitoringdomain "github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/database"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// TestAssetHit runs the Asset hit rule end to end on real PostgreSQL and ClickHouse: the Query's first complete Run
// fires (no baseline) for every Observable of a Tracked Observable type that matches an Asset, naming the most specific
// Asset, in one message; an untracked type, a silenced Asset, a False positive and an Asset newer than the Run fire
// nothing; an Observable seen before its Asset existed fires on the next Run that sees it; each rule fires once per
// Observable.
func TestAssetHit(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	const publicURL = "https://intelcron.example.org"
	cfg := config.Config{SecureCookies: true, PublicURL: publicURL}
	pool, base, chWorkers := startStack(ctx, t, cfg)
	admin, analyst, _, viewer := signedInClients(ctx, t, base, publicURL, func() (string, error) {
		token, _, err := identitycmd.CreateAdmin{Store: identitypg.New(pool), Now: time.Now}.Handle(
			ctx, "Acme CTI", "ada@example.org", "Ada Admin",
		)
		return token, err
	})
	ch, err := database.OpenClickHouse(chWorkers)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ch.Close() }()
	inserter, err := jobs.NewInserter(pool)
	if err != nil {
		t.Fatal(err)
	}

	_, channel := admin.do(
		http.MethodPost,
		"/channels",
		map[string]string{"name": "SOC", "kind": "slack", "target": "#soc"},
	)
	_, query := analyst.do(http.MethodPost, "/queries", map[string]any{
		"name": "Exposed (NL)", "connector": "shodan", "query": "country:NL",
		"schedule": map[string]string{"kind": "preset", "value": "daily"},
	})
	queryID := query["id"].(string)
	if resp, got := analyst.do(http.MethodPost, "/queries/"+queryID+"/alert-rules", map[string]any{
		"type": "asset-hit", "channelId": channel["id"],
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("rule: %d %v", resp.StatusCode, got)
	}
	addAsset := func(body map[string]any) string {
		t.Helper()
		resp, a := analyst.do(http.MethodPost, "/assets", body)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("add %v: %d %v", body, resp.StatusCode, a)
		}
		return a["id"].(string)
	}
	addAsset(map[string]any{"type": "ip-range", "value": "192.0.2.0-192.0.2.255", "organization": "Acme NL"})
	addAsset(map[string]any{"type": "ip", "value": "192.0.2.10", "organization": "Acme DC"})
	domainID := addAsset(map[string]any{"type": "domain", "value": "acme.example", "organization": "Acme Web"})
	if resp, got := analyst.do(http.MethodPost, "/assets/bulk", map[string]any{
		"action": "silence", "ids": []string{domainID},
	}); resp.StatusCode != http.StatusOK {
		t.Fatalf("silence: %d %v", resp.StatusCode, got)
	}

	var orgID string
	if err := pool.QueryRow(ctx, `SELECT org_id::text FROM queries WHERE id = $1`, queryID).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	record := intelcmd.RecordObservables{State: intelch.NewObservableState(ch), Lock: intelpg.NewOrgLocks(pool)}
	runs := monitoringpg.NewRunStore(pool, inserter)
	evaluate := newEvaluateRun(pool, ch, cfg, inserter)
	// startRun stores a Run that started now; finishRun records what it saw, completes and evaluates it.
	startRun := func() string {
		t.Helper()
		var runID string
		const insert = `INSERT INTO runs (org_id, query_id, scheduled_for, status, fetch_complete, results)
			VALUES ($1, $2, now(), 'extracting', true, 5) RETURNING id::text`
		if err := pool.QueryRow(ctx, insert, orgID, queryID).Scan(&runID); err != nil {
			t.Fatal(err)
		}
		return runID
	}
	finishRun := func(runID string, seen ...inteldomain.Observable) {
		t.Helper()
		target := intelcmd.ExtractTarget{RunID: runID, OrgID: orgID, QueryID: queryID, FetchedAt: time.Now()}
		if _, err := record.Handle(ctx, target, seen, nil); err != nil {
			t.Fatal(err)
		}
		if err := runs.CompleteRun(ctx, runID, monitoringdomain.Completion{UniqueObservables: len(seen)}); err != nil {
			t.Fatal(err)
		}
		if _, err := evaluate.Handle(ctx, runID); err != nil {
			t.Fatal(err)
		}
	}
	// fired lists "value → Asset of organization" per Asset hit Alert of a Run.
	fired := func(runID string) []string {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT observable_value || ' → ' || (details->>'assetValue') || ' of ' ||
			(details->>'assetOrganization') FROM alerts WHERE run_id = $1 AND rule_type = 'asset-hit'
			ORDER BY observable_value`, runID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := []string{}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	ip := func(v string) inteldomain.Observable { return inteldomain.Observable{Type: inteldomain.IP, Value: v} }

	// The first complete Run fires: the most specific Asset per Observable; the silenced domain, the IP outside every
	// Asset and the URL on an IP Asset (a Shodan Query tracks IP and port by default) fire nothing.
	run1 := startRun()
	finishRun(run1, ip("192.0.2.10"), ip("192.0.2.77"), ip("198.51.100.1"), ip("203.0.113.5"),
		inteldomain.Observable{Type: inteldomain.Domain, Value: "acme.example"},
		inteldomain.Observable{Type: inteldomain.URL, Value: "http://192.0.2.10:8080/"})
	want := []string{
		"192.0.2.10 → 192.0.2.10 of Acme DC",
		"192.0.2.77 → 192.0.2.0-192.0.2.255 of Acme NL",
	}
	if got := fired(run1); !slices.Equal(got, want) {
		t.Errorf("first Run:\n%v\nwant\n%v", got, want)
	}
	var (
		alerts, more int
		title, table string
	)
	if err := pool.QueryRow(ctx, `SELECT alerts, more, title, table_data::text FROM alert_deliveries
		WHERE run_id = $1`, run1).Scan(&alerts, &more, &title, &table); err != nil {
		t.Fatal(err)
	}
	if alerts != 2 || more != 0 || title != "Asset hit on Exposed (NL)" ||
		!strings.Contains(table, "192.0.2.0 - 192.0.2.255") || !strings.Contains(table, "Acme DC") {
		t.Errorf("one message: %d alerts, %d more, %q, %s", alerts, more, title, table)
	}

	// Seen before their Asset existed: they fire on the next Run that sees them, unless marked a False positive.
	// The Observables that already fired do not fire again.
	if resp, got := analyst.do(http.MethodPost, "/queries/"+queryID+"/false-positives", map[string]any{
		"observables": []map[string]string{{"type": "ip", "value": "203.0.113.5"}}, "reason": "honeypot",
	}); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("mark: %d %v", resp.StatusCode, got)
	}
	addAsset(map[string]any{"type": "ip", "value": "198.51.100.1", "organization": "Acme BE"})
	addAsset(map[string]any{"type": "ip", "value": "203.0.113.5", "organization": "Acme BE"})
	run2 := startRun()
	finishRun(run2, ip("192.0.2.10"), ip("198.51.100.1"), ip("203.0.113.5"))
	if got := fired(run2); !slices.Equal(got, []string{"198.51.100.1 → 198.51.100.1 of Acme BE"}) {
		t.Errorf("second Run: %v", got)
	}

	// An Asset added while a Run runs counts from the next Run.
	run3 := startRun()
	time.Sleep(10 * time.Millisecond)
	addAsset(map[string]any{"type": "ip", "value": "198.18.0.1", "organization": "Acme Lab"})
	finishRun(run3, ip("198.18.0.1"))
	if got := fired(run3); len(got) != 0 {
		t.Errorf("Asset newer than the Run: %v", got)
	}
	run4 := startRun()
	finishRun(run4, ip("198.18.0.1"))
	if got := fired(run4); !slices.Equal(got, []string{"198.18.0.1 → 198.18.0.1 of Acme Lab"}) {
		t.Errorf("next Run: %v", got)
	}

	// Evaluating again changes nothing; the Alerts tab says what matched (everyone reads it).
	if _, err := evaluate.Handle(ctx, run1); err != nil {
		t.Fatal(err)
	}
	var total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM alerts`).Scan(&total); err != nil || total != 4 {
		t.Errorf("Alerts after evaluating again: %d (%v), want 4", total, err)
	}
	resp, page := viewer.do(http.MethodGet, "/queries/"+queryID+"/alerts?status=open", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alerts: %d %v", resp.StatusCode, page)
	}
	var summaries []string
	for _, it := range page["items"].([]any) {
		summaries = append(summaries, it.(map[string]any)["summary"].(string))
	}
	if !slices.Contains(summaries, "192.0.2.77 (IP) matched 192.0.2.0 - 192.0.2.255 of Acme NL") {
		t.Errorf("summaries: %v", summaries)
	}
}
