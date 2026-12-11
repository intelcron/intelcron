package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/alerting/domain"
)

const token = "xoxb-test-token-0001" //nolint:gosec // G101: a fake token for tests

func alert() domain.Notification {
	n := domain.Notification{
		Title: "New hit on S7 (NL)", Heading: "S7 (NL)", Meta: "tlp:amber, confidence:low, urlscan", TLP: "TLP:AMBER",
		Text: "🎯 New hit: **25** observable(s) <b>&</b> more",
		Link: "https://intelcron.example.org/queries/q1/overview", LinkText: "View query",
		Table: &domain.Table{Columns: []string{"Type", "Value", "First seen (UTC)", "Open in platform"}},
	}
	for i := range 25 {
		n.Table.Rows = append(n.Table.Rows, []domain.Cell{
			{Text: "URL"},
			{Text: fmt.Sprintf("https://evil%d.example.org/`login`|x", i), Code: true},
			{Text: "4 Dec 2026 10:42"},
			{Text: "View", Link: fmt.Sprintf("https://urlscan.io/search/#%d", i)},
		})
	}
	n.Table.Rows[0][1].Text = strings.Repeat("a", 300)
	return n
}

func TestRender(t *testing.T) {
	text := plain(alert())
	headingFirst := strings.HasPrefix(text, "S7 (NL)\ntlp:amber, confidence:low, urlscan\n")
	twentyRows := strings.Contains(text, "\n20. URL · ") && !strings.Contains(text, "\n21. ") &&
		strings.Contains(text, "And 5 more…")
	noMarks := strings.Contains(text, "New hit: 25 observable(s)")
	hasLink := strings.Contains(text, "View query: https://intelcron.example.org/")
	shortened := strings.Contains(text, strings.Repeat("a", 199)+"…")
	if !headingFirst || !twentyRows || !noMarks || !hasLink || !shortened {
		t.Errorf("plain text:\n%s", text)
	}
	md := markdown(alert())
	for _, want := range []string{
		"#### S7 (NL)\n*tlp:amber, confidence:low, urlscan*\n",
		"**25**",
		"| Nr. | Type | Value | First seen (UTC) | Open in platform |\n| --- | --- | --- | --- | --- |\n",
		"| 2. | URL | `https://evil1.example.org/'login'\\|x` | 4 Dec 2026 10:42 | " +
			"[View](https://urlscan.io/search/#1) |",
		"And 5 more…",
		"[View query](https://intelcron.example.org/queries/q1/overview)",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
	blocks := slackBlocks(alert())
	if header := blocks[0]["text"].(map[string]any)["text"]; header != "S7 (NL)" {
		t.Errorf("Slack header: %v", header)
	}
	const slackText = "🎯 New hit: *25* observable(s) &lt;b&gt;&amp;&lt;/b&gt; more"
	if text := blocks[2]["text"].(map[string]any)["text"]; text != slackText {
		t.Errorf("Slack text: bold as *, <, > and & escaped: %v", text)
	}
	if rows := blocks[3]["text"].(map[string]any)["text"].(string); !strings.Contains(
		rows,
		"2. URL · `https://evil1.example.org/'login'|x` · 4 Dec 2026 10:42 · <https://urlscan.io/search/#1|View>",
	) {
		t.Errorf("Slack rows: %s", rows)
	}
	test := plain(domain.TestNotification("CTI alerts", "https://intelcron.example.org", ""))
	if strings.Contains(test, "tlp") || !strings.Contains(test, "“CTI alerts” works") {
		t.Errorf("test message: %s", test)
	}
}

func TestSlack(t *testing.T) {
	var got map[string]any
	answer, status, header := `{"ok":true}`, http.StatusOK, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat.postMessage" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("request %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		if header != "" {
			w.Header().Set("Retry-After", header)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	s := NewSlack(srv.URL)
	send := func() error {
		err := s.Send(t.Context(), "#cti-alerts", domain.Credentials{Token: token}, alert())
		if err != nil && strings.Contains(err.Error(), token) {
			t.Errorf("an error holds the token: %v", err)
		}
		return err
	}
	if err := send(); err != nil {
		t.Fatal(err)
	}
	if got["channel"] != "#cti-alerts" || got["unfurl_links"] != false || got["unfurl_media"] != false ||
		got["blocks"] == nil {
		t.Errorf("body: %v", got)
	}
	for code, want := range map[string]string{
		"not_in_channel":    "not in #cti-alerts: invite it",
		"channel_not_found": "no channel #cti-alerts",
		"invalid_auth":      "rejected the bot token",
		"missing_scope":     "chat:write",
		"something_new":     "(something_new)",
	} {
		answer = `{"ok":false,"error":"` + code + `"}`
		var d domain.DeliveryError
		if err := send(); !errors.As(err, &d) || !strings.Contains(d.Reason, want) || d.Temporary {
			t.Errorf("%s: %v", code, err)
		}
	}
	status, header, answer = http.StatusTooManyRequests, "30", ""
	var d domain.DeliveryError
	if err := send(); !errors.As(err, &d) || !d.Temporary || d.RetryAfter != 30*time.Second {
		t.Errorf("rate limited: %+v", err)
	}
	status = http.StatusBadGateway
	if err := send(); !errors.As(err, &d) || !d.Temporary {
		t.Errorf("Slack down: %v", err)
	}
	err := NewSlack("http://127.0.0.1:1").Send(t.Context(), "#x", domain.Credentials{Token: token}, alert())
	if !errors.As(err, &d) || !d.Temporary {
		t.Errorf("unreachable: %v", err)
	}
}

func TestMattermost(t *testing.T) {
	var got map[string]any
	status, body := http.StatusCreated, `{"id":"p1"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mm/api/v4/posts" || r.Header.Get("Authorization") != "Bearer mm-token" {
			t.Errorf("request %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	creds := domain.Credentials{Token: "mm-token", ServerURL: srv.URL + "/mm/"}
	m := NewMattermost()
	if err := m.Send(t.Context(), "abcdefghijklmnopqrstuvwxyz", creds, alert()); err != nil {
		t.Fatal(err)
	}
	if got["channel_id"] != "abcdefghijklmnopqrstuvwxyz" ||
		!strings.Contains(got["message"].(string), "#### S7 (NL)") {
		t.Errorf("body: %v", got)
	}
	for code, want := range map[int]string{
		http.StatusUnauthorized: "rejected the bot token",
		http.StatusForbidden:    "add it to the channel",
		http.StatusNotFound:     "no channel with this id",
		http.StatusBadRequest:   "Invalid channel_id",
	} {
		status, body = code, `{"message":"Invalid channel_id","status_code":400}`
		var d domain.DeliveryError
		err := m.Send(t.Context(), "x", creds, alert())
		if !errors.As(err, &d) || !strings.Contains(d.Reason, want) || d.Temporary {
			t.Errorf("HTTP %d: %v", code, err)
		}
	}
	status = http.StatusServiceUnavailable
	var d domain.DeliveryError
	if err := m.Send(t.Context(), "x", creds, alert()); !errors.As(err, &d) || !d.Temporary {
		t.Errorf("Mattermost down: %v", err)
	}
}
