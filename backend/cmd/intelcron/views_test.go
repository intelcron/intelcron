package main

import (
	"context"
	"fmt"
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
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/database"
)

// TestUnifiedViews runs U1 end to end on real PostgreSQL: Analysts and Admins create Unified views of 2 to 50
// Queries (any Connectors, not deleted) in an optional Folder; everyone lists and reads them; a deleted Query
// leaves its views.
// unknownID is a well-formed id that no Folder, Query or view has.
const unknownID = "0190a000-0000-7000-8000-000000000000"

func TestUnifiedViews(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	const publicURL = "https://intelcron.example.org"
	pool, base, chWorkers := startStack(ctx, t, config.Config{SecureCookies: true, PublicURL: publicURL})
	admin, analyst, other, viewer := signedInClients(ctx, t, base, publicURL, func() (string, error) {
		token, _, err := identitycmd.CreateAdmin{
			Store: identitypg.New(pool),
			Now:   time.Now,
		}.Handle(
			ctx,
			"Acme CTI",
			"ada@example.org",
			"Ada Admin",
		)
		return token, err
	})
	newQuery := func(name, connector string) string {
		t.Helper()
		resp, q := analyst.do(http.MethodPost, "/queries", map[string]any{
			"name":      name,
			"connector": connector,
			"query":     "port:102",
			"schedule":  map[string]string{"kind": "preset", "value": "daily"},
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create Query %s: %d %v", name, resp.StatusCode, q)
		}
		return q["id"].(string)
	}
	shodan, censys, third := newQuery(
		"S7 on Shodan",
		"shodan",
	), newQuery(
		"S7 on Censys",
		"censys",
	), newQuery(
		"Modbus",
		"shodan",
	)
	resp, folder := analyst.do(http.MethodPost, "/folders", map[string]string{"name": "OT"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("Folder: %d %v", resp.StatusCode, folder)
	}

	// Validation names the field; a Viewer may not create.
	for _, c := range []struct {
		field string
		body  map[string]any
	}{
		{"/name", map[string]any{"name": " ", "queryIds": []string{shodan, censys}}},
		{"/queryIds", map[string]any{"name": "v", "queryIds": []string{shodan, shodan}}},
		{"/folderId", map[string]any{"name": "v", "queryIds": []string{shodan, censys}, "folderId": unknownID}},
		{"/queryIds", map[string]any{"name": "v", "queryIds": []string{shodan, unknownID}}},
		{"/description", map[string]any{
			"name": "v", "description": strings.Repeat("d", 2001), "queryIds": []string{shodan, censys},
		}},
	} {
		resp, got := analyst.do(
			http.MethodPost,
			"/unified-views",
			c.body,
		)
		if resp.StatusCode != http.StatusBadRequest ||
			!strings.Contains(toJSON(got), `"pointer":"`+c.field+`"`) {
			t.Errorf("%s: %d %v", c.field, resp.StatusCode, got)
		}
	}
	resp, _ = viewer.do(
		http.MethodPost,
		"/unified-views",
		map[string]any{"name": "v", "queryIds": []string{shodan, censys}},
	)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer creates: %d, want 403", resp.StatusCode)
	}

	// An Analyst creates one in a Folder: members by name, their Connectors, the author.
	resp, view := analyst.do(http.MethodPost, "/unified-views", map[string]any{
		"name":        " Siemens S7 in NL ",
		"description": " PLCs\nin NL ",
		"queryIds":    []string{shodan, censys, shodan},
		"folderId":    folder["id"],
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: %d %v", resp.StatusCode, view)
	}
	members := view["members"].([]any)
	if view["name"] != "Siemens S7 in NL" ||
		view["description"] != "PLCs\nin NL" ||
		view["folderId"] != folder["id"] ||
		len(members) != 2 ||
		members[0].(map[string]any)["name"] != "S7 on Censys" ||
		members[0].(map[string]any)["addedAt"] == "" ||
		toJSON(view["connectors"]) != `["censys","shodan"]` ||
		view["author"].(map[string]any)["displayName"] != "ana" {
		t.Errorf("created view: %v", view)
	}
	viewID := view["id"].(string)
	resp, got := viewer.do(http.MethodGet, "/unified-views/"+viewID, nil)
	if resp.StatusCode != http.StatusOK || got["name"] != "Siemens S7 in NL" {
		t.Errorf("Viewer reads it: %d %v", resp.StatusCode, got)
	}
	resp, _ = viewer.do(http.MethodGet, "/unified-views/0190a000-0000-7000-8000-000000000000", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown view: %d, want 404", resp.StatusCode)
	}

	// The overview: newest first, filters on member Connector, author and names; filter options.
	resp, second := admin.do(
		http.MethodPost,
		"/unified-views",
		map[string]any{"name": "Modbus everywhere", "queryIds": []string{shodan, third}},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("Admin creates: %d %v", resp.StatusCode, second)
	}
	names := func(params string) string {
		t.Helper()
		resp, list := viewer.do(http.MethodGet, "/unified-views"+params, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("list %s: %d %v", params, resp.StatusCode, list)
		}
		var out []string
		for _, it := range list["items"].([]any) {
			out = append(out, it.(map[string]any)["name"].(string))
		}
		return strings.Join(out, ", ")
	}
	for params, want := range map[string]string{
		"":                  "Modbus everywhere, Siemens S7 in NL",
		"?connector=censys": "Siemens S7 in NL",
		"?q=modbus":         "Modbus everywhere",
		"?q=censys":         "Siemens S7 in NL",
		"?author=" + second["author"].(map[string]any)["id"].(string): "Modbus everywhere",
	} {
		if got := names(params); got != want {
			t.Errorf("list %q: %q, want %q", params, got, want)
		}
	}
	_, list := viewer.do(http.MethodGet, "/unified-views", nil)
	if facets := toJSON(list["facets"]); !strings.Contains(facets, `{"count":2,"label":"shodan","value":"shodan"}`) ||
		!strings.Contains(facets, `"label":"ana"`) {
		t.Errorf("facets: %s", facets)
	}

	// The tree lists the view in its Folder.
	_, tree := viewer.do(http.MethodGet, "/query-tree", nil)
	if !strings.Contains(toJSON(tree["views"]), `"folderId":"`+folder["id"].(string)+`","id":"`+viewID+`"`) {
		t.Errorf("tree views: %v", tree["views"])
	}

	// U2: the view's Observables from its members' Observable state. Shodan saw .1, .2 and port 102 first; Censys saw
	// .2, .3 and a domain later. .2 is shared, first found by the Shodan Query.
	ch, err := database.OpenClickHouse(chWorkers)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ch.Close() }()
	var orgID string
	if err := pool.QueryRow(ctx, `SELECT org_id::text FROM queries WHERE id = $1`, shodan).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	record := intelcmd.RecordObservables{
		State: intelch.NewObservableState(intelch.NewSightings(ch)),
		Lock:  intelpg.NewOrgLocks(pool),
	}
	ip := func(v string) inteldomain.Observable { return inteldomain.Observable{Type: inteldomain.IP, Value: v} }
	t1, t2 := time.Now().Add(-2*time.Hour).UTC(), time.Now().Add(-time.Hour).UTC()
	for _, r := range []struct {
		query, run  string
		at          time.Time
		observables []inteldomain.Observable
	}{
		{
			query: shodan, run: "019c1d6e-0000-7000-8000-00000000c001", at: t1,
			observables: []inteldomain.Observable{
				ip("192.0.2.1"), ip("192.0.2.2"), {Type: inteldomain.Port, Value: "102/tcp"},
			},
		},
		{
			query: censys, run: "019c1d6e-0000-7000-8000-00000000c002", at: t2,
			observables: []inteldomain.Observable{
				ip("192.0.2.2"), ip("192.0.2.3"), {Type: inteldomain.Domain, Value: "plc.example.org"},
			},
		},
	} {
		_, err := record.Handle(
			ctx,
			intelcmd.ExtractTarget{RunID: r.run, OrgID: orgID, QueryID: r.query, FetchedAt: r.at},
			r.observables,
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
	}
	viewObservables := func(params string) (int, map[string]any) {
		t.Helper()
		resp, body := viewer.do(http.MethodGet, "/unified-views/"+viewID+"/observables"+params, nil)
		return resp.StatusCode, body
	}
	values := func(body map[string]any) string {
		var out []string
		for _, it := range body["items"].([]any) {
			out = append(out, it.(map[string]any)["value"].(string))
		}
		return strings.Join(out, ",")
	}
	status, list := viewObservables("?sort=observable.asc")
	if status != http.StatusOK || values(list) != "102/tcp,192.0.2.1,192.0.2.2,192.0.2.3" || list["total"] != 4.0 {
		t.Fatalf("view Observables (Tracked Observable types: IP and port): %d %v", status, list)
	}
	for _, it := range list["items"].([]any) {
		if m := it.(map[string]any); m["value"] == "192.0.2.2" {
			if len(m["foundBy"].([]any)) != 2 || m["firstFoundBy"].(map[string]any)["name"] != "S7 on Shodan" {
				t.Errorf("shared Observable: %v", m)
			}
		}
	}
	for params, want := range map[string]string{
		"?found=several":                        "192.0.2.2",
		"?connector=censys&sort=observable.asc": "192.0.2.2,192.0.2.3",
		"?show=all&type=domain":                 "plc.example.org",
		"?q=.3":                                 "192.0.2.3",
	} {
		if status, body := viewObservables(params); status != http.StatusOK || values(body) != want {
			t.Errorf("view Observables %s: %d %q, want %q", params, status, values(body), want)
		}
	}
	facets := toJSON(
		list["facets"],
	)
	if !strings.Contains(
		facets,
		`{"count":1,"label":"Several Queries","value":"several"}`,
	) ||
		!strings.Contains(facets, `{"count":2,"label":"Censys","value":"censys"}`) {
		t.Errorf("view Observable facets: %s", facets)
	}
	if status, _ := viewObservables("?found=maybe"); status != http.StatusBadRequest {
		t.Errorf("bad found: %d", status)
	}
	resp, _ = viewer.do(http.MethodGet, "/unified-views/0190a000-0000-7000-8000-000000000000/observables", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Observables of an unknown view: %d", resp.StatusCode)
	}

	// Export (CSV): one row per member that found each Observable, members in name order; a Viewer may export.
	exportPath := "/unified-views/" + viewID + "/observables/export"
	status, csvText, header := exportCSV(t, viewer, exportPath+"?sort=observable.asc")
	var lines []string
	for _, r := range csvRows(t, csvText)[1:] {
		lines = append(lines, r[0]+" "+r[5]+" "+r[7])
	}
	if status != http.StatusOK || strings.Join(lines, "; ") != "102/tcp S7 on Shodan ana; 192.0.2.1 S7 on Shodan ana; "+
		"192.0.2.2 S7 on Censys ana; 192.0.2.2 S7 on Shodan ana; 192.0.2.3 S7 on Censys ana" ||
		!strings.Contains(header.Get("Content-Disposition"), `filename="intelcron-observables-siemens-s7-in-nl-`) {
		t.Errorf("view export: %d %v %v", status, lines, header)
	}
	shared := csvRows(t, csvText)[3]
	if shared[2] != t2.Truncate(time.Second).Format(time.RFC3339) || shared[4] != censys || shared[6] != "censys" ||
		shared[11] != "false" || shared[12] != "1" {
		t.Errorf("first seen by S7 on Censys, not by the view: %v", shared)
	}
	for params, want := range map[string]int{"?found=several": 2, "?connector=censys": 3, "?show=all&type=domain": 1} {
		if status, text, _ := exportCSV(t, viewer, exportPath+params); status != http.StatusOK ||
			len(csvRows(t, text)) != want+1 {
			t.Errorf("view export %s: %d %q, want %d rows", params, status, text, want)
		}
	}
	if status, _, _ := exportCSV(
		t,
		viewer,
		"/unified-views/0190a000-0000-7000-8000-000000000000/observables/export",
	); status !=
		http.StatusNotFound {
		t.Errorf("export of an unknown view: %d", status)
	}

	// The overview counts distinct Observables and overlap: 4 distinct, 1 shared (25%).
	counts := func() string {
		t.Helper()
		_, body := viewer.do(http.MethodGet, "/unified-views?q=Siemens", nil)
		return toJSON(body["items"].([]any)[0].(map[string]any)["observableCounts"])
	}
	if got := counts(); got != `{"distinct":4,"overlapPct":25}` {
		t.Errorf("overview counts: %s", got)
	}

	// False positives: marked by one of the two members that found .2 is not enough; by both, it is.
	mark := func(query, value, scope string) {
		t.Helper()
		body := map[string]any{
			"observables": []map[string]string{{"type": "ip", "value": value}},
			"reason":      "cdn",
			"scope":       scope,
		}
		resp, got := analyst.do(http.MethodPost, "/queries/"+query+"/false-positives", body)
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("mark %s on %s: %d %v", value, query, resp.StatusCode, got)
		}
	}
	mark(shodan, "192.0.2.2", "query")
	if _, body := viewObservables(""); body["total"] != 4.0 || body["falsePositives"] != 0.0 {
		t.Errorf("marked by one of two members: %v", body)
	}
	mark(censys, "192.0.2.2", "query")
	mark(shodan, "192.0.2.1", "org")
	_, body := viewObservables("?sort=observable.asc")
	if values(body) != "102/tcp,192.0.2.3" || body["falsePositives"] != 2.0 {
		t.Errorf("hidden False positives: %q %v", values(body), body["falsePositives"])
	}
	_, body = viewObservables("?fp=only&sort=observable.asc")
	if values(body) != "192.0.2.1,192.0.2.2" || body["items"].([]any)[0].(map[string]any)["falsePositive"] != true {
		t.Errorf("only False positives: %v", body)
	}
	if got := counts(); got != `{"distinct":2,"overlapPct":0}` {
		t.Errorf("overview counts without False positives: %s", got)
	}

	// U2b: key numbers, who found what, the trend and Events. Everything above was seen before the members joined, so
	// none of it is new in the view; a Shodan Run now finds .4, which is.
	now := time.Now().UTC()
	_, err = record.Handle(
		ctx,
		intelcmd.ExtractTarget{
			RunID:     "019c1d6e-0000-7000-8000-00000000c003",
			OrgID:     orgID,
			QueryID:   shodan,
			FetchedAt: now,
		},
		[]inteldomain.Observable{
			ip("192.0.2.4"),
			{Type: inteldomain.Port, Value: "102/tcp"},
			ip("192.0.2.2"),
		},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := ch.PrepareBatch(
		ctx,
		`INSERT INTO observable_sightings (org_id, query_id, run_id, type, value, seen_at, extractor)`,
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range [][2]string{{"ip", "192.0.2.4"}, {"port", "102/tcp"}, {"ip", "192.0.2.2"}} {
		err := batch.Append(orgID, shodan, "019c1d6e-0000-7000-8000-00000000c003", v[0], v[1], now, "test/1")
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := batch.Send(); err != nil {
		t.Fatal(err)
	}
	_, summary := viewer.do(http.MethodGet, "/unified-views/"+viewID+"/summary", nil)
	if summary["distinct"] != 3.0 || summary["overlapPct"] != 0.0 || summary["newObservables7d"] != 1.0 {
		t.Errorf("summary: %v", summary)
	}
	found := map[string]string{}
	for _, m := range summary["members"].([]any) {
		m := m.(map[string]any)
		found[m["query"].(map[string]any)["name"].(string)] = fmt.Sprintf("%v/%v", m["found"], m["unique"])
	}
	if found["S7 on Shodan"] != "2/2" || found["S7 on Censys"] != "1/1" {
		t.Errorf("who found what: %v", found)
	}
	today := now.Format(time.DateOnly)
	_, trend := viewer.do(
		http.MethodGet,
		"/unified-views/"+viewID+"/trend?from="+now.AddDate(0, 0, -2).Format(time.DateOnly)+"&to="+today,
		nil,
	)
	var todayRow map[string]any
	for _, d := range trend["days"].([]any) {
		if d := d.(map[string]any); d["date"] == today {
			todayRow = d
		}
	}
	if todayRow == nil || todayRow["distinct"] != 2.0 || todayRow["new"] != 1.0 {
		t.Errorf("trend today (the False positive .2 left out): %v", trend)
	}
	resp, _ = viewer.do(http.MethodGet, "/unified-views/"+viewID+"/trend?from=2026-11-30&to=2026-11-01", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("backwards range: %d", resp.StatusCode)
	}
	resp, body = analyst.do(
		http.MethodPost,
		"/queries/"+shodan+"/events",
		map[string]any{"name": "Advisory", "date": now.Add(-time.Hour).Format(time.RFC3339), "category": "advisory"},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("Event: %d %v", resp.StatusCode, body)
	}
	_, events := viewer.do(http.MethodGet, "/unified-views/"+viewID+"/events", nil)
	if items := events["items"].([]any); len(items) != 1 ||
		items[0].(map[string]any)["query"].(map[string]any)["name"] != "S7 on Shodan" ||
		items[0].(map[string]any)["event"].(map[string]any)["name"] != "Advisory" {
		t.Errorf("view Events: %v", events)
	}

	// Deleting a member Query takes it out of its views; the view stays, now with one member.
	if resp, _ := analyst.do(http.MethodDelete, "/queries/"+censys, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete Query: %d", resp.StatusCode)
	}
	_, after := viewer.do(http.MethodGet, "/unified-views/"+viewID, nil)
	m := after["members"].([]any)
	if len(m) != 1 || toJSON(after["connectors"]) != `["shodan"]` || after["updatedAt"] == view["updatedAt"] {
		t.Errorf("after deleting a member: %v", after)
	}
	resp, got = analyst.do(
		http.MethodPost,
		"/unified-views",
		map[string]any{"name": "v", "queryIds": []string{shodan, censys}},
	)
	if resp.StatusCode != http.StatusBadRequest ||
		!strings.Contains(toJSON(got), `"pointer":"/queryIds"`) {
		t.Errorf("a deleted Query as member: %d %v", resp.StatusCode, got)
	}

	// U3: rename and move with If-Match (author or Admin), add and remove members (not below 2), delete.
	path := "/unified-views/" + viewID
	resp, _ = viewer.do(http.MethodGet, path, nil)
	tag := resp.Header.Get("ETag")
	if tag == "" {
		t.Fatal("GET has no ETag")
	}
	resp, _ = analyst.do(http.MethodPatch, path, map[string]any{"name": "x"})
	if resp.StatusCode != http.StatusPreconditionRequired {
		t.Errorf("PATCH without If-Match: %d, want 428", resp.StatusCode)
	}
	for who, c := range map[string]*client{"Viewer": viewer, "other Analyst": other} {
		resp, _ := c.doWith(http.MethodPatch, path, map[string]any{"name": "x"}, map[string]string{"If-Match": tag})
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s renames: %d, want 403", who, resp.StatusCode)
		}
		if resp, _ := c.do(http.MethodDelete, path, nil); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s deletes: %d, want 403", who, resp.StatusCode)
		}
	}
	resp, got = analyst.doWith(
		http.MethodPatch,
		path,
		map[string]any{"folderId": "0190a000-0000-7000-8000-000000000000"},
		map[string]string{"If-Match": tag},
	)
	if resp.StatusCode != http.StatusBadRequest ||
		!strings.Contains(toJSON(got), `"pointer":"/folderId"`) {
		t.Errorf("unknown Folder: %d %v", resp.StatusCode, got)
	}
	resp, renamed := analyst.doWith(
		http.MethodPatch,
		path,
		map[string]any{"name": " S7 (NL) ", "description": "", "folderId": ""},
		map[string]string{"If-Match": tag},
	)
	if resp.StatusCode != http.StatusOK || renamed["name"] != "S7 (NL)" || renamed["description"] != "" ||
		renamed["folderId"] != nil ||
		resp.Header.Get("ETag") == tag {
		t.Errorf("rename and move to the top level: %d %v", resp.StatusCode, renamed)
	}
	resp, _ = analyst.doWith(http.MethodPatch, path, map[string]any{"name": "late"}, map[string]string{"If-Match": tag})
	if resp.StatusCode != http.StatusPreconditionFailed {
		t.Errorf("stale If-Match: %d, want 412", resp.StatusCode)
	}

	resp, got = analyst.do(
		http.MethodPost,
		path+"/members",
		map[string]any{"queryIds": []string{shodan}},
	)
	if resp.StatusCode != http.StatusBadRequest ||
		!strings.Contains(toJSON(got), "already in this view") {
		t.Errorf("add an existing member: %d %v", resp.StatusCode, got)
	}
	resp, _ = analyst.do(http.MethodPost, path+"/members", map[string]any{"queryIds": []string{censys}})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("add a deleted Query: %d, want 400", resp.StatusCode)
	}
	resp, _ = other.do(http.MethodPost, path+"/members", map[string]any{"queryIds": []string{third}})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("other Analyst adds: %d, want 403", resp.StatusCode)
	}
	resp, added := admin.do(http.MethodPost, path+"/members", map[string]any{"queryIds": []string{third}})
	if resp.StatusCode != http.StatusOK || len(added["members"].([]any)) != 2 || resp.Header.Get("ETag") == "" {
		t.Fatalf("Admin adds a member: %d %v", resp.StatusCode, added)
	}
	if resp, _ := analyst.do(http.MethodDelete, path+"/members/"+third, nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("remove below 2: %d, want 409", resp.StatusCode)
	}
	fourth := newQuery("DNP3", "shodan")
	resp, _ = analyst.do(http.MethodPost, path+"/members", map[string]any{"queryIds": []string{fourth}})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add a third member: %d", resp.StatusCode)
	}
	if resp, _ := analyst.do(http.MethodDelete, path+"/members/"+censys, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("remove a non-member: %d, want 404", resp.StatusCode)
	}
	resp, removed := analyst.do(http.MethodDelete, path+"/members/"+third, nil)
	if resp.StatusCode != http.StatusOK || len(removed["members"].([]any)) != 2 {
		t.Errorf("remove a member: %d %v", resp.StatusCode, removed)
	}
	resp, q := viewer.do(http.MethodGet, "/queries/"+third, nil)
	if resp.StatusCode != http.StatusOK || q["status"] != "active" {
		t.Errorf("a removed member keeps running: %d %v", resp.StatusCode, q)
	}

	if resp, _ := analyst.do(http.MethodDelete, path, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if resp, _ := viewer.do(http.MethodGet, path, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("deleted view: %d, want 404", resp.StatusCode)
	}
	if resp, _ := analyst.do(http.MethodDelete, path, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("delete again: %d, want 404", resp.StatusCode)
	}
	if got := names(""); got != "Modbus everywhere" {
		t.Errorf("list after delete: %q", got)
	}
	resp, q = viewer.do(http.MethodGet, "/queries/"+shodan, nil)
	if resp.StatusCode != http.StatusOK || q["name"] != "S7 on Shodan" {
		t.Errorf("a deleted view's Queries stay: %d", resp.StatusCode)
	}
}
