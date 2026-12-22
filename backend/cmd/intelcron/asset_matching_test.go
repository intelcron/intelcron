package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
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
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/database"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// TestAssetMatching runs Asset matching end to end on real PostgreSQL and ClickHouse (ADR-0021): every Asset change
// that can change matches bumps the generation and queues rematch_assets in its transaction (silencing, a changed
// description and an upload that only updates do not); the extract step matches the Observables new to the
// Organization with the current Assets; a rescan adds the matches of Observables seen before an Asset existed and
// removes those of a changed or deleted Asset; the list shows the count per Asset and whether a rescan is pending.
// The Observable lists then show the Asset badge, count and filter on the matches, the side panel the Assets, and the
// exports take the filter. Only Observables of a Tracked Observable type match, and that follows a change of the types
// at once.
func TestAssetMatching(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	const publicURL = "https://intelcron.example.org"
	pool, base, chWorkers := startStack(ctx, t, config.Config{SecureCookies: true, PublicURL: publicURL})
	_, analyst, _, viewer := signedInClients(ctx, t, base, publicURL, func() (string, error) {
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
	matching := newAssetMatching(pool, ch, inserter)

	// It tracks IPs, domains and URLs (a Shodan Query's default is IP and port).
	_, query := analyst.do(http.MethodPost, "/queries", map[string]any{
		"name": "Exposed (NL)", "connector": "shodan", "query": "country:NL",
		"schedule":     map[string]string{"kind": "preset", "value": "daily"},
		"trackedTypes": []string{"ip", "port", "domain", "url"},
	})
	queryID := query["id"].(string)
	var orgID string
	if err := pool.QueryRow(ctx, `SELECT org_id::text FROM queries WHERE id = $1`, queryID).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	generation := func() int64 {
		t.Helper()
		var g int64
		_ = pool.QueryRow(ctx, `SELECT generation FROM asset_generations WHERE org_id = $1`, orgID).Scan(&g)
		return g
	}
	// rematch runs the rematch_assets job of the current generation, as a worker would.
	rematch := func() {
		t.Helper()
		gen := generation()
		if n := count(`SELECT count(*) FROM river_job WHERE kind = 'rematch_assets'
			AND args->>'org_id' = $1 AND (args->>'generation')::bigint = $2`, orgID, gen); n != 1 {
			t.Fatalf("generation %d: %d rematch_assets jobs queued, want 1", gen, n)
		}
		if _, err := matching.rematch.Handle(ctx, orgID, gen); err != nil {
			t.Fatal(err)
		}
	}
	record := intelcmd.RecordObservables{
		State:  intelch.NewObservableState(ch),
		Lock:   intelpg.NewOrgLocks(pool),
		Assets: assetMatcher{matching.matchNew},
	}
	runs := 0
	// see records a complete Run of the Query that saw these Observables (the extract step's recording).
	see := func(observables ...inteldomain.Observable) {
		t.Helper()
		runs++
		target := intelcmd.ExtractTarget{
			RunID: fmt.Sprintf("0193a000-0000-7000-8000-%012d", runs), OrgID: orgID, QueryID: queryID,
			FetchedAt: time.Now().Add(time.Duration(runs-10) * time.Minute),
		}
		if _, err := record.Handle(ctx, target, observables, nil); err != nil {
			t.Fatal(err)
		}
	}
	// list returns the matches per Asset value, and whether a rescan is pending (as a Viewer: everyone reads it).
	list := func() (map[string]int, bool) {
		t.Helper()
		resp, page := viewer.do(http.MethodGet, "/assets", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("list: %d %v", resp.StatusCode, page)
		}
		out := map[string]int{}
		for _, it := range page["items"].([]any) {
			a := it.(map[string]any)
			out[a["value"].(string)] = int(a["matches"].(float64))
		}
		return out, page["matchingPending"].(bool)
	}
	check := func(step string, want map[string]int, wantPending bool) {
		t.Helper()
		got, pending := list()
		if toJSON(got) != toJSON(want) || pending != wantPending {
			t.Errorf("%s: matches %v pending %v, want %v pending %v", step, got, pending, want, wantPending)
		}
	}
	add := func(body map[string]any) string {
		t.Helper()
		resp, a := analyst.do(http.MethodPost, "/assets", body)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("add %v: %d %v", body, resp.StatusCode, a)
		}
		return a["id"].(string)
	}
	ip := func(v string) inteldomain.Observable { return inteldomain.Observable{Type: inteldomain.IP, Value: v} }
	dom := func(v string) inteldomain.Observable {
		return inteldomain.Observable{Type: inteldomain.Domain, Value: v}
	}
	url := func(v string) inteldomain.Observable { return inteldomain.Observable{Type: inteldomain.URL, Value: v} }

	// Observables seen before any Asset exists: nothing to match.
	see(ip("192.0.2.10"), ip("198.51.100.1"), dom("acme.example"),
		inteldomain.Observable{Type: inteldomain.Port, Value: "443/tcp"})
	if g := generation(); g != 0 {
		t.Fatalf("generation before any Asset: %d", g)
	}

	// Three Assets: three generations, three jobs; the list says a rescan is pending until it ran.
	rangeID := add(map[string]any{"type": "ip-range", "value": "192.0.2.0-192.0.2.255", "organization": "Acme"})
	ipID := add(map[string]any{"type": "ip", "value": "192.0.2.10", "organization": "Acme"})
	domainID := add(map[string]any{"type": "domain", "value": "acme.example", "organization": "Acme"})
	if g := generation(); g != 3 {
		t.Errorf("generation after three Assets: %d, want 3", g)
	}
	check("added, not rescanned", map[string]int{
		"192.0.2.0-192.0.2.255": 0, "192.0.2.10": 0, "acme.example": 0,
	}, true)
	// An older generation's job does nothing: the newest one is queued.
	if res, err := matching.rematch.Handle(ctx, orgID, 1); err != nil || !res.Outdated {
		t.Errorf("job of generation 1: %+v %v, want outdated", res, err)
	}
	rematch()
	check("rescanned", map[string]int{"192.0.2.0-192.0.2.255": 1, "192.0.2.10": 1, "acme.example": 1}, false)

	// A new Run: the extract step matches what is new to the Organization at once (the IP in the range, a URL whose
	// host is the domain), without a rescan.
	see(ip("192.0.2.10"), ip("192.0.2.77"), url("https://ACME.example./login"), url("http://192.0.2.10:8080/"))
	check("extract step", map[string]int{"192.0.2.0-192.0.2.255": 3, "192.0.2.10": 2, "acme.example": 2}, false)

	// Silencing, or changing the organization, changes no match: no new generation.
	if resp, got := analyst.do(http.MethodPost, "/assets/bulk", map[string]any{
		"action": "silence", "ids": []string{ipID},
	}); resp.StatusCode != http.StatusOK {
		t.Fatalf("silence: %d %v", resp.StatusCode, got)
	}
	if resp, got := analyst.do(http.MethodPatch, "/assets/"+ipID, map[string]any{"organization": "Acme NL"}); resp.
		StatusCode != http.StatusOK {
		t.Fatalf("change organization: %d %v", resp.StatusCode, got)
	}
	if g := generation(); g != 3 {
		t.Errorf("generation after silence and organization change: %d, want 3", g)
	}

	// Changing the range's value: its old matches go, its new ones come with the rescan.
	if resp, got := analyst.do(http.MethodPatch, "/assets/"+rangeID, map[string]any{
		"value": "198.51.100.0-198.51.100.255",
	}); resp.StatusCode != http.StatusOK {
		t.Fatalf("change range: %d %v", resp.StatusCode, got)
	}
	check("range changed, not rescanned", map[string]int{
		"198.51.100.0-198.51.100.255": 3, "192.0.2.10": 2, "acme.example": 2,
	}, true)
	rematch()
	check("range changed", map[string]int{"198.51.100.0-198.51.100.255": 1, "192.0.2.10": 2, "acme.example": 2}, false)

	// Deleting the domain removes its matches.
	if resp, got := analyst.do(http.MethodDelete, "/assets/"+domainID, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d %v", resp.StatusCode, got)
	}
	rematch()
	check("domain deleted", map[string]int{"198.51.100.0-198.51.100.255": 1, "192.0.2.10": 2}, false)
	var stored uint64
	if err := ch.QueryRow(ctx, `SELECT count() FROM asset_matches FINAL WHERE org_id = toUUID(?) AND removed = 0`,
		orgID).Scan(&stored); err != nil || stored != 3 {
		t.Errorf("stored matches: %d (%v), want 3", stored, err)
	}

	// An upload that only updates Assets changes no match; one that adds an Asset does.
	upload := func(text string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, analyst.base+"/assets/import",
			strings.NewReader(text))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "text/csv")
		req.Header.Set("Cookie", analyst.cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			var body map[string]any
			_ = json.NewDecoder(resp.Body).Decode(&body)
			t.Fatalf("upload: %d %v", resp.StatusCode, body)
		}
	}
	header := "type,value,organization,description,labels,silenced\n"
	upload(header + "ip,192.0.2.10,Acme BE,,,false\n")
	if g := generation(); g != 5 {
		t.Errorf("generation after an updating upload: %d, want 5", g)
	}
	upload(header + "ip,192.0.2.10,Acme BE,,,false\nip,192.0.2.77,Acme BE,,,false\n")
	rematch()
	check("upload added an IP", map[string]int{
		"198.51.100.0-198.51.100.255": 1, "192.0.2.10": 2, "192.0.2.77": 1,
	}, false)

	// The Observables now matched an Asset: the range's IP, the IP Asset's IP and the URL on it, the uploaded IP.
	matched := []string{"192.0.2.10", "192.0.2.77", "198.51.100.1", "http://192.0.2.10:8080/"} // sorted
	// observables checks one list: its matched values (asset=match), and the badge and count on the full list.
	observables := func(name, path, join string) {
		t.Helper()
		resp, page := viewer.do(http.MethodGet, path+join+"asset=match&pageSize=100", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %v", name, resp.StatusCode, page)
		}
		var got []string
		for _, it := range page["items"].([]any) {
			o := it.(map[string]any)
			got = append(got, o["value"].(string))
			if o["matchesAsset"] != true {
				t.Errorf("%s: %v listed by the filter without the badge", name, o["value"])
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, matched) || int(page["total"].(float64)) != len(matched) {
			t.Errorf("%s, asset=match: %v (total %v), want %v", name, got, page["total"], matched)
		}
		_, page = viewer.do(http.MethodGet, path+join+"pageSize=100", nil)
		badges := 0
		for _, it := range page["items"].([]any) {
			o := it.(map[string]any)
			if want := slices.Contains(matched, o["value"].(string)); o["matchesAsset"] != want {
				t.Errorf("%s: %v matchesAsset %v, want %v", name, o["value"], o["matchesAsset"], want)
			} else if want {
				badges++
			}
		}
		if n := int(page["assetMatches"].(float64)); n != len(matched) || badges != len(matched) {
			t.Errorf("%s: assetMatches %d, badges %d, want %d", name, n, badges, len(matched))
		}
	}
	observables("overview", "/observables", "?")
	observables("Query", "/queries/"+queryID+"/observables", "?show=all&")
	_, other := analyst.do(http.MethodPost, "/queries", map[string]any{
		"name": "Exposed (BE)", "connector": "censys", "query": "location.country: Belgium",
		"schedule": map[string]string{"kind": "preset", "value": "daily"},
	})
	resp, view := analyst.do(http.MethodPost, "/unified-views", map[string]any{
		"name": "Exposed", "queryIds": []string{queryID, other["id"].(string)},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create view: %d %v", resp.StatusCode, view)
	}
	observables("Unified view", "/unified-views/"+view["id"].(string)+"/observables", "?show=all&")

	// A False positive leaves the count and the filter (the fp filter hides it by default).
	if resp, got := analyst.do(http.MethodPost, "/queries/"+queryID+"/false-positives", map[string]any{
		"observables": []map[string]string{{"type": "ip", "value": "192.0.2.77"}}, "reason": "honeypot",
	}); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("mark: %d %v", resp.StatusCode, got)
	}
	_, page := viewer.do(http.MethodGet, "/queries/"+queryID+"/observables?show=all", nil)
	if n := int(page["assetMatches"].(float64)); n != len(matched)-1 {
		t.Errorf("assetMatches without the False positive: %d, want %d", n, len(matched)-1)
	}

	// The side panel lists the Assets an Observable matches (the upload un-silenced the IP); the URL on an IP matches
	// the IP Asset.
	assets := func(typ, value string) string {
		t.Helper()
		resp, got := viewer.do(
			http.MethodGet,
			"/observable-sightings?type="+typ+"&value="+neturl.QueryEscape(value),
			nil,
		)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("side panel %s: %d %v", value, resp.StatusCode, got)
		}
		var out []string
		for _, it := range got["assets"].([]any) {
			a := it.(map[string]any)
			out = append(out, fmt.Sprintf("%s %s %s %v", a["type"], a["value"], a["organization"], a["silenced"]))
		}
		return strings.Join(out, "; ")
	}
	for _, c := range []struct{ typ, value, want string }{
		{"ip", "192.0.2.10", "ip 192.0.2.10 Acme BE false"},
		{"url", "http://192.0.2.10:8080/", "ip 192.0.2.10 Acme BE false"},
		{"ip", "198.51.100.1", "ip-range 198.51.100.0-198.51.100.255 Acme false"},
		{"domain", "acme.example", ""},
	} {
		if got := assets(c.typ, c.value); got != c.want {
			t.Errorf("side panel %s: %q, want %q", c.value, got, c.want)
		}
	}

	// The export takes the filter: one row per matched Observable (one Query found each), the False positive hidden.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, viewer.base+"/observables/export?asset=match", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", viewer.cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, _ := io.ReadAll(res.Body)
	if lines := strings.Count(strings.TrimSpace(string(body)), "\n"); res.StatusCode != http.StatusOK ||
		lines != len(matched)-1 {
		t.Errorf("export asset=match: %d, %d rows, want %d:\n%s", res.StatusCode, lines, len(matched)-1, body)
	}

	// The Assets tabs: one row per Observable and Asset it matches, without the False positive; the export has all.
	wantObs := slices.DeleteFunc(slices.Clone(matched), func(v string) bool { return v == "192.0.2.77" })
	assetTab := func(name, path string) {
		t.Helper()
		resp, page := viewer.do(http.MethodGet, path+"?pageSize=100", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s Assets tab: %d %v", name, resp.StatusCode, page)
		}
		var rows []string
		obs := map[string]bool{}
		for _, it := range page["items"].([]any) {
			m := it.(map[string]any)
			a := m["asset"].(map[string]any)
			obs[m["observableValue"].(string)] = true
			rows = append(
				rows,
				fmt.Sprintf("%s → %s %s (%s)", m["observableValue"], a["type"], a["value"], a["organization"]),
			)
		}
		var got []string
		for v := range obs {
			got = append(got, v)
		}
		slices.Sort(got)
		want := slices.Sorted(slices.Values(wantObs))
		if !slices.Equal(got, want) || int(page["total"].(float64)) != len(rows) || page["assets"].(float64) == 0 {
			t.Errorf("%s Assets tab: %v (total %v), want Observables %v", name, rows, page["total"], want)
		}
		if !slices.Contains(rows, "192.0.2.10 → ip 192.0.2.10 (Acme BE)") ||
			!slices.Contains(rows, "http://192.0.2.10:8080/ → ip 192.0.2.10 (Acme BE)") ||
			!slices.Contains(rows, "198.51.100.1 → ip-range 198.51.100.0-198.51.100.255 (Acme)") {
			t.Errorf("%s: rows %v", name, rows)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, viewer.base+path+"/export", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", viewer.cookie)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, _ := io.ReadAll(res.Body)
		text := strings.TrimSpace(string(body))
		if res.StatusCode != http.StatusOK ||
			!strings.HasPrefix(text, "organization,asset_type,asset_value,observable_type,observable_value\n") ||
			strings.Count(text, "\n") != len(rows) ||
			!strings.Contains(text, "Acme,ip-range,198.51.100.0-198.51.100.255,ip,198.51.100.1") ||
			!strings.Contains(res.Header.Get("Content-Disposition"), "intelcron-asset-matches-") {
			t.Errorf("%s export: %d %q\n%s", name, res.StatusCode, res.Header.Get("Content-Disposition"), text)
		}
	}
	assetTab("Query", "/queries/"+queryID+"/asset-matches")
	assetTab("Unified view", "/unified-views/"+view["id"].(string)+"/asset-matches")
	if resp, _ := viewer.do(http.MethodGet, "/queries/0193a000-0000-7000-8000-000000000000/asset-matches", nil); resp.
		StatusCode != http.StatusNotFound {
		t.Errorf("unknown Query: %d", resp.StatusCode)
	}

	// No longer tracking URLs: the URL on the IP Asset matches nothing, everywhere, at once (no rescan); the other
	// member of the view (Censys, IP and port) did not find it. Tracking them again brings the match back.
	track := func(types ...string) {
		t.Helper()
		got, _ := analyst.do(http.MethodGet, "/queries/"+queryID, nil)
		if resp, body := analyst.doWith(http.MethodPatch, "/queries/"+queryID, map[string]any{"trackedTypes": types},
			map[string]string{"If-Match": got.Header.Get("ETag")}); resp.StatusCode != http.StatusOK {
			t.Fatalf("tracked types %v: %d %v", types, resp.StatusCode, body)
		}
	}
	const onIP = "http://192.0.2.10:8080/"
	track("ip", "port", "domain")
	matched = slices.DeleteFunc(matched, func(v string) bool { return v == onIP })
	// The False positive is still marked: show them all, so the lists' counts are those of matched.
	observables("overview, URLs not tracked", "/observables", "?fp=include&")
	observables("Query, URLs not tracked", "/queries/"+queryID+"/observables", "?show=all&fp=include&")
	observables("Unified view, URLs not tracked", "/unified-views/"+view["id"].(string)+"/observables",
		"?show=all&fp=include&")
	if got := assets("url", onIP); got != "" {
		t.Errorf("side panel %s, URLs not tracked: %q, want none", onIP, got)
	}
	check("URLs not tracked", map[string]int{"198.51.100.0-198.51.100.255": 1, "192.0.2.10": 1, "192.0.2.77": 1}, false)
	_, page = viewer.do(http.MethodGet, "/queries/"+queryID+"/asset-matches?pageSize=100", nil)
	for _, it := range page["items"].([]any) {
		if v := it.(map[string]any)["observableValue"]; v == onIP {
			t.Errorf("Assets tab, URLs not tracked: lists %v", v)
		}
	}
	track("ip", "port", "domain", "url")
	if got := assets("url", onIP); got != "ip 192.0.2.10 Acme BE false" {
		t.Errorf("side panel %s, URLs tracked again: %q", onIP, got)
	}
	check("URLs tracked again", map[string]int{
		"198.51.100.0-198.51.100.255": 1, "192.0.2.10": 2, "192.0.2.77": 1,
	}, false)

	// A Query that tracks no type an Asset can match has no matches.
	track("port")
	_, page = viewer.do(http.MethodGet, "/queries/"+queryID+"/asset-matches?pageSize=100", nil)
	if n := int(page["total"].(float64)); n != 0 {
		t.Errorf("Assets tab, only ports tracked: %d rows, want 0", n)
	}
	_, page = viewer.do(http.MethodGet, "/queries/"+queryID+"/observables?show=all&fp=include", nil)
	if n := int(page["assetMatches"].(float64)); n != 0 {
		t.Errorf("assetMatches, only ports tracked: %d, want 0", n)
	}
}
