package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	alertingpg "github.com/intelcron/intelcron/internal/alerting/adapters/postgres"
	alertingcmd "github.com/intelcron/intelcron/internal/alerting/app/command"
	alertingdomain "github.com/intelcron/intelcron/internal/alerting/domain"
	identitypg "github.com/intelcron/intelcron/internal/identity/adapters/postgres"
	identitycmd "github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// fakeSlackToken is what the Admin enters; the fake Slack server checks it arrives.
const fakeSlackToken = "xoxb-1-secret-token" //nolint:gosec // G101: a fake token for tests

// TestSendingSetup runs the S1 sending setup end to end (ADR-0014): Admins set the Organization's Slack token
// (stored encrypted, shown as its last 4), an environment variable wins, and a test message reaches a fake Slack
// with that token; Channels of kinds that are not set up say so (409), and a platform refusal comes back as 502.
func TestSendingSetup(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	var mu sync.Mutex
	var gotAuth, gotChannel string
	slackAnswer := `{"ok":true}`
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		gotAuth, gotChannel = r.Header.Get("Authorization"), body["channel"].(string)
		_, _ = w.Write([]byte(slackAnswer))
	}))
	defer slack.Close()

	const publicURL = "https://intelcron.example.org"
	pool, base := startAPI(ctx, t, config.Config{
		SecureCookies: true, PublicURL: publicURL, SlackBaseURL: slack.URL,
		SecretKey: []byte("0123456789abcdef0123456789abcdef"),
	})
	admin, analyst, _, viewer := signedInClients(ctx, t, base, publicURL, func() (string, error) {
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

	for name, c := range map[string]*client{"Analyst": analyst, "Viewer": viewer} {
		if resp, _ := c.do(http.MethodGet, "/channel-integrations", nil); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s reads integrations: %d, want 403", name, resp.StatusCode)
		}
	}
	resp, state := admin.do(http.MethodGet, "/channel-integrations", nil)
	if resp.StatusCode != http.StatusOK || toJSON(state["email"]) != `{"configured":false,"from":null}` ||
		state["slack"].(map[string]any)["source"] != "none" || state["tokenStorage"] != true {
		t.Fatalf("initial state: %d %v", resp.StatusCode, state)
	}

	_, slackCh := admin.do(
		http.MethodPost,
		"/channels",
		map[string]string{"name": "CTI alerts", "kind": "slack", "target": "#cti-alerts"},
	)
	_, mailCh := admin.do(
		http.MethodPost,
		"/channels",
		map[string]string{"name": "SOC", "kind": "email", "target": "soc@example.org"},
	)
	test := func(c *client, ch map[string]any) (int, map[string]any) {
		resp, body := c.do(http.MethodPost, "/channels/"+ch["id"].(string)+"/test", nil)
		return resp.StatusCode, body
	}
	status, body := test(admin, slackCh)
	if status != http.StatusConflict || !strings.Contains(toJSON(body), "Slack bot token") {
		t.Errorf("Slack not set up: %d %v", status, body)
	}
	status, body = test(admin, mailCh)
	if status != http.StatusConflict || !strings.Contains(toJSON(body), "INTELCRON_SMTP_HOST") {
		t.Errorf("no mail server: %d %v", status, body)
	}

	resp, body = admin.do(
		http.MethodPut,
		"/channel-integrations/slack",
		map[string]string{"token": "xoxp-user"},
	)
	if resp.StatusCode != http.StatusBadRequest ||
		!strings.Contains(toJSON(body), `"pointer":"/token"`) {
		t.Errorf("a user token: %d %v", resp.StatusCode, body)
	}
	resp, _ = analyst.do(http.MethodPut, "/channel-integrations/slack", map[string]string{"token": fakeSlackToken})
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Analyst sets a token: %d", resp.StatusCode)
	}
	resp, state = admin.do(http.MethodPut, "/channel-integrations/slack", map[string]string{"token": fakeSlackToken})
	if resp.StatusCode != http.StatusOK ||
		toJSON(state["slack"]) != `{"envVar":"SLACK_BOT_TOKEN","last4":"oken","serverUrl":null,"source":"stored"}` ||
		strings.Contains(toJSON(state), "secret") {
		t.Fatalf("stored token: %d %v", resp.StatusCode, state)
	}
	var stored []byte
	err := pool.QueryRow(ctx, `SELECT ciphertext FROM channel_integrations WHERE kind = 'slack'`).Scan(&stored)
	if err != nil || strings.Contains(string(stored), "secret") {
		t.Errorf("the token is stored encrypted: %v", err)
	}

	if status, body := test(admin, slackCh); status != http.StatusOK || body["sentAt"] == nil {
		t.Fatalf("test message: %d %v", status, body)
	}
	mu.Lock()
	if gotAuth != "Bearer "+fakeSlackToken || gotChannel != "#cti-alerts" {
		t.Errorf("Slack got %q %q", gotAuth, gotChannel)
	}
	slackAnswer = `{"ok":false,"error":"not_in_channel"}`
	mu.Unlock()
	status, body = test(admin, slackCh)
	if status != http.StatusBadGateway || !strings.Contains(toJSON(body), "invite it to the channel") {
		t.Errorf("not in the channel: %d %v", status, body)
	}
	if status, _ := test(analyst, slackCh); status != http.StatusForbidden {
		t.Errorf("Analyst tests a Channel: %d", status)
	}

	// An environment variable wins over the stored token and cannot be changed here.
	t.Setenv("SLACK_BOT_TOKEN", "xoxb-from-env-9999")
	_, state = admin.do(
		http.MethodGet,
		"/channel-integrations",
		nil,
	)
	if state["slack"].(map[string]any)["source"] != "env" ||
		state["slack"].(map[string]any)["last4"] != "9999" {
		t.Errorf("env token: %v", state["slack"])
	}
	resp, _ = admin.do(http.MethodPut, "/channel-integrations/slack", map[string]string{"token": fakeSlackToken + "-2"})
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("set while from env: %d, want 409", resp.StatusCode)
	}
	t.Setenv("SLACK_BOT_TOKEN", "")

	resp, body = admin.do(
		http.MethodPut,
		"/channel-integrations/mattermost",
		map[string]string{"token": "mm-token"},
	)
	if resp.StatusCode != http.StatusBadRequest ||
		!strings.Contains(toJSON(body), `"pointer":"/serverUrl"`) {
		t.Errorf("Mattermost without a server: %d %v", resp.StatusCode, body)
	}
	resp, state = admin.do(
		http.MethodPut,
		"/channel-integrations/mattermost",
		map[string]string{"token": "mm-token", "serverUrl": "https://chat.example.org/"},
	)
	if resp.StatusCode != http.StatusOK ||
		state["mattermost"].(map[string]any)["serverUrl"] != "https://chat.example.org" {
		t.Errorf("Mattermost: %d %v", resp.StatusCode, state)
	}
	resp, state = admin.do(http.MethodDelete, "/channel-integrations/slack", nil)
	if resp.StatusCode != http.StatusOK || state["slack"].(map[string]any)["source"] != "none" {
		t.Errorf("remove: %d %v", resp.StatusCode, state)
	}
	if status, _ := test(admin, slackCh); status != http.StatusConflict {
		t.Errorf("after removing the token: %d, want 409", status)
	}
}

