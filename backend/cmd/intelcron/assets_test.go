package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	identitypg "github.com/intelcron/intelcron/internal/identity/adapters/postgres"
	identitycmd "github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/platform/config"
)

// TestAssets runs Assets end to end on real PostgreSQL: Analysts and Admins add, change and delete any Asset (also in
// bulk), Viewers only read; values are checked and stored canonically, unique per type and value; the list filters,
// searches (an IP finds the ranges covering it) and sorts.
func TestAssets(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	const publicURL = "https://intelcron.example.org"
	pool, base := startAPI(ctx, t, config.Config{SecureCookies: true, PublicURL: publicURL})
	admin, analyst, other, viewer := signedInClients(ctx, t, base, publicURL, func() (string, error) {
		token, _, err := identitycmd.CreateAdmin{Store: identitypg.New(pool), Now: time.Now}.Handle(
			ctx,
			"Acme CTI",
			"ada@example.org",
			"Ada Admin",
		)
		return token, err
	})

	add := func(c *client, body map[string]any) (int, map[string]any) {
		t.Helper()
		resp, out := c.do(http.MethodPost, "/assets", body)
		return resp.StatusCode, out
	}
	status, rng := add(analyst, map[string]any{
		"type": "ip-range", "value": "62.45.0.0 - 62.45.255.255", "organization": " Acme Inc. ",
		"labels": []string{"NL", "nl", "OT"},
	})
	if status != http.StatusCreated || rng["value"] != "62.45.0.0-62.45.255.255" ||
		rng["organization"] != "Acme Inc." || len(rng["labels"].([]any)) != 2 ||
		rng["createdBy"].(map[string]any)["displayName"] != "ana" {
		t.Fatalf("add a range: %d %v", status, rng)
	}
	status, ip := add(admin, map[string]any{"type": "ip", "value": "62.45.10.10", "organization": "Acme, Inc."})
	if status != http.StatusCreated {
		t.Fatalf("add an IP: %d %v", status, ip)
	}
	status, dom := add(other, map[string]any{
		"type": "domain", "value": "Mail.Acme.example.", "organization": "Acme Inc.", "silenced": true,
	})
	if status != http.StatusCreated || dom["value"] != "mail.acme.example" || dom["silenced"] != true {
		t.Fatalf("add a domain: %d %v", status, dom)
	}
	if status, body := add(
		admin,
		map[string]any{"type": "domain", "value": "MAIL.acme.example", "organization": "X"},
	); status != http.StatusConflict ||
		!strings.Contains(toJSON(body), `"pointer":"/value"`) {
		t.Errorf("same type and value: %d %v, want 409", status, body)
	}
	if status, body := add(
		admin,
		map[string]any{"type": "ip-range", "value": "10.0.0.9-10.0.0.1", "organization": "X"},
	); status != http.StatusBadRequest ||
		!strings.Contains(toJSON(body), `"pointer":"/value"`) {
		t.Errorf("backwards range: %d %v, want 400", status, body)
	}
	if status, _ := add(
		viewer,
		map[string]any{"type": "ip", "value": "192.0.2.1", "organization": "X"},
	); status != http.StatusForbidden {
		t.Errorf("Viewer adds an Asset: %d, want 403", status)
	}

	list := func(c *client, query string) map[string]any {
		t.Helper()
		resp, out := c.do(http.MethodGet, "/assets"+query, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("list %s: %d %v", query, resp.StatusCode, out)
		}
		return out
	}
	values := func(page map[string]any) []string {
		out := []string{}
		for _, it := range page["items"].([]any) {
			out = append(out, it.(map[string]any)["value"].(string))
		}
		return out
	}
	all := list(viewer, "")
	if all["total"] != float64(3) ||
		strings.Join(values(all), " ") != "mail.acme.example 62.45.10.10 62.45.0.0-62.45.255.255" {
		t.Errorf("list (by type, then value): %v", values(all))
	}
	if got := values(list(viewer, "?q=62.45.10.10")); strings.Join(got, " ") != "62.45.10.10 62.45.0.0-62.45.255.255" {
		t.Errorf("search an IP finds the IP and the range covering it: %v", got)
	}
	if got := values(
		list(viewer, "?organization="+url.QueryEscape("Acme, Inc.")),
	); strings.Join(
		got,
		" ",
	) != "62.45.10.10" {
		t.Errorf("filter on an organization with a comma: %v", got)
	}
	if got := values(list(viewer, "?label=OT&silenced=false")); strings.Join(got, " ") != "62.45.0.0-62.45.255.255" {
		t.Errorf("filter on Label and silenced: %v", got)
	}
	if facets := toJSON(all["facets"]); !strings.Contains(facets, `"label":"IP range"`) ||
		!strings.Contains(facets, `{"count":2,"label":"Acme Inc.","value":"Acme Inc."}`) {
		t.Errorf("facets: %s", facets)
	}
	if resp, _ := viewer.do(http.MethodGet, "/assets?sort=type.asc", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown sort: %d, want 400", resp.StatusCode)
	}

	// Change: any Analyst may change any Asset; Viewers may not.
	resp, changed := other.do(http.MethodPatch, "/assets/"+rng["id"].(string), map[string]any{
		"value": "62.45.0.0-62.45.127.255", "description": "Office range",
	})
	if resp.StatusCode != http.StatusOK || changed["value"] != "62.45.0.0-62.45.127.255" ||
		changed["updatedBy"].(map[string]any)["displayName"] != "bob" ||
		changed["createdBy"].(map[string]any)["displayName"] != "ana" {
		t.Errorf("change a range: %d %v", resp.StatusCode, changed)
	}
	if resp, _ := viewer.do(
		http.MethodPatch,
		"/assets/"+rng["id"].(string),
		map[string]any{"silenced": true},
	); resp.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer changes an Asset: %d, want 403", resp.StatusCode)
	}
	if resp, _ := admin.do(
		http.MethodPatch,
		"/assets/"+ip["id"].(string),
		map[string]any{"type": "domain"},
	); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("an IP value as a domain: %d, want 400", resp.StatusCode)
	}

	// Bulk: silence, then delete; unknown ids are skipped.
	resp, bulk := analyst.do(http.MethodPost, "/assets/bulk", map[string]any{
		"action": "silence", "ids": []string{rng["id"].(string), ip["id"].(string), dom["id"].(string)},
	})
	if resp.StatusCode != http.StatusOK || bulk["affected"] != float64(2) {
		t.Errorf("bulk silence (one already silenced): %d %v", resp.StatusCode, bulk)
	}
	if resp, _ := viewer.do(
		http.MethodPost,
		"/assets/bulk",
		map[string]any{"action": "delete", "ids": []string{ip["id"].(string)}},
	); resp.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer bulk deletes: %d, want 403", resp.StatusCode)
	}
	resp, bulk = analyst.do(http.MethodPost, "/assets/bulk", map[string]any{
		"action": "delete", "ids": []string{ip["id"].(string), "0190a5f0-0000-7000-8000-000000000000"},
	})
	if resp.StatusCode != http.StatusOK || bulk["affected"] != float64(1) {
		t.Errorf("bulk delete: %d %v", resp.StatusCode, bulk)
	}
	if resp, _ := viewer.do(
		http.MethodDelete,
		"/assets/"+dom["id"].(string),
		nil,
	); resp.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer deletes an Asset: %d, want 403", resp.StatusCode)
	}
	if resp, _ := admin.do(
		http.MethodDelete,
		"/assets/"+dom["id"].(string),
		nil,
	); resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete an Asset: %d, want 204", resp.StatusCode)
	}
	if resp, _ := admin.do(
		http.MethodDelete,
		"/assets/"+dom["id"].(string),
		nil,
	); resp.StatusCode != http.StatusNotFound {
		t.Errorf("delete it again: %d, want 404", resp.StatusCode)
	}
	if got := list(viewer, ""); got["total"] != float64(1) {
		t.Errorf("after deletes: %v", values(got))
	}
}

