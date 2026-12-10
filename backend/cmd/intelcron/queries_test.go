package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"

	identitypg "github.com/intelcron/intelcron/internal/identity/adapters/postgres"
	identitycmd "github.com/intelcron/intelcron/internal/identity/app/command"
	intelch "github.com/intelcron/intelcron/internal/intel/adapters/clickhouse"
	intelpg "github.com/intelcron/intelcron/internal/intel/adapters/postgres"
	intelcmd "github.com/intelcron/intelcron/internal/intel/app/command"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
	intelports "github.com/intelcron/intelcron/internal/intel/ports"
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/database"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// TestQueriesAndFolders runs Q1 end to end on real databases: Organization-wide Folders, creating Queries
// (validation, defaults, roles), the overview with filters, sort and facets, one Query, the tree and the
// Schedule preview.
func TestQueriesAndFolders(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	const publicURL = "https://intelcron.example.org"
	pool, base, chWorkers := startStack(ctx, t, config.Config{SecureCookies: true, PublicURL: publicURL})
	anon := &client{t: t, base: base}
	pw := "correct horse battery staple"

	token, _, err := identitycmd.CreateAdmin{
		Store: identitypg.New(pool),
		Now:   time.Now,
	}.Handle(
		ctx,
		"Acme CTI",
		"ada@example.org",
		"Ada Admin",
	)
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(email, setupToken string) *client {
		t.Helper()
		resp, _ := anon.do(http.MethodPost, "/password-setup", map[string]string{"token": setupToken, "password": pw})
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("password for %s: %d", email, resp.StatusCode)
		}
		resp, _ = anon.do(http.MethodPost, "/sessions", map[string]string{"email": email, "password": pw})
		return &client{t: t, base: base, cookie: strings.SplitN(resp.Header.Get("Set-Cookie"), ";", 2)[0]}
	}
	admin := signIn("ada@example.org", token)
	invite := func(email, role string) *client {
		t.Helper()
		_, body := admin.do(
			http.MethodPost,
			"/users",
			map[string]string{"email": email, "displayName": strings.Split(email, "@")[0], "role": role},
		)
		url := body["setupLink"].(map[string]any)["url"].(string)
		return signIn(email, strings.TrimPrefix(url, publicURL+"/setup-password#token="))
	}
	analyst := invite("ana@example.org", "analyst")
	viewer := invite("vic@example.org", "viewer")

	// Folders: Organization-wide, nestable, unique names per parent; not for Viewers.
	resp, ot := analyst.do(http.MethodPost, "/folders", map[string]string{"name": " OT Devices "})
	if resp.StatusCode != http.StatusCreated || ot["name"] != "OT Devices" || ot["parentId"] != nil {
		t.Fatalf("create Folder: %d %v", resp.StatusCode, ot)
	}
	resp, plc := admin.do(http.MethodPost, "/folders", map[string]any{"name": "PLCs", "parentId": ot["id"]})
	if resp.StatusCode != http.StatusCreated || plc["parentId"] != ot["id"] {
		t.Fatalf("sub-Folder: %d %v", resp.StatusCode, plc)
	}
	resp, _ = admin.do(
		http.MethodPost,
		"/folders",
		map[string]string{"name": "ot devices"},
	)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("same name, same parent: %d, want 409", resp.StatusCode)
	}
	resp, _ = viewer.do(
		http.MethodPost,
		"/folders",
		map[string]string{"name": "Mine"},
	)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer creates a Folder: %d", resp.StatusCode)
	}

	// Creating Queries: validation with pointers, Connector defaults, author from the session.
	resp, body := analyst.do(http.MethodPost, "/queries", map[string]any{
		"name":      "S7",
		"connector": "shodan",
		"query":     "port:102",
		"schedule":  map[string]string{"kind": "cron", "value": "61 * * * *"},
	})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(toJSON(body), `"pointer":"/schedule"`) {
		t.Errorf("bad CRON: %d %v", resp.StatusCode, body)
	}
	resp, s7 := analyst.do(http.MethodPost, "/queries", map[string]any{
		"name":      " S7comm on port 102 (NL) ",
		"connector": "shodan",
		"query":     `port:102 "Siemens" country:NL`,
		"schedule": map[string]string{
			"kind":  "preset",
			"value": "every-6-hours",
		},
		"labels":   []string{"OT", " ot", "NL"},
		"folderId": plc["id"],
	})
	if resp.StatusCode != http.StatusCreated || s7["name"] != "S7comm on port 102 (NL)" || s7["description"] != "" ||
		toJSON(s7["trackedTypes"]) != `["ip","port"]` ||
		toJSON(s7["labels"]) != `["OT","NL"]` ||
		s7["status"] != "active" ||
		s7["folderId"] != plc["id"] ||
		s7["author"].(map[string]any)["displayName"] != "ana" ||
		s7["maxResults"] != 100.0 ||
		s7["confidence"] != "medium" ||
		s7["tlp"] != "amber" {
		t.Fatalf("create Query: %d %v", resp.StatusCode, s7)
	}
	resp, body = analyst.do(http.MethodPost, "/queries", map[string]any{
		"name": "too many", "connector": "shodan", "query": "port:102", "maxResults": 100001,
		"schedule": map[string]string{"kind": "preset", "value": "daily"},
	})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(toJSON(body), `"pointer":"/maxResults"`) {
		t.Errorf("Max results above 100,000: %d %v", resp.StatusCode, body)
	}
	resp, _ = admin.do(http.MethodPost, "/queries", map[string]any{
		"name": "Danfoss AK-SM", "connector": "shodan", "query": `http.title:"Danfoss"`, "status": "paused",
		"schedule": map[string]string{"kind": "cron", "value": "0 6 * * 1-5"}, "labels": []string{"NL"},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second Query: %d", resp.StatusCode)
	}
	resp, _ = viewer.do(
		http.MethodPost,
		"/queries",
		map[string]any{
			"name":      "x",
			"connector": "shodan",
			"query":     "x",
			"schedule":  map[string]string{"kind": "preset", "value": "daily"},
		},
	)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer creates a Query: %d", resp.StatusCode)
	}

	// The overview: everybody sees all Queries; filters, sort and facets.
	resp, list := viewer.do(http.MethodGet, "/queries?sort=name.asc", nil)
	if resp.StatusCode != http.StatusOK || list["total"] != 2.0 ||
		list["items"].([]any)[0].(map[string]any)["name"] != "Danfoss AK-SM" {
		t.Fatalf("list: %d %v", resp.StatusCode, list)
	}
	facets := list["facets"].(map[string]any)
	if toJSON(facets["labels"]) != `[{"count":2,"label":"NL","value":"NL"},{"count":1,"label":"OT","value":"OT"}]` ||
		len(
			facets["authors"].([]any),
		) != 2 || toJSON(facets["connectors"]) != `[{"count":2,"label":"shodan","value":"shodan"}]` {
		t.Errorf("facets: %v", facets)
	}
	for q, want := range map[string]float64{
		"?status=paused": 1, "?label=OT": 1, "?label=OT,NL": 2, "?q=siemens": 1, "?connector=censys": 0,
		"?folder=" + plc["id"].(string): 1, "?author=" + s7["author"].(map[string]any)["id"].(string): 1,
	} {
		if _, body := viewer.do(http.MethodGet, "/queries"+q, nil); body["total"] != want {
			t.Errorf("filter %s: total %v, want %v", q, body["total"], want)
		}
	}
	if resp, _ = viewer.do(http.MethodGet, "/queries?sort=random", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown sort: %d, want 400", resp.StatusCode)
	}

	// One Query, the tree, the Schedule preview.
	resp, body = viewer.do(
		http.MethodGet,
		"/queries/"+s7["id"].(string),
		nil,
	)
	if resp.StatusCode != http.StatusOK ||
		body["name"] != s7["name"] {
		t.Errorf("get: %d %v", resp.StatusCode, body)
	}
	resp, _ = viewer.do(
		http.MethodGet,
		"/queries/0190a000-0000-7000-8000-000000000000",
		nil,
	)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown Query: %d", resp.StatusCode)
	}
	resp, tree := viewer.do(http.MethodGet, "/query-tree", nil)
	if resp.StatusCode != http.StatusOK || len(tree["folders"].([]any)) != 2 || len(tree["queries"].([]any)) != 2 {
		t.Errorf("tree: %d %v", resp.StatusCode, tree)
	}
	// Changing a Query (E1): If-Match with the ETag from GET; the author or an Admin; the Connector stays.
	path := "/queries/" + s7["id"].(string)
	got, _ := viewer.do(http.MethodGet, path, nil)
	tag := got.Header.Get("ETag")
	if tag == "" {
		t.Fatal("GET /queries/{id} has no ETag")
	}
	resp, _ = analyst.do(http.MethodPatch, path, map[string]any{"name": "x"})
	if resp.StatusCode != http.StatusPreconditionRequired {
		t.Errorf("PATCH without If-Match: %d, want 428", resp.StatusCode)
	}
	resp, _ = viewer.doWith(http.MethodPatch, path, map[string]any{"name": "x"}, map[string]string{"If-Match": tag})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer PATCH: %d, want 403", resp.StatusCode)
	}
	resp, changed := analyst.doWith(http.MethodPatch, path, map[string]any{
		"name":        "S7 (NL, renamed)",
		"description": " Siemens PLCs.\r\nSee the NCSC advisory. ",
		"query":       `port:102 country:NL`,
		"maxResults":  300,
		"connector":   "censys",
		"folderId":    "",
		"confidence":  "high",
		"tlp":         "amber-strict",
	}, map[string]string{"If-Match": tag})
	if resp.StatusCode != http.StatusOK || changed["name"] != "S7 (NL, renamed)" || changed["maxResults"] != 300.0 ||
		changed["description"] != "Siemens PLCs.\nSee the NCSC advisory." ||
		changed["confidence"] != "high" || changed["tlp"] != "amber-strict" ||
		changed["connector"] != "shodan" || changed["folderId"] != nil || resp.Header.Get("ETag") == tag {
		t.Fatalf("author's PATCH: %d %v ETag %q", resp.StatusCode, changed, resp.Header.Get("ETag"))
	}
	stale, staleBody := admin.doWith(
		http.MethodPatch,
		path,
		map[string]any{"name": "stale"},
		map[string]string{"If-Match": tag},
	)
	if stale.StatusCode != http.StatusPreconditionFailed {
		t.Errorf("stale If-Match: %d %v, want 412", stale.StatusCode, staleBody)
	}
	resp, body = admin.doWith(
		http.MethodPatch,
		path,
		map[string]any{"maxResults": 0},
		map[string]string{"If-Match": resp.Header.Get("ETag")},
	)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(toJSON(body), `"pointer":"/maxResults"`) {
		t.Errorf("bad Max results: %d %v", resp.StatusCode, body)
	}

	// Runs of a Query, newest first; unknown Query 404.
	_, err = pool.Exec(
		ctx,
		`INSERT INTO runs (org_id, query_id, scheduled_for, status, results, capped, total_available, quota_used,
			pages_done)
		SELECT org_id, id, '2026-11-27T10:00:00Z', 'extracting', 100, true, 912, 1, 1 FROM queries WHERE id = $1`,
		s7["id"],
	)
	if err != nil {
		t.Fatal(err)
	}
	resp, runs := viewer.do(http.MethodGet, "/queries/"+s7["id"].(string)+"/runs", nil)
	if resp.StatusCode != http.StatusOK || runs["total"] != 1.0 {
		t.Fatalf("list Runs: %d %v", resp.StatusCode, runs)
	}
	run := runs["items"].([]any)[0].(map[string]any)
	if run["status"] != "extracting" || run["capped"] != true || run["results"] != 100.0 ||
		run["totalAvailable"] != 912.0 {
		t.Errorf("Run: %v", run)
	}
	resp, _ = viewer.do(
		http.MethodGet,
		"/queries/0190a000-0000-7000-8000-000000000000/runs",
		nil,
	)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Runs of an unknown Query: %d", resp.StatusCode)
	}

	// A Query's Observables (P5): two Runs recorded as the extract step does (ADR-0013: the Observable state tables).
	ch, err := database.OpenClickHouse(chWorkers)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ch.Close() }()
	var orgID string
	if err := pool.QueryRow(ctx, `SELECT org_id::text FROM queries WHERE id = $1`, s7["id"]).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	recordObservables := intelcmd.RecordObservables{
		State: intelch.NewObservableState(ch),
		Lock:  intelpg.NewOrgLocks(pool),
	}
	record := func(org, query, run string, at time.Time, observables ...inteldomain.Observable) {
		t.Helper()
		_, err := recordObservables.Handle(
			ctx,
			intelcmd.ExtractTarget{RunID: run, OrgID: org, QueryID: query, FetchedAt: at},
			observables,
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
	}
	earlier, later := time.Now().Add(-48*time.Hour).UTC(), time.Now().Add(-time.Hour).UTC()
	const runA, runB = "019c1d6e-0000-7000-8000-00000000a001", "019c1d6e-0000-7000-8000-00000000a002"
	seen7, seen8 := inteldomain.Observable{
		Type:  inteldomain.IP,
		Value: "198.51.100.7",
	}, inteldomain.Observable{
		Type:  inteldomain.IP,
		Value: "198.51.100.8",
	}
	seenPort := inteldomain.Observable{Type: inteldomain.Port, Value: "102/tcp"}
	record(
		orgID,
		s7["id"].(string),
		runA,
		earlier,
		seen7,
		seen8,
		seenPort,
		inteldomain.Observable{Type: inteldomain.Domain, Value: "plc.example.org"},
	)
	record(orgID, s7["id"].(string), runB, later, seen7, seenPort)
	observables := func(params string) (int, map[string]any) {
		t.Helper()
		resp, body := viewer.do(http.MethodGet, "/queries/"+s7["id"].(string)+"/observables"+params, nil)
		return resp.StatusCode, body
	}
	values := func(body map[string]any) []string {
		var out []string
		for _, item := range body["items"].([]any) {
			out = append(out, item.(map[string]any)["value"].(string))
		}
		return out
	}
	status, body := observables("?sort=lastSeen.desc")
	if status != http.StatusOK || body["total"] != 3.0 ||
		toJSON(values(body)) != `["198.51.100.7","102/tcp","198.51.100.8"]` {
		t.Fatalf("tracked Observables, by last seen: %d %v", status, body)
	}
	if first := body["items"].([]any)[0].(map[string]any); first["timesSeen"] != 2.0 || first["type"] != "ip" {
		t.Errorf("first Observable: %v", first)
	}
	if facets := toJSON(body["facets"]); !strings.Contains(facets, `{"count":2,"label":"IP","value":"ip"}`) ||
		!strings.Contains(
			facets,
			`{"count":2,"label":"Last 24 hours","value":"24h"}`,
		) || strings.Contains(facets, "domain") {
		t.Errorf("facets within the tracked types: %s", facets)
	}
	for params, want := range map[string]string{
		"?show=all":                              `["plc.example.org","198.51.100.7","198.51.100.8","102/tcp"]`,
		"?type=port":                             `["102/tcp"]`,
		"?lastSeen=7d":                           `["198.51.100.8"]`,
		"?q=100.8":                               `["198.51.100.8"]`,
		"?sort=observable.asc&pageSize=1&page=2": `["198.51.100.7"]`,
		"?show=all&type=domain&sort=timesSeen.desc": `["plc.example.org"]`,
	} {
		if status, body := observables(params); status != http.StatusOK || toJSON(values(body)) != want {
			t.Errorf("Observables %s: %d %v, want %s", params, status, values(body), want)
		}
	}
	status, body = observables("?sort=value.asc")
	if status != http.StatusBadRequest || !strings.Contains(toJSON(body), `"pointer":"/sort"`) {
		t.Errorf("bad sort: %d %v", status, body)
	}
	resp, _ = viewer.do(http.MethodGet, "/queries/0190a000-0000-7000-8000-000000000000/observables", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Observables of an unknown Query: %d", resp.StatusCode)
	}

	// False positives (F1): S7's author marks 198.51.100.8 for S7; it leaves the list, the counts and Run A's
	// New Observables (Run A saw it first), and comes back when unmarked.
	_, err = pool.Exec(
		ctx,
		`INSERT INTO runs (id, org_id, query_id, scheduled_for, status, started_at, finished_at, results,
			unique_observables, new_observables, new_by_type)
		SELECT $2, org_id, id, '2026-11-01T00:00:00Z', 'succeeded', '2026-11-01T00:00:00Z', '2026-11-01T00:01:00Z', 3,
		4, 3, '{"ip": 2, "port": 1, "domain": 1}'
		FROM queries WHERE id = $1`,
		s7["id"],
		runA,
	)
	if err != nil {
		t.Fatal(err)
	}
	newObservablesOfRunA := func() float64 {
		t.Helper()
		_, list := viewer.do(http.MethodGet, "/queries/"+s7["id"].(string)+"/runs", nil)
		for _, item := range list["items"].([]any) {
			if r := item.(map[string]any); r["id"] == runA {
				return r["newObservables"].(float64)
			}
		}
		t.Fatalf("Run A not listed: %v", list)
		return 0
	}
	if n := newObservablesOfRunA(); n != 3 {
		t.Errorf("Run A's New Observables before marking: %v, want 3 (2 IPs + 1 port)", n)
	}
	// Last Run (the overview's column): when the last succeeded or failed Run ended; a skipped one does not count.
	if _, err := pool.Exec(ctx, `INSERT INTO runs (org_id, query_id, scheduled_for, status, finished_at, error_reason)
		SELECT org_id, id, '2026-11-02T00:00:00Z', 'skipped', '2026-11-02T00:00:01Z', 'The Query is paused.'
		FROM queries WHERE id = $1`, s7["id"]); err != nil {
		t.Fatal(err)
	}
	lastRuns := map[string]any{}
	_, listed := viewer.do(http.MethodGet, "/queries", nil)
	for _, item := range listed["items"].([]any) {
		q := item.(map[string]any)
		lastRuns[q["name"].(string)] = q["lastRunAt"]
	}
	if lastRuns["S7 (NL, renamed)"] != "2026-11-01T00:01:00Z" || lastRuns["Danfoss AK-SM"] != nil {
		t.Errorf("lastRunAt in the overview: %v", lastRuns)
	}
	_, one := viewer.do(http.MethodGet, "/queries/"+s7["id"].(string), nil)
	if one["lastRunAt"] != "2026-11-01T00:01:00Z" {
		t.Errorf("lastRunAt of one Query: %v", one["lastRunAt"])
	}
	fpPath := "/queries/" + s7["id"].(string) + "/false-positives"
	mark := map[string]any{
		"observables": []map[string]string{{"type": "ip", "value": "198.51.100.8"}},
		"reason":      "cdn",
		"note":        "shared hosting",
	}
	if resp, _ := viewer.do(http.MethodPost, fpPath, mark); resp.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer marks: %d, want 403", resp.StatusCode)
	}
	resp, body = analyst.do(http.MethodPost, fpPath, map[string]any{"observables": []any{}, "reason": "cdn"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("mark nothing: %d %v", resp.StatusCode, body)
	}
	if resp, body := analyst.do(http.MethodPost, fpPath, mark); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("author marks: %d %v", resp.StatusCode, body)
	}
	status, body = observables("")
	if status != http.StatusOK || toJSON(values(body)) != `["198.51.100.7","102/tcp"]` ||
		body["falsePositives"] != 1.0 {
		t.Errorf("hidden by default: %d %v (fp %v)", status, values(body), body["falsePositives"])
	}
	status, body = observables("?fp=only")
	items := body["items"].([]any)
	if status != http.StatusOK || len(items) != 1 {
		t.Fatalf("only false positives: %d %v", status, body)
	}
	fp := items[0].(map[string]any)["falsePositive"].(map[string]any)
	if fp["reason"] != "cdn" || fp["scope"] != "query" || fp["note"] != "shared hosting" ||
		fp["by"].(map[string]any)["displayName"] != "ana" {
		t.Errorf("the mark: %v", fp)
	}
	if _, body := observables("?fp=include"); toJSON(values(body)) != `["198.51.100.7","198.51.100.8","102/tcp"]` {
		t.Errorf("include: %v", values(body))
	}
	if n := newObservablesOfRunA(); n != 2 {
		t.Errorf("Run A's New Observables after marking: %v, want 2", n)
	}
	resp, _ = analyst.do(http.MethodPost, fpPath+"/remove", map[string]any{"observables": mark["observables"]})
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("unmark: %d", resp.StatusCode)
	}
	if _, body := observables(""); body["falsePositives"] != 0.0 || len(body["items"].([]any)) != 3 {
		t.Errorf("after unmarking: %v", body)
	}
	if n := newObservablesOfRunA(); n != 3 {
		t.Errorf("Run A's New Observables after unmarking: %v, want 3", n)
	}

	// The Organization's Observables: the Danfoss Query (Labels: NL) also saw 198.51.100.7.
	var danfossID string
	err = pool.QueryRow(ctx, `SELECT id::text FROM queries WHERE name = 'Danfoss AK-SM'`).Scan(&danfossID)
	if err != nil {
		t.Fatal(err)
	}
	record(orgID, danfossID, "019c1d6e-0000-7000-8000-00000000a003", time.Now().UTC(), seen7)
	org := func(params string) (int, map[string]any) {
		t.Helper()
		resp, body := viewer.do(http.MethodGet, "/observables"+params, nil)
		return resp.StatusCode, body
	}
	status, body = org("")
	if status != http.StatusOK || body["total"] != 4.0 {
		t.Fatalf("org Observables: %d %v", status, body)
	}
	if first := body["items"].([]any)[0].(map[string]any); first["value"] != "198.51.100.7" || first["queries"] != 2.0 {
		t.Errorf("last observed first, found by 2 Queries: %v", first)
	}
	orgFacets := toJSON(body["facets"])
	for _, want := range []string{
		`{"count":3,"label":"1 Query","value":"1"}`, `{"count":1,"label":"2–3 Queries","value":"2-3"}`,
		`{"count":4,"label":"Shodan","value":"shodan"}`, `{"count":4,"label":"NL","value":"NL"}`,
		`{"count":1,"label":"Domain","value":"domain"}`,
	} {
		if !strings.Contains(orgFacets, want) {
			t.Errorf("org Observable facets: %s lacks %s", orgFacets, want)
		}
	}
	for params, want := range map[string]string{
		"?found=2-3":                    `["198.51.100.7"]`,
		"?type=domain&q=plc":            `["plc.example.org"]`,
		"?type=ip&q=PLC":                `null`,
		"?type=ip&q=100.8":              `["198.51.100.8"]`,
		"?connector=censys":             `null`,
		"?type=ip&sort=observable.asc":  `["198.51.100.7","198.51.100.8"]`,
		"?lastSeen=7d":                  `["plc.example.org","198.51.100.8"]`,
		"?sort=queries.desc&pageSize=1": `["198.51.100.7"]`,
	} {
		if status, body := org(params); status != http.StatusOK || toJSON(values(body)) != want {
			t.Errorf("org Observables %s: %d %v, want %s", params, status, values(body), want)
		}
	}
	for params, pointer := range map[string]string{
		"?found=5":            "/found",
		"?q=plc":              "/type", // a search needs exactly one type
		"?type=ip,domain&q=1": "/type",
	} {
		status, body = org(params)
		if status != http.StatusBadRequest || !strings.Contains(toJSON(body), `"pointer":"`+pointer+`"`) {
			t.Errorf("org Observables %s: %d %v, want 400 at %s", params, status, body, pointer)
		}
	}
	resp, seen := viewer.do(http.MethodGet, "/observable-sightings?type=ip&value=198.51.100.7", nil)
	if resp.StatusCode != http.StatusOK || len(seen["queries"].([]any)) != 2 ||
		seen["queries"].([]any)[0].(map[string]any)["name"] != "Danfoss AK-SM" {
		t.Errorf("sightings: %d %v", resp.StatusCode, seen)
	}
	// The Observable links to its page on every enabled platform that has one, whichever Queries found it (both
	// are on Shodan); a disabled Connector is left out.
	links := func(seen map[string]any) string {
		var out []string
		for _, l := range seen["platformLinks"].([]any) {
			m := l.(map[string]any)
			out = append(out, fmt.Sprintf("%s %s", m["connector"], m["url"]))
		}
		return strings.Join(out, ", ")
	}
	const allLinks = "shodan https://www.shodan.io/host/198.51.100.7, " +
		"censys https://platform.censys.io/hosts/198.51.100.7, urlscan https://urlscan.io/ip/198.51.100.7, " +
		"virustotal https://www.virustotal.com/gui/ip-address/198.51.100.7"
	if got := links(seen); got != allLinks {
		t.Errorf("platform links: %s", got)
	}
	setEnabled := func(id string, on bool) {
		t.Helper()
		if resp, _ := admin.do(
			http.MethodPatch,
			"/connectors/"+id,
			map[string]bool{"enabled": on},
		); resp.StatusCode != http.StatusOK {
			t.Fatalf("switch %s to %v: %d", id, on, resp.StatusCode)
		}
	}
	setEnabled("censys", false)
	_, seen = viewer.do(http.MethodGet, "/observable-sightings?type=ip&value=198.51.100.7", nil)
	if got := links(
		seen,
	); got != strings.Replace(
		allLinks,
		"censys https://platform.censys.io/hosts/198.51.100.7, ",
		"",
		1,
	) {
		t.Errorf("platform links with Censys disabled: %s", got)
	}
	setEnabled("censys", true)
	resp, _ = viewer.do(http.MethodGet, "/observable-sightings?type=ip&value=203.0.113.99", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("sightings of an unknown Observable: %d", resp.StatusCode)
	}

	// Exports (CSV): a Viewer may export what they may read, with the list's filters and sort, one row per Query.
	status, csvText, header := exportCSV(t, viewer, "/observables/export?type=ip&sort=observable.asc")
	if status != http.StatusOK || header.Get("Content-Type") != "text/csv" ||
		!regexp.MustCompile(`^attachment; filename="intelcron-observables-\d{8}-\d{4}\.csv"$`).
			MatchString(header.Get("Content-Disposition")) {
		t.Fatalf("org export: %d %q %v", status, csvText, header)
	}
	rows := csvRows(t, csvText)
	if toJSON(rows[0]) != `["observable_value","observable_type","first_seen","last_seen","query_id","name",`+
		`"connector","author","labels","confidence","tlp","is_false_positive","times_seen"]` || len(rows) != 4 {
		t.Fatalf("org export rows: %v", rows)
	}
	// An Observable's Queries in name order: Danfoss, then S7.
	if got := toJSON(rows[1][:2]) + toJSON(rows[1][5:]); got != `["198.51.100.7","ip"]`+
		`["Danfoss AK-SM","shodan","Ada Admin","NL","medium","amber","false","1"]` || rows[1][4] != danfossID {
		t.Errorf("Danfoss's row of .7: %v", rows[1])
	}
	if got := toJSON(rows[2][4:]); got != `["`+s7["id"].(string)+
		`","S7 (NL, renamed)","shodan","ana","OT, NL","high","amber-strict","false","2"]` ||
		rows[2][0] != "198.51.100.7" || rows[2][2] != earlier.Truncate(time.Second).Format(time.RFC3339) ||
		rows[2][3] != later.Truncate(time.Second).Format(time.RFC3339) || rows[3][0] != "198.51.100.8" {
		t.Errorf("S7's row of .7 (first and last seen by S7), then .8: %v", rows[2:])
	}
	if !strings.Contains(csvText, `,"S7 (NL, renamed)",shodan,ana,"OT, NL",`) {
		t.Errorf("fields with commas are quoted: %q", csvText)
	}
	for params, want := range map[string]int{
		"?connector=censys": 0, "?found=1": 3, "": 5, "?label=OT&type=domain&q=plc": 1,
	} {
		if status, text, _ := exportCSV(t, viewer, "/observables/export"+params); status != http.StatusOK ||
			len(csvRows(t, text)) != want+1 {
			t.Errorf("org export %s: %d %q, want %d rows", params, status, text, want)
		}
	}
	if status, text, _ := exportCSV(t, viewer, "/observables/export?q=plc"); status != http.StatusBadRequest ||
		!strings.Contains(text, `"pointer":"/type"`) {
		t.Errorf("org export searching without a type: %d %s", status, text)
	}
	s7Export := "/queries/" + s7["id"].(string) + "/observables/export"
	status, csvText, header = exportCSV(t, viewer, s7Export+"?show=all&sort=observable.asc")
	if rows := csvRows(t, csvText); status != http.StatusOK || len(rows) != 5 || rows[1][0] != "102/tcp" ||
		rows[1][1] != "port" || rows[1][5] != "S7 (NL, renamed)" ||
		!strings.Contains(header.Get("Content-Disposition"), `filename="intelcron-observables-s7-nl-renamed-`) {
		t.Errorf("Query export: %d %v %v", status, rows, header)
	}
	if status, text, _ := exportCSV(t, viewer, s7Export+"?lastSeen=7d"); status != http.StatusOK ||
		len(csvRows(t, text)) != 2 {
		t.Errorf("Query export, seen 1–7 days ago: %d %q", status, text)
	}
	if status, _, _ := exportCSV(
		t,
		viewer,
		"/queries/0190a000-0000-7000-8000-000000000000/observables/export",
	); status !=
		http.StatusNotFound {
		t.Errorf("export of an unknown Query: %d", status)
	}
	if status, _, _ := exportCSV(t, &client{t: t, base: viewer.base}, "/observables/export"); status !=
		http.StatusUnauthorized {
		t.Errorf("export signed out: %d", status)
	}

	// False positives in the overview (F2): an Observable is one when the Organization marked it, or every Query that
	// found it did. 198.51.100.7 is found by S7 and Danfoss.
	ip7 := map[string]any{
		"observables": []map[string]string{{"type": "ip", "value": "198.51.100.7"}},
		"reason":      "honeypot",
	}
	if resp, body := analyst.do(http.MethodPost, fpPath, ip7); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("mark .7 for S7: %d %v", resp.StatusCode, body)
	}
	if _, body := org(""); body["total"] != 4.0 || body["falsePositives"] != 0.0 {
		t.Errorf("marked by one of two Queries: still listed: %v", body)
	}
	// The export flags a row when the Organization or that Query marked it: S7's row of .7, not Danfoss's.
	_, csvText, _ = exportCSV(t, viewer, "/observables/export?type=ip&q=100.7&fp=include")
	if rows := csvRows(t, csvText); len(rows) != 3 || rows[1][5] != "Danfoss AK-SM" || rows[1][11] != "false" ||
		rows[2][5] != "S7 (NL, renamed)" || rows[2][11] != "true" {
		t.Errorf("org export is_false_positive per Query: %v", rows)
	}
	_, csvText, _ = exportCSV(t, viewer, s7Export+"?fp=only")
	if rows := csvRows(t, csvText); len(rows) != 2 || rows[1][0] != "198.51.100.7" || rows[1][11] != "true" ||
		rows[1][12] != "2" {
		t.Errorf("Query export, only False positives: %v", rows)
	}
	danfossFP := "/queries/" + danfossID + "/false-positives"
	if resp, _ := analyst.do(http.MethodPost, danfossFP, ip7); resp.StatusCode != http.StatusForbidden {
		t.Errorf("Ana marks on Ada's Query: %d, want 403", resp.StatusCode)
	}
	if resp, body := admin.do(http.MethodPost, danfossFP, ip7); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("Admin marks .7 for Danfoss: %d %v", resp.StatusCode, body)
	}
	status, body = org("")
	if status != http.StatusOK || body["total"] != 3.0 || body["falsePositives"] != 1.0 ||
		strings.Contains(toJSON(values(body)), "198.51.100.7") {
		t.Errorf("marked by every Query: hidden: %d %v", status, body)
	}
	_, body = org("?fp=only")
	if toJSON(values(body)) != `["198.51.100.7"]` ||
		body["items"].([]any)[0].(map[string]any)["falsePositive"] != true {
		t.Errorf("only false positives: %v", body)
	}
	// An Organization-wide mark (any Analyst who may mark on the Query) hides an Observable at once.
	ip8 := map[string]any{
		"observables": []map[string]string{{"type": "ip", "value": "198.51.100.8"}},
		"reason":      "own-infra",
		"scope":       "org",
	}
	if resp, body := analyst.do(http.MethodPost, fpPath, ip8); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("Organization-wide mark: %d %v", resp.StatusCode, body)
	}
	if _, body := org(""); body["falsePositives"] != 2.0 || toJSON(values(body)) != `["102/tcp","plc.example.org"]` {
		t.Errorf("after the Organization-wide mark: %v", body)
	}
	_, body = org("?fp=include&type=ip&sort=observable.asc")
	if toJSON(values(body)) != `["198.51.100.7","198.51.100.8"]` {
		t.Errorf("include: %v", values(body))
	}
	_, seen = viewer.do(http.MethodGet, "/observable-sightings?type=ip&value=198.51.100.7", nil)
	for _, q := range seen["queries"].([]any) {
		if m, ok := q.(map[string]any)["falsePositive"].(map[string]any); !ok || m["reason"] != "honeypot" {
			t.Errorf("each Query's own mark in the side panel: %v", q)
		}
	}
	_, seen = viewer.do(http.MethodGet, "/observable-sightings?type=ip&value=198.51.100.8", nil)
	m, ok := seen["falsePositive"].(map[string]any)
	if !ok || m["scope"] != "org" || m["by"].(map[string]any)["displayName"] != "ana" {
		t.Errorf("the Organization's mark in the side panel: %v", seen)
	}

	// ADR-0012: the history in PostgreSQL (with who and notes), the current marks in ClickHouse (without).
	var actions []string
	err = pool.QueryRow(ctx, `SELECT array_agg(action ORDER BY changed_at) FROM false_positive_changes`).Scan(&actions)
	if err != nil {
		t.Fatal(err)
	}
	if toJSON(actions) != `["mark","unmark","mark","mark","mark"]` {
		t.Errorf("history: %v", actions)
	}
	// A new reason on a marked Observable is a change; ClickHouse keeps the newest version.
	ip7["reason"] = "not-target"
	if resp, body := analyst.do(http.MethodPost, fpPath, ip7); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("change the reason: %d %v", resp.StatusCode, body)
	}
	var reasons []string
	err = ch.QueryRow(
		ctx,
		`SELECT groupArray(reason) FROM false_positives FINAL WHERE value = '198.51.100.7' AND query_id = toUUID(?)`,
		s7["id"],
	).Scan(
		&reasons,
	)
	if err != nil ||
		toJSON(reasons) != `["not-target"]` {
		t.Errorf("newest reason in ClickHouse: %v %v", reasons, err)
	}
	// The outbox jobs carry the changes, but no note or author.
	var queued []string
	err = pool.QueryRow(
		ctx,
		`SELECT array_agg(args::text ORDER BY id) FROM river_job WHERE kind = 'write_false_positives'`,
	).Scan(
		&queued,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 6 || strings.Contains(strings.Join(queued, ""), "shared hosting") {
		t.Errorf("outbox jobs: %v", queued)
	}
	shown := func() string {
		t.Helper()
		_, body := org("?fp=only&sort=observable.asc")
		return toJSON(values(body))
	}
	if got := shown(); got != `["198.51.100.7","198.51.100.8"]` {
		t.Fatalf("false positives before the rebuild checks: %v", got)
	}
	// ClickHouse lost its copy: the outbox jobs alone restore it, and so does copying the history (migrate).
	if err := ch.Exec(ctx, `TRUNCATE TABLE false_positives`); err != nil {
		t.Fatal(err)
	}
	if got := shown(); got != `null` {
		t.Fatalf("after truncating: %v", got)
	}
	worker := intelports.WriteFalsePositivesWorker{
		Write: intelcmd.WriteMarkChanges{Index: intelch.NewFalsePositives(ch)},
		Log:   slog.New(slog.DiscardHandler),
	}
	for _, raw := range queued {
		var args jobs.WriteFalsePositivesArgs
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			t.Fatal(err)
		}
		if err := worker.Work(ctx, &river.Job[jobs.WriteFalsePositivesArgs]{Args: args}); err != nil {
			t.Fatal(err)
		}
	}
	if got := shown(); got != `["198.51.100.7","198.51.100.8"]` {
		t.Errorf("restored by the outbox jobs: %v", got)
	}
	if err := ch.Exec(ctx, `TRUNCATE TABLE false_positives`); err != nil {
		t.Fatal(err)
	}
	for range 2 { // safe to repeat
		if err := copyMarks(ctx, pool, ch, slog.New(slog.DiscardHandler)); err != nil {
			t.Fatal(err)
		}
	}
	if got := shown(); got != `["198.51.100.7","198.51.100.8"]` {
		t.Errorf("restored from the history: %v", got)
	}
	// Thousands of marks with long URLs: lists still work (marks are no longer bound into the SQL text).
	_, err = pool.Exec(
		ctx,
		`INSERT INTO false_positive_changes (org_id, observable_type, observable_value, action, reason, changed_by)
		SELECT org_id, 'url', 'https://cdn.example.org/' || repeat('a', 1000) || g, 'mark', 'cdn', author_id
		FROM queries, generate_series(1, 5000) g WHERE id = $1`,
		s7["id"],
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := copyMarks(ctx, pool, ch, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if status, body := org(""); status != http.StatusOK || body["falsePositives"] != 2.0 {
		t.Errorf("overview with 5,000 more marks: %d %v", status, body)
	}
	if status, body := observables(""); status != http.StatusOK || body["falsePositives"] != 2.0 {
		t.Errorf("Query Observables with 5,000 more marks: %d %v", status, body)
	}

	// ADR-0013: Runs of 20 Queries that finish at the same time and share an Observable all end up in its Organization
	// row (the per-Organization lock); recording a Run again changes nothing. A separate Organization id keeps this
	// out of the lists above.
	otherOrg := "019c1d6e-0000-7000-8000-0000000000ff"
	shared := inteldomain.Observable{Type: inteldomain.IP, Value: "203.0.113.50"}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			q := fmt.Sprintf("019c1d6e-0000-7000-8000-%012d", 100+i)
			_, err := recordObservables.Handle(
				ctx,
				intelcmd.ExtractTarget{
					RunID:     fmt.Sprintf("019c1d6e-0000-7000-8000-%012d", 200+i),
					OrgID:     otherOrg,
					QueryID:   q,
					FetchedAt: time.Now().UTC(),
				},
				[]inteldomain.Observable{shared},
				nil,
			)
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var found uint16
	err = ch.QueryRow(
		ctx,
		`SELECT n_queries FROM org_observable_state FINAL WHERE org_id = toUUID(?) AND value = '203.0.113.50'`,
		otherOrg,
	).Scan(
		&found,
	)
	if err != nil || found != 20 {
		t.Errorf("concurrent Runs: the shared Observable lists %d Queries (%v), want 20", found, err)
	}
	again := intelcmd.ExtractTarget{RunID: runB, OrgID: orgID, QueryID: s7["id"].(string), FetchedAt: later}
	news, err := recordObservables.Handle(ctx, again, []inteldomain.Observable{seen7, seenPort}, nil)
	if err != nil || len(news) != 0 {
		t.Errorf("Run B again: %v %v", news, err)
	}
	var timesSeen uint32
	err = ch.QueryRow(
		ctx,
		`SELECT runs_seen FROM query_observable_state FINAL WHERE query_id = toUUID(?) AND value = '198.51.100.7'`,
		s7["id"],
	).Scan(
		&timesSeen,
	)
	if err != nil || timesSeen != 2 {
		t.Errorf("times seen after recording Run B again: %d (%v), want 2", timesSeen, err)
	}

	resp, preview := viewer.do(
		http.MethodPost,
		"/schedules/preview",
		map[string]string{"kind": "preset", "value": "every-6-hours"},
	)
	// A preset is spread (ADR-0018): a new Query's times are picked when it is saved; an existing Query's are its own.
	if resp.StatusCode != http.StatusOK || preview["runsPerMonth"] != 120.0 || preview["spread"] != true ||
		len(preview["nextRuns"].([]any)) != 0 {
		t.Errorf("preview of a new Query: %d %v", resp.StatusCode, preview)
	}
	resp, preview = viewer.do(
		http.MethodPost,
		"/schedules/preview?queryId="+s7["id"].(string),
		map[string]string{"kind": "preset", "value": "every-6-hours"},
	)
	if resp.StatusCode != http.StatusOK || preview["spread"] != true || len(preview["nextRuns"].([]any)) != 3 {
		t.Errorf("preview of an existing Query: %d %v", resp.StatusCode, preview)
	}
	resp, body = viewer.do(http.MethodPost, "/schedules/preview", map[string]string{"kind": "cron", "value": "0 6 * *"})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(toJSON(body), "5 fields") {
		t.Errorf("bad CRON preview: %d %v", resp.StatusCode, body)
	}

	// Run now (R1): queued at once with its fetch job; one at a time; the same key returns the same Run.
	if _, err := pool.Exec(ctx, `UPDATE runs SET status = 'succeeded' WHERE query_id = $1`, s7["id"]); err != nil {
		t.Fatal(err)
	}
	runsPath := "/queries/" + s7["id"].(string) + "/runs"
	if resp, _ := analyst.do(http.MethodPost, runsPath, nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Run now without Idempotency-Key: %d, want 400", resp.StatusCode)
	}
	resp, _ = viewer.doWith(http.MethodPost, runsPath, nil, map[string]string{"Idempotency-Key": "v1"})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer Run now: %d, want 403", resp.StatusCode)
	}
	resp, started := analyst.doWith(http.MethodPost, runsPath, nil, map[string]string{"Idempotency-Key": "k1"})
	if resp.StatusCode != http.StatusAccepted || started["status"] != "queued" || started["trigger"] != "manual" {
		t.Fatalf("Run now: %d %v", resp.StatusCode, started)
	}
	resp, repeated := analyst.doWith(http.MethodPost, runsPath, nil, map[string]string{"Idempotency-Key": "k1"})
	if resp.StatusCode != http.StatusAccepted || repeated["id"] != started["id"] {
		t.Errorf("same Idempotency-Key: %d %v, want the same Run", resp.StatusCode, repeated)
	}
	resp, body = admin.doWith(http.MethodPost, runsPath, nil, map[string]string{"Idempotency-Key": "k2"})
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("Run now while queued: %d %v, want 409", resp.StatusCode, body)
	}
	var fetchJobs int
	err = pool.QueryRow(
		ctx,
		`SELECT count(*) FROM river_job WHERE kind = 'fetch_run' AND args->>'run_id' = $1`,
		started["id"],
	).Scan(
		&fetchJobs,
	)
	if err != nil || fetchJobs != 1 {
		t.Errorf("fetch job queued with the Run: %d %v", fetchJobs, err)
	}
	_, list = viewer.do(http.MethodGet, runsPath, nil)
	if list["items"].([]any)[0].(map[string]any)["id"] != started["id"] {
		t.Errorf("the queued Run is first in the Runs list: %v", list["items"])
	}
	var danfoss string
	err = pool.QueryRow(ctx, `SELECT id::text FROM queries WHERE name = 'Danfoss AK-SM'`).Scan(&danfoss)
	if err != nil {
		t.Fatal(err)
	}
	resp, body = admin.doWith(
		http.MethodPost,
		"/queries/"+danfoss+"/runs",
		nil,
		map[string]string{"Idempotency-Key": "k3"},
	)
	if resp.StatusCode != http.StatusConflict ||
		!strings.Contains(toJSON(body), "paused") {
		t.Errorf("Run now on a paused Query: %d %v, want 409", resp.StatusCode, body)
	}

	// Deleting a Query (soft delete): its author and Admins only; it is paused and leaves every list, its page and
	// sub-resources are gone, but its Observables stay in the Observables overview and its records stay stored.
	danfossPath := "/queries/" + danfoss
	for who, c := range map[string]*client{"another Analyst": analyst, "a Viewer": viewer} {
		if resp, _ := c.do(http.MethodDelete, danfossPath, nil); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s deletes Ada's Query: %d, want 403", who, resp.StatusCode)
		}
	}
	if resp, body := admin.do(http.MethodDelete, danfossPath, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("Admin deletes: %d %v", resp.StatusCode, body)
	}
	for _, path := range []string{danfossPath, danfossPath + "/runs", danfossPath + "/observables"} {
		if resp, _ := viewer.do(http.MethodGet, path, nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s of a deleted Query: %d, want 404", path, resp.StatusCode)
		}
	}
	if resp, _ := admin.do(http.MethodDelete, danfossPath, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("deleting again: %d, want 404", resp.StatusCode)
	}
	if _, list := viewer.do(http.MethodGet, "/queries", nil); strings.Contains(toJSON(list), "Danfoss") {
		t.Errorf("the Queries overview still lists the deleted Query: %v", list)
	}
	if _, tree := viewer.do(http.MethodGet, "/query-tree", nil); strings.Contains(toJSON(tree), "Danfoss") {
		t.Errorf("the tree still lists the deleted Query: %v", tree)
	}
	var storedStatus string
	var deleted bool
	var markChanges int
	err = pool.QueryRow(
		ctx,
		`SELECT status, is_deleted, (SELECT count(*) FROM false_positive_changes WHERE query_id = q.id)
			FROM queries q WHERE id = $1`,
		danfoss,
	).Scan(
		&storedStatus,
		&deleted,
		&markChanges,
	)
	if err != nil || storedStatus != "paused" || !deleted ||
		markChanges == 0 {
		t.Errorf("stored: %s deleted %v, %d mark changes kept (%v)", storedStatus, deleted, markChanges, err)
	}
	// Its removal from the Organization's Observable rows is queued with the delete; run it as a worker would.
	var removal string
	err = pool.QueryRow(ctx, `SELECT args::text FROM river_job WHERE kind = 'remove_deleted_query'`).Scan(&removal)
	if err != nil {
		t.Fatal(err)
	}
	var removeArgs jobs.RemoveDeletedQueryArgs
	if err := json.Unmarshal([]byte(removal), &removeArgs); err != nil {
		t.Fatal(err)
	}
	remover := intelports.RemoveDeletedQueryWorker{
		Remove: intelcmd.RemoveDeletedQuery{
			State: intelch.NewObservableState(ch),
			Lock:  intelpg.NewOrgLocks(pool),
		},
	}
	if err := remover.Work(ctx, &river.Job[jobs.RemoveDeletedQueryArgs]{Args: removeArgs}); err != nil {
		t.Fatal(err)
	}
	// 198.51.100.7 (found by S7 and Danfoss) stays, now found by 1 Query; Found in 2–3 is empty.
	_, body = org("?fp=include&type=ip&sort=observable.asc")
	items = body["items"].([]any)
	if len(items) == 0 || items[0].(map[string]any)["value"] != "198.51.100.7" ||
		items[0].(map[string]any)["queries"] != 1.0 {
		t.Errorf("after deleting Danfoss: %v", body["items"])
	}
	if _, body := org("?fp=include&found=2-3"); toJSON(values(body)) != `null` {
		t.Errorf("Found in 2–3 after deleting Danfoss: %v", values(body))
	}
	// The side panel still lists Danfoss, as deleted.
	_, seen = viewer.do(http.MethodGet, "/observable-sightings?type=ip&value=198.51.100.7", nil)
	var flags []string
	for _, q := range seen["queries"].([]any) {
		m := q.(map[string]any)
		flags = append(flags, fmt.Sprintf("%s %v", m["name"], m["deleted"]))
	}
	slices.Sort(flags)
	if strings.Join(flags, ", ") != "Danfoss AK-SM true, S7 (NL, renamed) false" {
		t.Errorf("side panel Queries: %v", flags)
	}
}

// exportCSV GETs an export: the status, the body as text and the headers.
func exportCSV(t *testing.T, c *client, path string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, c.base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(body), resp.Header
}

// csvRows parses an export.
func csvRows(t *testing.T, text string) [][]string {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil {
		t.Fatalf("not CSV: %v: %q", err, text)
	}
	return rows
}
