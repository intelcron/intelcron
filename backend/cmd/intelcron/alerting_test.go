package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	identitypg "github.com/intelcron/intelcron/internal/identity/adapters/postgres"
	identitycmd "github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/platform/config"
)

// signedInClients creates an Admin (ada), an Analyst (ana), a second Analyst (bob) and a Viewer (vic), signed in.
func signedInClients(
	_ context.Context,
	t *testing.T,
	base, publicURL string,
	create func() (string, error),
) (admin, analyst, other, viewer *client) {
	t.Helper()
	anon := &client{t: t, base: base}
	const pw = "correct horse battery staple"
	signIn := func(email, setupToken string) *client {
		t.Helper()
		resp, _ := anon.do(http.MethodPost, "/password-setup", map[string]string{"token": setupToken, "password": pw})
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("password for %s: %d", email, resp.StatusCode)
		}
		resp, _ = anon.do(http.MethodPost, "/sessions", map[string]string{"email": email, "password": pw})
		return &client{t: t, base: base, cookie: strings.SplitN(resp.Header.Get("Set-Cookie"), ";", 2)[0]}
	}
	token, err := create()
	if err != nil {
		t.Fatal(err)
	}
	admin = signIn("ada@example.org", token)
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
	return admin, invite(
			"ana@example.org",
			"analyst",
		), invite(
			"bob@example.org",
			"analyst",
		), invite(
			"vic@example.org",
			"viewer",
		)
}

