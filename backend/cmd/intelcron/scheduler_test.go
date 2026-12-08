package main

import (
	"context"
	"sync"
	"testing"
	"time"

	collectionpg "github.com/intelcron/intelcron/internal/collection/adapters/postgres"
	collectionquery "github.com/intelcron/intelcron/internal/collection/app/query"
	monitoringpg "github.com/intelcron/intelcron/internal/monitoring/adapters/postgres"
	monitoringcmd "github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// TestScheduler runs P2 on real PostgreSQL with River: due Queries become queued Runs with a fetch job in the
// same transaction; new Queries, paused Queries and disabled Connectors get no Run; two schedulers at once
// give one Run; downtime gives one catch-up Run; and the real River client elects a leader and schedules.
// The Queries run on an exact CRON, as presets are spread per Query (ADR-0018).
func TestScheduler(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	pool, _ := startAPI(ctx, t, config.Config{SecureCookies: true, PublicURL: "https://intelcron.example.org"})

	var orgID, userID string
	err := pool.QueryRow(ctx, `INSERT INTO organizations (name) VALUES ('Acme CTI') RETURNING id::text`).Scan(&orgID)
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
	newQuery := func(name, connector, status string, next *time.Time) string {
		t.Helper()
		var id string
		err := pool.QueryRow(
			ctx,
			`INSERT INTO queries (org_id, author_id, name, connector, query_string, schedule_kind, schedule,
				tracked_types, status, next_run_at)
			VALUES ($1, $2, $3, $4, 'port:102', 'cron', '0 * * * *', ARRAY['ip','port'], $5, $6) RETURNING id::text`,
			orgID,
			userID,
			name,
			connector,
			status,
			next,
		).Scan(
			&id,
		)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	at := func(h int) *time.Time {
		v := time.Date(2026, 11, 27, h, 0, 0, 0, time.UTC)
		return &v
	}
	now := time.Date(2026, 11, 27, 10, 15, 0, 0, time.UTC)

	due := newQuery("due", "shodan", "active", at(10))
	caughtUp := newQuery("after downtime", "shodan", "active", at(4))
	fresh := newQuery("new", "shodan", "active", nil)
	paused := newQuery("paused", "shodan", "paused", at(9))
	off := newQuery("disabled Connector", "censys", "active", at(10))
	_, err = pool.Exec(
		ctx,
		`INSERT INTO connector_settings (org_id, connector, enabled) VALUES ($1, 'censys', false)`,
		orgID,
	)
	if err != nil {
		t.Fatal(err)
	}

	inserter, err := jobs.NewInserter(pool)
	if err != nil {
		t.Fatal(err)
	}
	schedule := monitoringcmd.ScheduleDueRuns{
		Store:      monitoringpg.NewSchedulerStore(pool, inserter),
		Connectors: connectorStates{collectionquery.ConnectorStates{Store: collectionpg.New(pool)}},
		Now:        func() time.Time { return now },
	}
	// Two schedulers at the same moment (e.g. during a leader change): still one Run per Query.
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if _, err := schedule.Handle(ctx); err != nil {
				t.Errorf("schedule: %v", err)
			}
		})
	}
	wg.Wait()

	runs := func(queryID string) []string {
		t.Helper()
		rows, err := pool.Query(
			ctx,
			`SELECT to_char(scheduled_for AT TIME ZONE 'UTC', 'HH24:MI') || ' ' || status FROM runs
				WHERE query_id = $1 ORDER BY scheduled_for`,
			queryID,
		)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			out = append(out, s)
		}
		return out
	}
	next := func(queryID string) string {
		t.Helper()
		var s *string
		_ = pool.QueryRow(
			ctx,
			`SELECT to_char(next_run_at AT TIME ZONE 'UTC', 'HH24:MI') FROM queries WHERE id = $1`,
			queryID,
		).Scan(
			&s,
		)
		if s == nil {
			return "none"
		}
		return *s
	}
	for name, c := range map[string]struct {
		id, runs, next string
	}{
		"due":                {due, "[10:00 queued]", "11:00"},
		"after downtime":     {caughtUp, "[04:00 queued]", "11:00"},
		"new":                {fresh, "[]", "11:00"},
		"paused":             {paused, "[]", "09:00"},
		"disabled Connector": {off, "[]", "11:00"},
	} {
		if got := runs(c.id); toJSON(got) != toJSON(parse(c.runs)) {
			t.Errorf("%s: Runs %v, want %s", name, got, c.runs)
		}
		if got := next(c.id); got != c.next {
			t.Errorf("%s: next Run %s, want %s", name, got, c.next)
		}
	}
	var fetchJobs int
	err = pool.QueryRow(
		ctx,
		`SELECT count(*) FROM river_job WHERE kind = 'fetch_run' AND args->>'run_id' IN (SELECT id::text FROM runs)`,
	).Scan(
		&fetchJobs,
	)
	if err != nil || fetchJobs != 2 {
		t.Errorf("fetch jobs queued with their Runs: %d %v, want 2", fetchJobs, err)
	}

	// An hour later the first Runs are still queued (no fetch worker yet): those Queries are busy and nothing
	// doubles; the new Query gets its first Run (11:00); the disabled Connector's Query only moves on.
	now = now.Add(time.Hour)
	sum, err := schedule.Handle(ctx)
	if err != nil || sum.Busy != 2 || sum.Queued != 1 || sum.Advanced != 1 || len(runs(due)) != 1 ||
		next(due) != "12:00" ||
		toJSON(runs(fresh)) != `["11:00 queued"]` {
		t.Errorf("an hour later: %+v %v, due %v next %s, new %v", sum, err, runs(due), next(due), runs(fresh))
	}

	// The real River client: leader election, the periodic job on start, the scheduler queue.
	if _, err := pool.Exec(ctx, `UPDATE runs SET status = 'succeeded'`); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(
		ctx,
		`UPDATE queries SET next_run_at = date_trunc('minute', now()) - interval '1 minute' WHERE id = $1`,
		fresh,
	)
	if err != nil {
		t.Fatal(err)
	}
	client, err := newJobsClient(
		backends{pool: pool, cfg: config.Config{Roles: []config.Role{config.RoleScheduler}}},
		time.Hour,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Stop(context.WithoutCancel(ctx)) }()
	deadline := time.Now().Add(30 * time.Second)
	for len(runs(fresh)) < 2 && time.Now().Before(deadline) {
		time.Sleep(250 * time.Millisecond)
	}
	if len(runs(fresh)) != 2 {
		t.Errorf("the River scheduler did not queue a Run for a due Query within 30 s: %v", runs(fresh))
	}
}

// parse turns "[10:00 queued]" into a slice for comparison; "[]" is empty.
func parse(s string) []string {
	s = s[1 : len(s)-1]
	if s == "" {
		return nil
	}
	return []string{s}
}
