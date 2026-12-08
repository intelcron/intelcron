package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func noEnv(string) string { return "" }

func TestVersionAndUsage(t *testing.T) {
	var out bytes.Buffer
	err := run(t.Context(), []string{"version"}, process{getenv: noEnv, stdout: &out})
	if err != nil || !strings.HasPrefix(out.String(), "intelcron ") {
		t.Errorf("version: err=%v out=%q", err, out.String())
	}

	out.Reset()
	err = run(t.Context(), nil, process{getenv: noEnv, stdout: &out})
	if err == nil || !strings.Contains(out.String(), "Usage:") {
		t.Errorf("no args: err=%v out=%q", err, out.String())
	}

	out.Reset()
	err = run(t.Context(), []string{"frobnicate"}, process{getenv: noEnv, stdout: &out})
	if err == nil || !strings.Contains(err.Error(), "frobnicate") {
		t.Errorf("unknown command: err=%v", err)
	}
}

func TestServeAndMigrateRejectBadConfig(t *testing.T) {
	env := func(k string) string {
		if k == "INTELCRON_ROLES" {
			return "web"
		}
		return ""
	}
	for _, cmd := range []string{"serve", "migrate"} {
		err := run(t.Context(), []string{cmd}, process{getenv: env, stdout: &bytes.Buffer{}})
		if err == nil || !strings.Contains(err.Error(), "INTELCRON_ROLES") ||
			!strings.Contains(err.Error(), "INTELCRON_POSTGRES_HOST") {
			t.Errorf("%s with bad config: err=%v", cmd, err)
		}
	}
}

func TestServeAnswersHealthzAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	// Role api (no migrations on start-up) and unreachable databases: serve still starts (connections
	// are lazy) and /readyz reports 503.
	env := func(k string) string {
		return map[string]string{
			"INTELCRON_ROLES":               "api",
			"INTELCRON_HTTP_ADDR":           "127.0.0.1:0",
			"INTELCRON_POSTGRES_HOST":       "127.0.0.1",
			"INTELCRON_POSTGRES_PORT":       "1",
			"INTELCRON_POSTGRES_USER":       "u",
			"INTELCRON_POSTGRES_PASSWORD":   "p",
			"INTELCRON_POSTGRES_DATABASE":   "db",
			"INTELCRON_POSTGRES_SSLMODE":    "disable",
			"INTELCRON_CLICKHOUSE_HOST":     "127.0.0.1",
			"INTELCRON_CLICKHOUSE_PORT":     "1",
			"INTELCRON_CLICKHOUSE_DATABASE": "db",
		}[k]
	}
	var logs bytes.Buffer
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- run(ctx, []string{"serve"}, process{getenv: env, stdout: &logs, ready: ready}) }()

	addr := <-ready
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/healthz", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /healthz = %d", resp.StatusCode)
	}
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/readyz", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("GET /readyz without databases = %d, want 503", resp.StatusCode)
	}

	get := func(path string) (int, string, string) {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Get("Content-Type"), string(body)
	}
	// The catalog needs a session (signing in is covered by TestSignInFlow with a real database).
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/api/v1/connectors?q=x", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	requestID := resp.Header.Get("X-Request-Id")
	code, ct, body := get("/api/v1/connectors")
	if requestID == "" || code != http.StatusUnauthorized ||
		ct != "application/problem+json" ||
		!strings.Contains(body, `"title":"Unauthorized"`) {
		t.Errorf("GET /api/v1/connectors without a session = %d %s %s", code, ct, body)
	}
	if err := run(t.Context(), []string{"health"}, process{getenv: func(k string) string {
		if k == "INTELCRON_HTTP_ADDR" {
			return addr
		}
		return ""
	}, stdout: io.Discard}); err != nil {
		t.Errorf("health against a running server: %v", err)
	}
	if code, _, body := get("/queries/q-1"); code != http.StatusNotFound || !strings.Contains(body, "task dev") {
		t.Errorf("GET /queries/q-1 without a UI build = %d %s", code, body)
	}
	if code, ct, body := get("/api/v1/nope"); code != http.StatusNotFound || ct != "application/problem+json" ||
		!strings.Contains(body, `"title":"Not Found"`) {
		t.Errorf("GET /api/v1/nope = %d %s %s", code, ct, body)
	}

	// An unused spare client connection would count as active for 5 s during Shutdown; close it first.
	http.DefaultClient.CloseIdleConnections()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not stop")
	}
	if !strings.Contains(logs.String(), `"roles":["api"]`) {
		t.Errorf("start log missing roles: %s", logs.String())
	}
	// One access line per API request, with the request id the client got and the operation; never the query
	// string. Health probes log at debug, so not at the default level.
	var access map[string]any
	for line := range strings.Lines(logs.String()) {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not JSON: %v: %s", err, line)
		}
		if entry["msg"] == "http request" && entry["request_id"] == requestID {
			access = entry
		}
		if entry["msg"] == "http request" && entry["path"] == "/healthz" {
			t.Errorf("a probe logged at info: %v", entry)
		}
	}
	if access == nil || access["status"] != float64(http.StatusUnauthorized) ||
		access["operation"] != "ListConnectors" ||
		access["route"] != "GET /api/v1/connectors" ||
		strings.Contains(logs.String(), "q=x") {
		t.Errorf("access line for request %s: %v", requestID, access)
	}
}

func TestServeAllRolesFailsWhenMigrationsCannotRun(t *testing.T) {
	env := func(k string) string {
		return map[string]string{
			"INTELCRON_HTTP_ADDR":           "127.0.0.1:0",
			"INTELCRON_POSTGRES_HOST":       "127.0.0.1",
			"INTELCRON_POSTGRES_PORT":       "1",
			"INTELCRON_POSTGRES_USER":       "u",
			"INTELCRON_POSTGRES_PASSWORD":   "p",
			"INTELCRON_POSTGRES_DATABASE":   "db",
			"INTELCRON_POSTGRES_SSLMODE":    "disable",
			"INTELCRON_CLICKHOUSE_HOST":     "127.0.0.1",
			"INTELCRON_CLICKHOUSE_PORT":     "1",
			"INTELCRON_CLICKHOUSE_DATABASE": "db",
		}[k]
	}
	var logs bytes.Buffer
	err := run(t.Context(), []string{"serve"}, process{getenv: env, stdout: &logs})
	if err == nil || !strings.Contains(err.Error(), "migrations on start-up") {
		t.Errorf("serve (role all) without databases: err=%v", err)
	}
	// Logged once as JSON on stdout, and marked so main does not print it again.
	if !errors.As(err, new(loggedError)) ||
		strings.Count(logs.String(), `"msg":"intelcron stopped with an error"`) != 1 ||
		!strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("fatal error log: %v %s", err, logs.String())
	}
}

func TestHealthFailsWithoutServer(t *testing.T) {
	env := func(k string) string {
		if k == "INTELCRON_HTTP_ADDR" {
			return "127.0.0.1:1"
		}
		return ""
	}
	if err := run(t.Context(), []string{"health"}, process{getenv: env, stdout: io.Discard}); err == nil {
		t.Error("health without a server: want error")
	}
}
