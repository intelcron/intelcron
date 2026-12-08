package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestRedactsSecretLookingKeys(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, slog.LevelInfo, "json")
	log.Info(
		"connector configured",
		"connector",
		"shodan",
		"SHODAN_API_KEY", //nolint:sloglint // secret-looking keys on purpose, to test redaction
		"abc123",
		"password",
		"hunter2",
		slog.Group(
			"request",
			"Authorization", //nolint:sloglint // secret-looking keys on purpose, to test redaction
			"Bearer xyz",
			"path",
			"/api/v1/queries",
		),
	)

	out := buf.String()
	for _, leaked := range []string{"abc123", "hunter2", "Bearer xyz"} {
		if strings.Contains(out, leaked) {
			t.Errorf("log output leaks %q: %s", leaked, out)
		}
	}
	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("output is not JSON: %v", err)
	}
	if entry["connector"] != "shodan" || entry["SHODAN_API_KEY"] != redacted {
		t.Errorf("unexpected entry: %v", entry)
	}
	if req, _ := entry["request"].(map[string]any); req["path"] != "/api/v1/queries" {
		t.Errorf("non-secret group attribute lost: %v", entry["request"])
	}
}

func TestLevelAndTextFormat(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, slog.LevelWarn, "text")
	log.Info("hidden")
	log.Warn("shown", "user", "jdoe")
	out := buf.String()
	if strings.Contains(out, "hidden") || !strings.Contains(out, "msg=shown") || !strings.Contains(out, "user=jdoe") {
		t.Errorf("unexpected text output: %q", out)
	}
}

func TestIsSecretKey(t *testing.T) {
	for key, want := range map[string]bool{
		"session_token": true, "INTELCRON_SECRET_KEY": true, "x-api-key": true, "Cookie": true,
		"query": false, "connector": false, "run_id": false,
	} {
		if got := isSecretKey(key); got != want {
			t.Errorf("isSecretKey(%q) = %v, want %v", key, got, want)
		}
	}
}