// TestAssetsCSV runs the Asset CSV end to end on real PostgreSQL: the sample uploads as it is; an upload adds new
// Assets and updates existing ones (never deletes), all or nothing with the bad rows listed; Viewers may export
// but not upload; the export is in the upload format, with the list's filters.
func TestAssetsCSV(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	const publicURL = "https://intelcron.example.org"
	pool, base := startAPI(ctx, t, config.Config{SecureCookies: true, PublicURL: publicURL})
	admin, analyst, _, viewer := signedInClients(ctx, t, base, publicURL, func() (string, error) {
		token, _, err := identitycmd.CreateAdmin{Store: identitypg.New(pool), Now: time.Now}.Handle(
			ctx,
			"Acme CTI",
			"ada@example.org",
			"Ada Admin",
		)
		return token, err
	})
	upload := func(c *client, text string) (int, map[string]any) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, c.base+"/assets/import",
			strings.NewReader(text))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "text/csv")
		req.Header.Set("Cookie", c.cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		out := map[string]any{}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	status, sample, header := exportCSV(t, viewer, "/assets/sample")
	if status != http.StatusOK || !strings.Contains(header.Get("Content-Disposition"), "intelcron-assets-sample.csv") ||
		!strings.HasPrefix(sample, "type,value,organization,description,labels,silenced\n") {
		t.Fatalf("sample: %d %q %v", status, sample, header)
	}
	if status, body := upload(viewer, sample); status != http.StatusForbidden {
		t.Errorf("Viewer uploads: %d %v, want 403", status, body)
	}
	status, res := upload(analyst, "\xef\xbb\xbf"+sample)
	if status != http.StatusOK || res["created"] != float64(4) || res["updated"] != float64(0) {
		t.Fatalf("upload the sample: %d %v", status, res)
	}

	// Again with one change and one new line: one updated, one created, the rest unchanged; nothing deleted.
	again := strings.Replace(sample, "Mail gateway", "Mail relay", 1) +
		"domain,WWW.Acme.example.,Acme Inc.,,,\n"
	status, res = upload(admin, again)
	if status != http.StatusOK || res["created"] != float64(1) || res["updated"] != float64(1) ||
		res["unchanged"] != float64(3) {
		t.Fatalf("upload again: %d %v", status, res)
	}

	// Any bad line refuses the whole file, listing each one.
	bad := "Value,Type,Organization\n" +
		"192.0.2.99,ip,New Inc.\n" +
		"10.0.0.9-10.0.0.1,ip-range,X\n" +
		"*.acme.example,domain,X\n" +
		"192.0.2.99,ip,Again\n" +
		"192.0.2.7,host,X\n"
	status, problem := upload(admin, bad)
	text := toJSON(problem)
	if status != http.StatusBadRequest || !strings.Contains(text, `"/rows/3/value"`) ||
		!strings.Contains(text, `"/rows/4/value"`) || !strings.Contains(text, `"/rows/5/value"`) ||
		!strings.Contains(text, `"/rows/6/type"`) || !strings.Contains(text, "4 rows are not valid") {
		t.Errorf("bad upload: %d %s", status, text)
	}
	if status, body := upload(admin, "type,value\nip,192.0.2.1\n"); status != http.StatusBadRequest ||
		!strings.Contains(toJSON(body), "organization") {
		t.Errorf("missing column: %d %v", status, body)
	}

	// The export is in the upload format, filtered like the list; a guarded value reads back the same.
	status, exported, header := exportCSV(t, viewer, "/assets/export?type=domain&sort=value.asc")
	if status != http.StatusOK || !strings.Contains(header.Get("Content-Disposition"), "intelcron-assets-") {
		t.Fatalf("export: %d %v", status, header)
	}
	rows := csvRows(t, exported)
	if len(rows) != 3 || rows[1][1] != "mail.example.org" || rows[1][5] != "true" || rows[2][1] != "www.acme.example" {
		t.Errorf("export rows: %v", rows)
	}
	if status, _, _ := exportCSV(t, viewer, "/assets/export?sort=nope"); status != http.StatusBadRequest {
		t.Errorf("export with a bad sort: %d, want 400", status)
	}
	status, res = upload(admin, exported)
	if status != http.StatusOK || res["unchanged"] != float64(2) {
		t.Errorf("upload the export again: %d %v", status, res)
	}
	full := exportCSVText(t, viewer)
	if !strings.Contains(full, "Mail relay") || strings.Count(full, "\n") != 6 {
		t.Errorf("full export: %q", full)
	}
}

func exportCSVText(t *testing.T, c *client) string {
	t.Helper()
	_, text, _ := exportCSV(t, c, "/assets/export")
	return text
}
