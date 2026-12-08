package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/database"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// TestFetchRun runs the Run pipeline end to end on real PostgreSQL, ClickHouse and River with a fake, paged
// Shodan. P3: a queued Run's fetch job is worked by the worker role, pages are stored in ClickHouse one insert
// per page, the Run stops at the Query's Max results (capped) and records the quota measured on the platform.
// P4: the extract job stores the Run's Observable sightings and completes it with unique and new Observables; the
// next Run of the Query finds the same Observables and none new. A Run whose page keeps failing ends failed and
// partial, and is never extracted.
func TestFetchRun(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	const shodanKey = "shodan-env-key-1234"
	t.Setenv("SHODAN_API_KEY", shodanKey)

	const total = 250
	var credits atomic.Int32
	credits.Store(100)
	fakeShodan := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != shodanKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api-info":
			_, _ = fmt.Fprintf(
				w,
				`{"plan":"dev","query_credits":%d,"usage_limits":{"query_credits":100}}`,
				credits.Load(),
			)
		case "/shodan/host/search":
			if strings.Contains(r.URL.Query().Get("query"), "broken") && r.URL.Query().Get("page") == "2" {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			credits.Add(-1)
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			var matches []string
			for i := (page - 1) * 100; i < min(page*100, total); i++ {
				matches = append(
					matches,
					fmt.Sprintf(`{"ip_str":"198.51.%d.%d","port":102,"transport":"tcp"}`, i/256, i%256),
				)
			}
			_, _ = fmt.Fprintf(w, `{"total":%d,"matches":[%s]}`, total, strings.Join(matches, ","))
		}
	}))
	defer fakeShodan.Close()
	cfg := config.Config{SecureCookies: true, PublicURL: "https://intelcron.example.org", ShodanBaseURL: fakeShodan.URL,
		Roles: []config.Role{config.RoleWorker}}
	pool, _, chWorkers := startStack(ctx, t, cfg)
	ch, err := database.OpenClickHouse(chWorkers)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ch.Close() }()

	var orgID, userID string
	err = pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('Acme CTI') RETURNING id::text`).Scan(&orgID)
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(
		ctx,
		`INSERT INTO users (org_id, email, display_name, role) VALUES ($1, 'ana@example.org', 'Ana', 'analyst')
			RETURNING id::text`,
		orgID,
	).Scan(
		&userID,
	)
	if err != nil {
		t.Fatal(err)
	}
	inserter, err := jobs.NewInserter(pool)
	if err != nil {
		t.Fatal(err)
	}
	// queueRun creates a Query and a queued Run with its fetch job in one transaction, as the scheduler does.
	queueRun := func(name, queryString string, maxResults int) (string, string) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		var queryID, runID string
		err = tx.QueryRow(
			ctx,
			`INSERT INTO queries (org_id, author_id, name, connector, query_string, schedule_kind, schedule,
				tracked_types, status, max_results)
			VALUES ($1, $2, $3, 'shodan', $4, 'preset', 'hourly', ARRAY['ip','port'], 'active', $5) RETURNING id::text`,
			orgID,
			userID,
			name,
			queryString,
			maxResults,
		).Scan(
			&queryID,
		)
		if err != nil {
			t.Fatal(err)
		}
		err = tx.QueryRow(
			ctx,
			`INSERT INTO runs (org_id, query_id, scheduled_for) VALUES ($1, $2, now()) RETURNING id::text`,
			orgID,
			queryID,
		).Scan(
			&runID,
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := inserter.InsertTx(ctx, tx, jobs.FetchRunArgs{RunID: runID}, nil); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return queryID, runID
	}
	s7, capped := queueRun("Siemens S7 in NL", "port:102 country:NL", 150)

	client, err := newJobsClient(backends{pool: pool, ch: ch, cfg: cfg}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Stop(context.WithoutCancel(ctx)) }()

	type runRow struct {
		Status         string
		Pages, Results int
		Capped         bool
		Total          *int
		Quota          int
		Partial        bool
		FailedPage     *int
		Reason         *string
		Unique, New    int
	}
	waitFor := func(runID string, statuses ...string) runRow {
		t.Helper()
		var r runRow
		deadline := time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			if err := pool.QueryRow(
				ctx,
				`SELECT status, pages_done, results, capped, total_available, quota_used, partial, failed_page,
					error_reason, unique_observables, new_observables FROM runs WHERE id = $1`,
				runID,
			).
				Scan(
					&r.Status,
					&r.Pages,
					&r.Results,
					&r.Capped,
					&r.Total,
					&r.Quota,
					&r.Partial,
					&r.FailedPage,
					&r.Reason,
					&r.Unique,
					&r.New,
				); err != nil {
				t.Fatal(err)
			}
			for _, s := range statuses {
				if r.Status == s {
					return r
				}
			}
			time.Sleep(250 * time.Millisecond)
		}
		t.Fatalf("Run %s still %s after 60 s", runID, r.Status)
		return r
	}

	// Max results 150 of 250 available: two pages (the second cut to 50), capped, two credits used. Then
	// extracted: 150 IPs and one open port (102/tcp), all new and all of the Tracked Observable types.
	r := waitFor(capped, "succeeded", "failed", "skipped")
	if r.Status != "succeeded" || r.Pages != 2 || r.Results != 150 || !r.Capped || r.Total == nil ||
		*r.Total != total ||
		r.Quota != 2 ||
		r.Unique != 151 ||
		r.New != 151 {
		t.Errorf("capped Run: %+v", r)
	}
	var stored, pages uint64
	err = ch.QueryRow(
		ctx,
		`SELECT count(), uniqExact(page) FROM raw_results WHERE run_id = toUUID(?)`,
		capped,
	).Scan(
		&stored,
		&pages,
	)
	if err != nil || stored != 150 || pages != 2 {
		t.Errorf("raw Results in ClickHouse: %d on %d pages (%v), want 150 on 2", stored, pages, err)
	}
	sightings := func(runID string) uint64 {
		t.Helper()
		var n uint64
		err := ch.QueryRow(ctx, `SELECT count() FROM observable_sightings WHERE run_id = toUUID(?)`, runID).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := sightings(capped); n != 151 {
		t.Errorf("sightings of the Run: %d, want 151", n)
	}
	var queryObservables, orgObservables uint64
	err = ch.QueryRow(
		ctx,
		`SELECT count() FROM query_observable_state FINAL WHERE query_id = toUUID(?)`,
		s7,
	).Scan(
		&queryObservables,
	)
	if err != nil || queryObservables != 151 {
		t.Errorf("query_observable_state: %d (%v), want 151", queryObservables, err)
	}
	err = ch.QueryRow(
		ctx,
		`SELECT count() FROM org_observable_state FINAL WHERE org_id = toUUID(?)`,
		orgID,
	).Scan(
		&orgObservables,
	)
	if err != nil || orgObservables != 151 {
		t.Errorf("org_observable_state: %d (%v), want 151", orgObservables, err)
	}

	// The next Run of the same Query gets the same Results: the same Observables, none new.
	var nextRun string
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	err = tx.QueryRow(
		ctx,
		`INSERT INTO runs (org_id, query_id, scheduled_for) VALUES ($1, $2, now() + interval '1 hour')
			RETURNING id::text`,
		orgID,
		s7,
	).Scan(
		&nextRun,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inserter.InsertTx(ctx, tx, jobs.FetchRunArgs{RunID: nextRun}, nil); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	r = waitFor(nextRun, "succeeded", "failed", "skipped")
	if r.Status != "succeeded" || r.Unique != 151 || r.New != 0 {
		t.Errorf("next Run: %+v", r)
	}

	// Page 2 keeps failing (HTTP 502): after its retries the Run fails, partial, naming the page.
	_, broken := queueRun("broken", "port:102 broken", 1000)
	r = waitFor(broken, "failed", "extracting", "skipped")
	if r.Status != "failed" || !r.Partial || r.FailedPage == nil || *r.FailedPage != 2 || r.Reason == nil ||
		!strings.Contains(*r.Reason, "page 2") {
		t.Errorf("failing page: %+v reason %v", r, r.Reason)
	}
	if n := sightings(broken); n != 0 {
		t.Errorf("a failed Run is never extracted: %d sightings", n)
	}
}
