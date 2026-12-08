package main

import (
	"context"
	"log/slog"
	"net/http"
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

// TestEvaluation runs E1 end to end on real PostgreSQL and ClickHouse: completing a Run queues evaluate_run; the
// Query's first complete Run is the baseline (no New hit); the next Run fires a New hit per new tracked Observable
// (not a False positive, not seen before) and a Volume change, each rule queueing one message; evaluating again
// changes nothing; a rule newer than the Run does not look back.
func TestEvaluation(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	const publicURL = "https://intelcron.example.org"
	cfg := config.Config{SecureCookies: true, PublicURL: publicURL}
	pool, base, chWorkers := startStack(ctx, t, cfg)
	admin, analyst, other, viewer := signedInClients(ctx, t, base, publicURL, func() (string, error) {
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
		map[string]string{"name": "CTI", "kind": "slack", "target": "#cti"},
	)
	_, query := analyst.do(http.MethodPost, "/queries", map[string]any{
		"name": "S7 (NL)", "connector": "shodan", "query": "port:102", "tlp": "red",
		"schedule": map[string]string{"kind": "preset", "value": "daily"},
	})
	queryID := query["id"].(string)
	rules := "/queries/" + queryID + "/alert-rules"
	for _, body := range []map[string]any{
		{"type": "new-hit", "channelId": channel["id"]},
		{
			"type":      "volume-change",
			"channelId": channel["id"],
			"volume":    map[string]any{"direction": "increase", "unit": "pct", "threshold": 50},
		},
		{"type": "anomaly", "channelId": channel["id"], "sensitivity": "high"},
	} {
		if resp, got := analyst.do(http.MethodPost, rules, body); resp.StatusCode != http.StatusCreated {
			t.Fatalf("rule %v: %d %v", body["type"], resp.StatusCode, got)
		}
	}

	var orgID string
	if err := pool.QueryRow(ctx, `SELECT org_id::text FROM queries WHERE id = $1`, queryID).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	record := intelcmd.RecordObservables{
		State: intelch.NewObservableState(intelch.NewSightings(ch)),
		Lock:  intelpg.NewOrgLocks(pool),
	}
	runs := monitoringpg.NewRunStore(pool, inserter)
	evaluate := newEvaluateRun(pool, ch, cfg, inserter)
	evaluate.Links = newConnectors(cfg, slog.New(slog.DiscardHandler)).links()
	ip := func(v string) inteldomain.Observable { return inteldomain.Observable{Type: inteldomain.IP, Value: v} }
	// refs are the next Run's refs (the Result each Observable was seen in).
	var refs map[inteldomain.Observable]string
	// completeRun stores a Run of results Results that saw these Observables, completes it and evaluates it.
	completeRun := func(at time.Time, results int, seen []inteldomain.Observable) string {
		t.Helper()
		var runID string
		err := pool.QueryRow(ctx, `INSERT INTO runs (org_id, query_id, scheduled_for, status, fetch_complete, results)
			VALUES ($1, $2, $3, 'extracting', true, $4) RETURNING id::text`, orgID, queryID, at, results).Scan(&runID)
		if err != nil {
			t.Fatal(err)
		}
		target := intelcmd.ExtractTarget{RunID: runID, OrgID: orgID, QueryID: queryID, FetchedAt: at}
		if _, err := record.Handle(ctx, target, seen, refs); err != nil {
			t.Fatal(err)
		}
		if err := runs.CompleteRun(ctx, runID, monitoringdomain.Completion{UniqueObservables: len(seen)}); err != nil {
			t.Fatal(err)
		}
		if _, err := evaluate.Handle(ctx, runID); err != nil {
			t.Fatal(err)
		}
		return runID
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// The first complete Run is the baseline: no New hit; no earlier Run for Volume change.
	port := inteldomain.Observable{Type: inteldomain.Port, Value: "102/tcp"}
	run1 := completeRun(
		time.Now().Add(-2*time.Hour),
		10,
		[]inteldomain.Observable{ip("192.0.2.1"), ip("192.0.2.2"), port},
	)
	if n := count(`SELECT count(*) FROM river_job WHERE kind = 'evaluate_run' AND args->>'run_id' = $1`, run1); n != 1 {
		t.Errorf("completing a Run queues evaluate_run: %d", n)
	}
	if n := count(`SELECT count(*) FROM alerts`); n != 0 {
		t.Errorf("baseline Run fired %d Alerts", n)
	}

	// The next Run: .3 is new; .4 is new but a False positive; .2 and the port were seen; the domain is not tracked.
	if resp, got := analyst.do(http.MethodPost, "/queries/"+queryID+"/false-positives", map[string]any{
		"observables": []map[string]string{{"type": "ip", "value": "192.0.2.4"}}, "reason": "cdn", "scope": "query",
	}); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("mark: %d %v", resp.StatusCode, got)
	}
	seen := []inteldomain.Observable{
		ip("192.0.2.2"), ip("192.0.2.3"), ip("192.0.2.4"), port, {Type: inteldomain.Domain, Value: "plc.example.org"},
	}
	refs = map[inteldomain.Observable]string{ip("192.0.2.2"): "scan-2b"}
	run2 := completeRun(time.Now().Add(-time.Hour), 30, seen)
	refs = nil
	// The state keeps each Observable's last ref, for its platform link: .2 takes the Run's, the port keeps none.
	for value, want := range map[string]string{"192.0.2.2": "scan-2b", "102/tcp": ""} {
		var got string
		err := ch.QueryRow(ctx, `SELECT last_ref FROM query_observable_state FINAL
			WHERE org_id = toUUID(?) AND query_id = toUUID(?) AND value = ?`, orgID, queryID, value).Scan(&got)
		if err != nil || got != want {
			t.Errorf("last ref of %s: %q %v, want %q", value, got, err, want)
		}
	}
	var newHits []string
	rows, err := pool.Query(
		ctx,
		`SELECT observable_value FROM alerts WHERE rule_type = 'new-hit' AND run_id = $1`,
		run2,
	)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var v string
		_ = rows.Scan(&v)
		newHits = append(newHits, v)
	}
	rows.Close()
	if strings.Join(newHits, ",") != "192.0.2.3" {
		t.Errorf("New hits: %v, want only 192.0.2.3", newHits)
	}
	var details string
	err = pool.QueryRow(
		ctx,
		`SELECT details::text FROM alerts WHERE rule_type = 'volume-change' AND run_id = $1`,
		run2,
	).Scan(
		&details,
	)
	if err != nil || details != `{"current": 30, "previous": 10, "changePct": 200}` {
		t.Errorf("Volume change: %s %v", details, err)
	}
	if n := count(`SELECT count(*) FROM alerts WHERE rule_type = 'anomaly'`); n != 0 {
		t.Errorf("Anomaly while learning: %d", n)
	}
	var title, tlp, link, platformLink string
	var heading, meta string
	var tableRows int
	err = pool.QueryRow(
		ctx,
		`SELECT d.title, d.heading, d.meta, d.tlp, jsonb_array_length(d.table_data->'rows'), d.link,
		d.table_data->'rows'->0->3->>'link'
		FROM alert_deliveries d JOIN alert_rules r ON r.id = d.rule_id
		WHERE d.run_id = $1 AND r.type = 'new-hit'`,
		run2,
	).Scan(
		&title,
		&heading,
		&meta,
		&tlp,
		&tableRows,
		&link,
		&platformLink,
	)
	if err != nil || title != "New hit on S7 (NL)" || heading != "S7 (NL)" || !strings.HasPrefix(meta, "tlp:red, ") ||
		tlp != "TLP:RED" || tableRows != 1 || link != publicURL+"/queries/"+queryID+"/overview" ||
		platformLink != "https://www.shodan.io/host/192.0.2.3" {
		t.Errorf(
			"New hit message: %q %q %q %q %d %q %q %v",
			title, heading, meta, tlp, tableRows, link, platformLink, err,
		)
	}
	if n := count(`SELECT count(*) FROM alert_deliveries WHERE run_id = $1`, run2); n != 2 {
		t.Errorf("one message per rule that fired: %d", n)
	}
	if n := count(`SELECT count(*) FROM river_job WHERE kind = 'send_alert'`); n != 2 {
		t.Errorf("send_alert jobs: %d", n)
	}

	// Evaluating again changes nothing; a rule added after the Run does not look back.
	resp, _ := analyst.do(http.MethodPost, rules, map[string]any{"type": "new-hit", "channelId": channel["id"]})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("late rule: %d", resp.StatusCode)
	}
	if _, err := evaluate.Handle(ctx, run2); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM alerts`); n != 2 {
		t.Errorf("Alerts after evaluating again: %d, want 2", n)
	}
	if n := count(`SELECT count(*) FROM alert_deliveries`); n != 2 {
		t.Errorf("deliveries after evaluating again: %d, want 2", n)
	}

	// A later Run that sees .3 again fires no second New hit for it (once per rule and Observable).
	completeRun(time.Now(), 31, []inteldomain.Observable{ip("192.0.2.3"), ip("192.0.2.5")})
	if n := count(`SELECT count(*) FROM alerts WHERE observable_value = '192.0.2.3'`); n != 1 {
		t.Errorf("192.0.2.3 fired %d times", n)
	}
	if n := count(`SELECT count(*) FROM alerts WHERE observable_value = '192.0.2.5'`); n != 2 {
		t.Errorf("192.0.2.5 on both New hit rules: %d", n)
	}

	// E2: the Alerts API. 4 Alerts: run 2's New hit and Volume change, run 3's New hit on both New hit rules.
	alertsURL := "/queries/" + queryID + "/alerts"
	resp, list := viewer.do(http.MethodGet, alertsURL, nil)
	if resp.StatusCode != http.StatusOK || list["total"] != 4.0 || list["open"] != 4.0 ||
		len(list["items"].([]any)) != 4 {
		t.Fatalf("Viewer lists Alerts: %d %v", resp.StatusCode, list)
	}
	newest := list["items"].([]any)[0].(map[string]any)
	if newest["status"] != "open" || newest["delivery"].(map[string]any)["status"] != "queued" ||
		!strings.Contains(newest["summary"].(string), "192.0.2.5 (IP) seen for the first time") {
		t.Errorf("newest Alert: %v", newest)
	}
	var volume map[string]any
	for _, it := range list["items"].([]any) {
		if a := it.(map[string]any); a["type"] == "volume-change" {
			volume = a
		}
	}
	if volume == nil || volume["observable"] != nil ||
		volume["summary"] != "Results rose from 10 to 30 (+200%) since the previous Run" {
		t.Errorf("Volume change Alert: %v", volume)
	}
	if resp, _ := viewer.do(http.MethodGet, alertsURL+"?pageSize=500", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("page size 500: %d, want 400", resp.StatusCode)
	}
	_, page := viewer.do(http.MethodGet, alertsURL+"?pageSize=1&page=2", nil)
	if len(page["items"].([]any)) != 1 || page["total"] != 4.0 {
		t.Errorf("page 2 of 1: %v", page)
	}

	ack := alertsURL + "/acknowledge"
	for name, c := range map[string]*client{"another Analyst": other, "Viewer": viewer} {
		if resp, _ := c.do(http.MethodPost, ack, map[string]any{"all": true}); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s acknowledges: %d, want 403", name, resp.StatusCode)
		}
	}
	if resp, body := analyst.do(http.MethodPost, ack, map[string]any{}); resp.StatusCode != http.StatusBadRequest ||
		!strings.Contains(toJSON(body), `"pointer":"/alertIds"`) {
		t.Errorf("nothing chosen: %d %v", resp.StatusCode, body)
	}
	resp, done := analyst.do(http.MethodPost, ack, map[string]any{"alertIds": []string{newest["id"].(string)}})
	if resp.StatusCode != http.StatusOK || done["acknowledged"] != 1.0 {
		t.Errorf("acknowledge one: %d %v", resp.StatusCode, done)
	}
	_, acked := viewer.do(http.MethodGet, alertsURL+"?status=acknowledged", nil)
	if items := acked["items"].([]any); len(items) != 1 || acked["open"] != 3.0 ||
		items[0].(map[string]any)["acknowledgedBy"].(map[string]any)["displayName"] != "ana" {
		t.Errorf("acknowledged: %v", acked)
	}
	if _, done := admin.do(http.MethodPost, ack, map[string]any{"all": true}); done["acknowledged"] != 3.0 {
		t.Errorf("Admin acknowledges the rest: %v", done)
	}
	_, open := viewer.do(http.MethodGet, alertsURL+"?status=open", nil)
	if open["total"] != 0.0 || open["open"] != 0.0 {
		t.Errorf("no open Alerts left: %v", open)
	}

	// Anomaly is learning: 3 complete Runs of the 14 it needs.
	_, rulesList := viewer.do(http.MethodGet, rules, nil)
	for _, it := range rulesList["items"].([]any) {
		r := it.(map[string]any)
		want := "null"
		if r["type"] == "anomaly" {
			want = `{"needed":14,"runs":3}`
		}
		if got := toJSON(r["learning"]); got != want {
			t.Errorf("%s learning: %s, want %s", r["type"], got, want)
		}
	}
}