// TestDeliveries runs S2 end to end (ADR-0014) on real PostgreSQL: a delivery is queued with its send_alert job in
// one transaction, once per rule and Run; sending it marks it sent; a temporary failure is retried and a refusal
// fails it with the reason; Settings → Channels shows each Channel's last delivery.
func TestDeliveries(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	var mu sync.Mutex
	var gotText string
	slackAnswer := `{"ok":true}`
	slack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		gotText, _ = body["text"].(string)
		_, _ = w.Write([]byte(slackAnswer))
	}))
	defer slack.Close()

	const publicURL = "https://intelcron.example.org"
	cfg := config.Config{SecureCookies: true, PublicURL: publicURL, SlackBaseURL: slack.URL}
	pool, base := startAPI(ctx, t, cfg)
	admin, analyst, _, _ := signedInClients(ctx, t, base, publicURL, func() (string, error) {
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
	_, ch := admin.do(
		http.MethodPost,
		"/channels",
		map[string]string{"name": "CTI alerts", "kind": "slack", "target": "#cti-alerts"},
	)
	_, query := analyst.do(http.MethodPost, "/queries", map[string]any{
		"name":      "S7 (NL)",
		"connector": "shodan",
		"query":     "port:102",
		"schedule":  map[string]string{"kind": "preset", "value": "daily"},
	})
	resp, rule := analyst.do(
		http.MethodPost,
		"/queries/"+query["id"].(string)+"/alert-rules",
		map[string]any{"type": "new-hit", "channelId": ch["id"]},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("rule: %d %v", resp.StatusCode, rule)
	}
	var orgID string
	newRun := func(at time.Time) string {
		t.Helper()
		var id string
		const insertRun = `INSERT INTO runs (org_id, query_id, scheduled_for, status, finished_at)
			SELECT org_id, id, $2, 'skipped', now() FROM queries WHERE id = $1
			RETURNING id::text, org_id::text`
		if err := pool.QueryRow(ctx, insertRun, query["id"], at).Scan(&id, &orgID); err != nil {
			t.Fatal(err)
		}
		return id
	}
	inserter, err := jobs.NewInserter(pool)
	if err != nil {
		t.Fatal(err)
	}
	deliveries := alertingpg.NewDeliveries(pool, inserter)
	queue := func(runID string) (string, bool) {
		t.Helper()
		ok, err := deliveries.QueueDelivery(ctx, alertingdomain.Delivery{
			OrgID: orgID, RuleID: rule["id"].(string), RunID: runID, ChannelID: ch["id"].(string), Alerts: 3,
			Notification: alertingdomain.Notification{
				Title:   "New hit on S7 (NL)",
				Heading: "S7 (NL)",
				Meta:    "tlp:amber, confidence:medium, shodan",
				TLP:     "TLP:AMBER",
				Text:    "🎯 New hit: **3** observable(s) seen for the first time.",
				Table: &alertingdomain.Table{Columns: []string{"Type", "Value"}, Rows: [][]alertingdomain.Cell{
					{{Text: "IP"}, {Text: "192.0.2.1", Code: true}},
					{{Text: "IP"}, {Text: "192.0.2.2", Code: true}},
				}},
				More:     1,
				Link:     publicURL + "/queries/" + query["id"].(string),
				LinkText: "Open the Query",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		var id string
		_ = pool.QueryRow(ctx, `SELECT id::text FROM alert_deliveries WHERE run_id = $1`, runID).Scan(&id)
		return id, ok
	}
	run1 := newRun(time.Now().Add(-time.Hour))
	first, ok := queue(run1)
	if _, again := queue(run1); !ok || again {
		t.Errorf("queued once per rule and Run: %v %v", ok, again)
	}
	var jobsQueued int
	err = pool.QueryRow(
		ctx,
		`SELECT count(*) FROM river_job WHERE kind = 'send_alert' AND args->>'delivery_id' = $1`,
		first,
	).Scan(
		&jobsQueued,
	)
	if err != nil || jobsQueued != 1 {
		t.Errorf("send_alert jobs: %d %v", jobsQueued, err)
	}

	store := alertingpg.New(pool)
	send := alertingcmd.SendDelivery{
		Deliveries: deliveries, Channels: store, Senders: newSenders(cfg),
		Integrations: alertingcmd.IntegrationResolver{Store: store, Env: func(k string) string {
			return map[string]string{"SLACK_BOT_TOKEN": fakeSlackToken}[k]
		}},
	}
	if _, err := send.Handle(ctx, first, false); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if !strings.Contains(gotText, "tlp:amber") || !strings.Contains(gotText, "2. IP · 192.0.2.2") ||
		!strings.Contains(gotText, "And 1 more…") {
		t.Errorf("message: %q", gotText)
	}
	mu.Unlock()
	lastOf := func() map[string]any {
		t.Helper()
		_, list := admin.do(http.MethodGet, "/channels", nil)
		last, _ := list["items"].([]any)[0].(map[string]any)["lastDelivery"].(map[string]any)
		return last
	}
	if last := lastOf(); last["status"] != "sent" {
		t.Errorf("last delivery: %v", last)
	}
	if _, err := send.Handle(ctx, first, false); err != nil {
		t.Errorf("sending a sent delivery again: %v", err)
	}

	// Slack rate limits, then refuses: retried once, then failed with the reason.
	second, _ := queue(newRun(time.Now()))
	mu.Lock()
	slackAnswer = `{"ok":false,"error":"ratelimited"}`
	mu.Unlock()
	var retry alertingcmd.RetryError
	if _, err := send.Handle(ctx, second, false); !errors.As(err, &retry) {
		t.Errorf("rate limited: %v, want a retry", err)
	}
	if last := lastOf(); last["status"] != "queued" || !strings.Contains(toJSON(last), "rate limiting") {
		t.Errorf("retrying: %v", last)
	}
	mu.Lock()
	slackAnswer = `{"ok":false,"error":"not_in_channel"}`
	mu.Unlock()
	if _, err := send.Handle(ctx, second, false); err != nil {
		t.Fatal(err)
	}
	var status string
	var attempts int
	const deliveryState = `SELECT status, attempts FROM alert_deliveries WHERE id = $1`
	err = pool.QueryRow(ctx, deliveryState, second).Scan(&status, &attempts)
	if err != nil || status != "failed" || attempts != 2 {
		t.Errorf("failed after 2 attempts: %s %d %v", status, attempts, err)
	}
	if last := lastOf(); last["status"] != "failed" || !strings.Contains(toJSON(last), "invite it to the channel") {
		t.Errorf("last delivery failed: %v", last)
	}

	// Deleting the rule removes its deliveries; a queued job then finds nothing to send.
	resp, _ = analyst.do(http.MethodDelete, "/queries/"+query["id"].(string)+"/alert-rules/"+rule["id"].(string), nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete rule: %d", resp.StatusCode)
	}
	if _, err := send.Handle(ctx, first, false); err != nil {
		t.Errorf("a gone delivery: %v", err)
	}
}
