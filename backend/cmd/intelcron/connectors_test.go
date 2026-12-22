package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	collectionpg "github.com/intelcron/intelcron/internal/collection/adapters/postgres"
	collectionquery "github.com/intelcron/intelcron/internal/collection/app/query"
	collectiondomain "github.com/intelcron/intelcron/internal/collection/domain"
	identitypg "github.com/intelcron/intelcron/internal/identity/adapters/postgres"
	identitycmd "github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/secrets"
)

// TestConnectorsAndAPIKeys runs the Connectors slice end to end on real databases: Organization state,
// keys from environment variables (read-only), stored encrypted keys, personal keys, permissions per role,
// enabling/disabling, and the key resolver on the real store. Keys never appear in responses or in the
// database in plain text.
func TestConnectorsAndAPIKeys(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	const (
		shodanEnvKey = "shodan-env-key-1234"
		censysOrgKey = "censys-org-key-ABCD"
	)
	t.Setenv("SHODAN_API_KEY", shodanEnvKey)
	t.Setenv("CENSYS_CLIENT_ID", "")
	t.Setenv("CENSYS_CLIENT_SECRET", "")
	masterKey := bytes.Repeat([]byte{42}, 32)
	const publicURL = "https://intelcron.example.org"
	// A fake Shodan: it knows only the environment key; each search uses one query credit.
	fixture, err := os.ReadFile("../../internal/connectors/shodan/testdata/host_search_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var creditsUsed atomic.Int32
	fakeShodan := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != shodanEnvKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api-info":
			_, _ = fmt.Fprintf(
				w,
				`{"plan":"dev","query_credits":%d,"usage_limits":{"query_credits":100}}`,
				85-creditsUsed.Load(),
			)
		case "/shodan/host/search":
			if strings.Contains(r.URL.Query().Get("query"), "bad:") {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error": "Invalid search query"}`))
				return
			}
			creditsUsed.Add(1)
			_, _ = w.Write(fixture)
		}
	}))
	defer fakeShodan.Close()
	pool, base := startAPI(
		ctx,
		t,
		config.Config{SecureCookies: true, PublicURL: publicURL, SecretKey: masterKey, ShodanBaseURL: fakeShodan.URL},
	)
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
	signIn := func(email, setupToken string) (*client, string) {
		t.Helper()
		resp, _ := anon.do(http.MethodPost, "/password-setup", map[string]string{"token": setupToken, "password": pw})
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("password for %s: %d", email, resp.StatusCode)
		}
		resp, body := anon.do(http.MethodPost, "/sessions", map[string]string{"email": email, "password": pw})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("sign in %s: %d", email, resp.StatusCode)
		}
		return &client{
			t:      t,
			base:   base,
			cookie: strings.SplitN(resp.Header.Get("Set-Cookie"), ";", 2)[0],
		}, body["id"].(string)
	}
	admin, _ := signIn("ada@example.org", token)
	invite := func(email, role string) (*client, string) {
		t.Helper()
		_, body := admin.do(http.MethodPost, "/users", map[string]string{"email": email, "role": role})
		url := body["setupLink"].(map[string]any)["url"].(string)
		return signIn(email, strings.TrimPrefix(url, publicURL+"/setup-password#token="))
	}
	analyst, analystID := invite("ana@example.org", "analyst")
	viewer, _ := invite("vic@example.org", "viewer")

	byID := func(c *client) map[string]map[string]any {
		t.Helper()
		resp, body := c.do(http.MethodGet, "/connectors", nil)
		if resp.StatusCode != http.StatusOK || body["keyStorage"] != true {
			t.Fatalf("list: %d %v", resp.StatusCode, body)
		}
		out := map[string]map[string]any{}
		for _, item := range body["items"].([]any) {
			m := item.(map[string]any)
			out[m["id"].(string)] = m
		}
		return out
	}
	orgKey := func(c map[string]any) string {
		k := c["organizationKey"].(map[string]any)
		last4, _ := k["last4"].(string)
		return k["source"].(string) + ":" + last4
	}

	// Initial state: all enabled; Shodan's key from the environment, read-only.
	all := byID(viewer)
	if len(all) != 4 || all["shodan"]["enabled"] != true || orgKey(all["shodan"]) != "env:1234" ||
		orgKey(all["censys"]) != "none:" ||
		all["shodan"]["organizationKey"].(map[string]any)["envVars"].([]any)[0] != "SHODAN_API_KEY" {
		t.Fatalf("initial state: %v", all)
	}
	const replacementKey = "replace-env-key"
	resp, body := admin.do(http.MethodPut, "/connectors/shodan/api-key", map[string]string{"apiKey": replacementKey})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(toJSON(body), "environment variable") {
		t.Errorf("set a key that comes from the environment: %d %v", resp.StatusCode, body)
	}

	// Admins set the Organization key, stored encrypted; nobody else may.
	resp, _ = analyst.do(
		http.MethodPut,
		"/connectors/censys/api-key",
		map[string]string{"apiKey": censysOrgKey},
	)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Analyst sets the Organization key: %d", resp.StatusCode)
	}
	resp, body = admin.do(http.MethodPut, "/connectors/censys/api-key", map[string]string{"apiKey": "with space"})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(toJSON(body), `"pointer":"/apiKey"`) {
		t.Errorf("invalid key: %d %v", resp.StatusCode, body)
	}
	resp, body = admin.do(
		http.MethodPut,
		"/connectors/censys/api-key",
		map[string]string{"apiKey": " " + censysOrgKey + " "},
	)
	if resp.StatusCode != http.StatusOK || orgKey(body) != "stored:ABCD" ||
		strings.Contains(toJSON(body), "censys-org-key") {
		t.Errorf("set Organization key: %d %v", resp.StatusCode, body)
	}

	// Personal keys: Analysts and Admins, never Viewers; each sees only their own.
	resp, _ = viewer.do(
		http.MethodPut,
		"/connectors/censys/my-api-key",
		map[string]string{"apiKey": "vic-personal-key"},
	)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer sets a personal key: %d", resp.StatusCode)
	}
	resp, body = analyst.do(
		http.MethodPut,
		"/connectors/censys/my-api-key",
		map[string]string{"apiKey": "ana-personal-WXYZ"},
	)
	if resp.StatusCode != http.StatusOK || body["personalKey"].(map[string]any)["last4"] != "WXYZ" ||
		strings.Contains(toJSON(body), "ana-personal") {
		t.Errorf("set personal key: %d %v", resp.StatusCode, body)
	}
	if byID(admin)["censys"]["personalKey"].(map[string]any)["set"] != false {
		t.Error("Ada must not see Ana's personal key as her own")
	}

	// Nothing readable in the database.
	var plain int
	err = pool.QueryRow(
		ctx,
		`SELECT count(*) FROM connector_api_keys WHERE position(convert_to('censys-org-key', 'UTF8') in ciphertext) > 0
		OR position(convert_to('ana-personal', 'UTF8') in ciphertext) > 0`,
	).Scan(
		&plain,
	)
	if err != nil ||
		plain != 0 {
		t.Errorf("plain-text keys in the database: %d %v", plain, err)
	}

	// The resolver on the real store: personal, then environment, then stored; disabled Connectors refuse.
	box, _ := secrets.New(masterKey)
	resolver := collectionquery.ResolveAPIKey{Store: collectionpg.New(pool), Opener: box, Env: func(k string) string {
		return map[string]string{"SHODAN_API_KEY": shodanEnvKey}[k]
	}}
	var orgID string
	err = pool.QueryRow(ctx, `SELECT org_id::text FROM users WHERE email = 'ana@example.org'`).Scan(&orgID)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		user      string
		connector collectiondomain.ConnectorID
		want      string
	}{
		"Ana on Censys: personal":       {analystID, collectiondomain.Censys, "ana-personal-WXYZ"},
		"Ada on Censys: stored org key": {"", collectiondomain.Censys, censysOrgKey},
		"Ana on Shodan: env":            {analystID, collectiondomain.Shodan, shodanEnvKey},
	} {
		if k, err := resolver.Handle(ctx, orgID, c.user, c.connector); err != nil || k.Key != c.want {
			t.Errorf("%s: %q %v", name, k.Key, err)
		}
	}
	if _, err := resolver.Handle(ctx, orgID, analystID, collectiondomain.VirusTotal); err == nil {
		t.Error("VirusTotal without a key: want an error")
	}

	// Key check (Shodan): the key Ana's searches would use, with plan and credits; not for Viewers or Censys.
	resp, body = analyst.do(http.MethodPost, "/connectors/shodan/key-check", nil)
	if resp.StatusCode != http.StatusOK || body["valid"] != true || body["keyUsed"] != "env" || body["plan"] != "dev" ||
		toJSON(body["quota"]) != `{"limit":100,"used":15}` || strings.Contains(toJSON(body), shodanEnvKey) {
		t.Errorf("key check: %d %v", resp.StatusCode, body)
	}
	resp, _ = viewer.do(
		http.MethodPost,
		"/connectors/shodan/key-check",
		nil,
	)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer key check: %d", resp.StatusCode)
	}
	resp, _ = analyst.do(
		http.MethodPost,
		"/connectors/virustotal/key-check",
		nil,
	)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("VirusTotal key check: %d, want 409 (not supported yet)", resp.StatusCode)
	}

	// Test search: first page, Observable counts through intel, real credits used; one run per Idempotency-Key.
	testSearch := func(c *client, connector, q, key string) (result, map[string]any) {
		t.Helper()
		req, err := http.NewRequestWithContext(
			ctx,
			http.MethodPost,
			base+"/connectors/"+connector+"/test-search",
			strings.NewReader(toJSON(map[string]string{"query": q})),
		)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Cookie", c.cookie)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		out := map[string]any{}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return result{StatusCode: resp.StatusCode, Header: resp.Header}, out
	}
	res, body := testSearch(analyst, "shodan", `http.title:"Danfoss" country:NL`, "ts-1")
	const wantCounts = `[{"count":3,"type":"ip"},{"count":3,"type":"domain"},{"count":2,"type":"url"},` +
		`{"count":0,"type":"hash"},{"count":3,"type":"asn"},{"count":4,"type":"port"}]`
	if res.StatusCode != http.StatusOK || body["totalResults"] != 4.0 || body["keyUsed"] != "env" ||
		toJSON(body["quota"]) != `{"estimate":1,"used":1}` || len(body["sample"].([]any)) != 4 ||
		toJSON(body["observableCounts"]) != wantCounts {
		t.Errorf("Test search: %d %v", res.StatusCode, body)
	}
	if res, _ = testSearch(analyst, "shodan", "port:22", "ts-1"); res.StatusCode != http.StatusConflict {
		t.Errorf("same Idempotency-Key: %d, want 409", res.StatusCode)
	}
	if res, _ = testSearch(analyst, "shodan", "port:22", ""); res.StatusCode != http.StatusBadRequest {
		t.Errorf("no Idempotency-Key: %d, want 400", res.StatusCode)
	}
	res, body = testSearch(
		analyst,
		"shodan",
		"bad:query",
		"ts-2",
	)
	if res.StatusCode != http.StatusBadRequest ||
		!strings.Contains(toJSON(body), `"pointer":"/query"`) {
		t.Errorf("query rejected by Shodan: %d %v", res.StatusCode, body)
	}
	if res, _ = testSearch(viewer, "shodan", "port:22", "ts-3"); res.StatusCode != http.StatusForbidden {
		t.Errorf("Viewer Test search: %d", res.StatusCode)
	}
	if res, _ = testSearch(analyst, "virustotal", "port:22", "ts-4"); res.StatusCode != http.StatusConflict {
		t.Errorf("VirusTotal Test search: %d, want 409 (not supported yet)", res.StatusCode)
	}

	// The Connectors page: a Test search marks Shodan as used; Query counts leave deleted Queries out.
	if all := byID(viewer); all["shodan"]["lastUsedAt"] == nil || all["censys"]["lastUsedAt"] != nil ||
		toJSON(all["shodan"]["queries"]) != `{"active":0,"total":0}` {
		t.Errorf("after a Test search: shodan %v, censys last used %v", all["shodan"], all["censys"]["lastUsedAt"])
	}
	_, err = pool.Exec(
		ctx,
		`INSERT INTO queries (org_id, author_id, name, connector, query_string, schedule_kind, schedule,
			tracked_types, status, max_results, is_deleted, deleted_at)
		SELECT org_id, id, q.name, 'shodan', 'port:102', 'preset', 'daily', ARRAY['ip'], q.status, 100, q.deleted,
			CASE WHEN q.deleted THEN now() END
		FROM users, (VALUES ('S7', 'active', false), ('Modbus', 'paused', false), ('Gone', 'paused', true))
			AS q (name, status, deleted)
		WHERE users.id = $1`,
		analystID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := toJSON(byID(viewer)["shodan"]["queries"]); got != `{"active":1,"total":2}` {
		t.Errorf("Shodan's Queries: %s, want 2 (1 active; the deleted one left out)", got)
	}

	// The shared rate limit on real PostgreSQL: concurrent callers get distinct slots; a far slot or a pause
	// after a 429 answers "busy" at once.
	limiter := collectionpg.NewLimiter(pool)
	_, err = pool.Exec(ctx, `UPDATE connector_limits SET interval_ms = 200 WHERE connector = 'urlscan'`)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := limiter.Wait(ctx, collectiondomain.URLScan, 5*time.Second); err != nil {
				t.Errorf("wait: %v", err)
			}
		})
	}
	wg.Wait()
	if elapsed := time.Since(start); elapsed < 550*time.Millisecond {
		t.Errorf("4 calls at 200 ms intervals took %v; slots must not be shared", elapsed)
	}
	if err := limiter.Throttled(ctx, collectiondomain.URLScan, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	var busy collectiondomain.RateLimitBusyError
	err = limiter.Wait(ctx, collectiondomain.URLScan, time.Second)
	if !errors.As(err, &busy) || busy.RetryAfter < 2*time.Second {
		t.Errorf("after a 429: %v, want busy for about 3 s", err)
	}

	// Disabling: Admins only; everyone sees it; the resolver refuses.
	resp, _ = analyst.do(
		http.MethodPatch,
		"/connectors/censys",
		map[string]bool{"enabled": false},
	)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Analyst disables a Connector: %d", resp.StatusCode)
	}
	resp, body = admin.do(
		http.MethodPatch,
		"/connectors/censys",
		map[string]bool{"enabled": false},
	)
	if resp.StatusCode != http.StatusOK ||
		body["enabled"] != false {
		t.Errorf("disable: %d %v", resp.StatusCode, body)
	}
	if byID(analyst)["censys"]["enabled"] != false {
		t.Error("Analyst must see Censys disabled")
	}
	if _, err := resolver.Handle(ctx, orgID, analystID, collectiondomain.Censys); err == nil {
		t.Error("disabled Connector: want an error")
	}

	// Removing keys; unknown Connectors are 404.
	resp, body = analyst.do(
		http.MethodDelete,
		"/connectors/censys/my-api-key",
		nil,
	)
	if resp.StatusCode != http.StatusOK ||
		body["personalKey"].(map[string]any)["set"] != false {
		t.Errorf("remove personal key: %d %v", resp.StatusCode, body)
	}
	resp, body = admin.do(
		http.MethodDelete,
		"/connectors/censys/api-key",
		nil,
	)
	if resp.StatusCode != http.StatusOK ||
		orgKey(body) != "none:" {
		t.Errorf("remove Organization key: %d %v", resp.StatusCode, body)
	}
	resp, _ = admin.do(
		http.MethodPatch,
		"/connectors/nope",
		map[string]bool{"enabled": true},
	)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown Connector: %d, want 404", resp.StatusCode)
	}
}