// TestAlerting runs Channels and Alert rules end to end on real PostgreSQL: Admins manage Channels, everyone
// reads them; names are unique per Organization; targets are checked per kind. Alert rules on a Query: its
// author and Admins change them (with If-Match), everyone reads them; a Channel in use cannot be deleted.
func TestAlerting(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	const publicURL = "https://intelcron.example.org"
	pool, base := startAPI(ctx, t, config.Config{SecureCookies: true, PublicURL: publicURL})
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

	// Channels: Admins only write; targets are normalized and checked.
	resp, slack := admin.do(
		http.MethodPost,
		"/channels",
		map[string]string{"name": " CTI alerts ", "kind": "slack", "target": "cti-alerts"},
	)
	if resp.StatusCode != http.StatusCreated || slack["name"] != "CTI alerts" || slack["target"] != "#cti-alerts" {
		t.Fatalf("create Slack Channel: %d %v", resp.StatusCode, slack)
	}
	resp, mail := admin.do(
		http.MethodPost,
		"/channels",
		map[string]string{"name": "SOC mailbox", "kind": "email", "target": "soc@example.org"},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create email Channel: %d %v", resp.StatusCode, mail)
	}
	resp, body := admin.do(
		http.MethodPost,
		"/channels",
		map[string]string{"name": "cti ALERTS", "kind": "email", "target": "x@example.org"},
	)
	if resp.StatusCode != http.StatusConflict ||
		!strings.Contains(toJSON(body), `"pointer":"/name"`) {
		t.Errorf("same name: %d %v, want 409", resp.StatusCode, body)
	}
	resp, body = admin.do(
		http.MethodPost,
		"/channels",
		map[string]string{"name": "MM", "kind": "mattermost", "target": "abc"},
	)
	if resp.StatusCode != http.StatusBadRequest ||
		!strings.Contains(toJSON(body), `"pointer":"/target"`) {
		t.Errorf("bad Mattermost id: %d %v", resp.StatusCode, body)
	}
	for name, c := range map[string]*client{"Analyst": analyst, "Viewer": viewer} {
		resp, _ := c.do(
			http.MethodPost,
			"/channels",
			map[string]string{"name": "x", "kind": "email", "target": "x@example.org"},
		)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s creates a Channel: %d, want 403", name, resp.StatusCode)
		}
		resp, _ = c.do(http.MethodDelete, "/channels/"+mail["id"].(string), nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s deletes a Channel: %d, want 403", name, resp.StatusCode)
		}
	}
	resp, list := viewer.do(http.MethodGet, "/channels", nil)
	if resp.StatusCode != http.StatusOK || len(list["items"].([]any)) != 2 ||
		list["items"].([]any)[0].(map[string]any)["name"] != "CTI alerts" {
		t.Errorf("list Channels (by name): %d %v", resp.StatusCode, list)
	}
	resp, changed := admin.do(
		http.MethodPatch,
		"/channels/"+slack["id"].(string),
		map[string]string{"target": "#threat-intel"},
	)
	if resp.StatusCode != http.StatusOK || changed["target"] != "#threat-intel" || changed["name"] != "CTI alerts" {
		t.Errorf("change Channel: %d %v", resp.StatusCode, changed)
	}
	resp, _ = admin.do(http.MethodDelete, "/channels/"+mail["id"].(string), nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete Channel: %d", resp.StatusCode)
	}
	resp, _ = admin.do(http.MethodDelete, "/channels/"+mail["id"].(string), nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("delete again: %d, want 404", resp.StatusCode)
	}

	// Alert rules on Ana's Query (Tracked Observable types: IP, Port/service).
	resp, query := analyst.do(http.MethodPost, "/queries", map[string]any{
		"name":      "S7 (NL)",
		"connector": "shodan",
		"query":     "port:102 country:NL",
		"schedule":  map[string]string{"kind": "preset", "value": "daily"},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create Query: %d %v", resp.StatusCode, query)
	}
	rules := "/queries/" + query["id"].(string) + "/alert-rules"
	channelID := slack["id"].(string)
	resp, newHit := analyst.do(
		http.MethodPost,
		rules,
		map[string]any{"type": "new-hit", "channelId": channelID, "newHitTypes": []string{"ip"}},
	)
	if resp.StatusCode != http.StatusCreated || newHit["enabled"] != true ||
		toJSON(newHit["newHitTypes"]) != `["ip"]` ||
		newHit["channel"].(map[string]any)["target"] != "#threat-intel" ||
		newHit["version"] == "" {
		t.Fatalf("create New hit rule: %d %v", resp.StatusCode, newHit)
	}
	resp, volume := admin.do(
		http.MethodPost,
		rules,
		map[string]any{
			"type":      "volume-change",
			"channelId": channelID,
			"volume":    map[string]any{"direction": "decrease", "unit": "pct", "threshold": 50},
		},
	)
	if resp.StatusCode != http.StatusCreated || volume["volume"].(map[string]any)["threshold"] != 50.0 {
		t.Fatalf("Admin adds a Volume change rule: %d %v", resp.StatusCode, volume)
	}
	for name, c := range map[string]*client{"another Analyst": other, "Viewer": viewer} {
		resp, _ := c.do(http.MethodPost, rules, map[string]any{"type": "asset-hit", "channelId": channelID})
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s adds a rule: %d, want 403", name, resp.StatusCode)
		}
		resp, _ = c.do(http.MethodDelete, rules+"/"+newHit["id"].(string), nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s removes a rule: %d, want 403", name, resp.StatusCode)
		}
	}
	for _, c := range []struct{ body, pointer string }{
		{
			body:    `{"type":"new-hit","channelId":"` + channelID + `","newHitTypes":["hash"]}`,
			pointer: "/newHitTypes",
		},
		{
			body: `{"type":"volume-change","channelId":"` + channelID +
				`","volume":{"direction":"decrease","unit":"pct","threshold":100}}`,
			pointer: "/volume/threshold",
		},
		{
			body:    `{"type":"asset-hit","channelId":"019c1d6e-0000-7000-8000-00000000dead"}`,
			pointer: "/channelId",
		},
	} {
		body, pointer := c.body, c.pointer
		var payload map[string]any
		_ = json.Unmarshal([]byte(body), &payload)
		resp, problem := analyst.do(http.MethodPost, rules, payload)
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(toJSON(problem), `"pointer":"`+pointer+`"`) {
			t.Errorf("bad rule %s: %d %v", body, resp.StatusCode, problem)
		}
	}
	resp, list = viewer.do(http.MethodGet, rules, nil)
	if resp.StatusCode != http.StatusOK || len(list["items"].([]any)) != 2 ||
		list["items"].([]any)[0].(map[string]any)["type"] != "new-hit" {
		t.Errorf("Viewer lists the rules: %d %v", resp.StatusCode, list)
	}

	// Off, with If-Match: 428 without, 412 when stale.
	ruleURL := rules + "/" + newHit["id"].(string)
	resp, _ = analyst.do(http.MethodPatch, ruleURL, map[string]any{"enabled": false})
	if resp.StatusCode != http.StatusPreconditionRequired {
		t.Errorf("PATCH without If-Match: %d, want 428", resp.StatusCode)
	}
	resp, off := analyst.doWith(
		http.MethodPatch,
		ruleURL,
		map[string]any{"enabled": false},
		map[string]string{"If-Match": `"` + newHit["version"].(string) + `"`},
	)
	if resp.StatusCode != http.StatusOK || off["enabled"] != false || off["version"] == newHit["version"] {
		t.Errorf("turn off: %d %v", resp.StatusCode, off)
	}
	resp, _ = analyst.doWith(
		http.MethodPatch,
		ruleURL,
		map[string]any{"enabled": true},
		map[string]string{"If-Match": newHit["version"].(string)},
	)
	if resp.StatusCode != http.StatusPreconditionFailed {
		t.Errorf("stale If-Match: %d, want 412", resp.StatusCode)
	}

	// The Channel is in use: it shows the count and cannot be deleted until its rules are gone.
	_, list = admin.do(http.MethodGet, "/channels", nil)
	if list["items"].([]any)[0].(map[string]any)["rules"] != 2.0 {
		t.Errorf("rules per Channel: %v", list["items"])
	}
	resp, body = admin.do(http.MethodDelete, "/channels/"+channelID, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(toJSON(body), "2 Alert rules use this Channel") {
		t.Errorf("delete a Channel in use: %d %v", resp.StatusCode, body)
	}
	for _, id := range []string{newHit["id"].(string), volume["id"].(string)} {
		if resp, _ := analyst.do(http.MethodDelete, rules+"/"+id, nil); resp.StatusCode != http.StatusNoContent {
			t.Errorf("remove rule: %d", resp.StatusCode)
		}
	}
	if resp, _ := admin.do(http.MethodDelete, "/channels/"+channelID, nil); resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete the Channel once unused: %d", resp.StatusCode)
	}
	resp, _ = viewer.do(http.MethodGet, "/queries/0190a000-0000-7000-8000-000000000000/alert-rules", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("rules of an unknown Query: %d", resp.StatusCode)
	}
}
