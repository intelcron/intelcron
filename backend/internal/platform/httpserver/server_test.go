package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/platform/logging"
)

func TestHealthz(t *testing.T) {
	h := NewHandler(http.NewServeMux(), nil, slog.New(slog.DiscardHandler))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Errorf("GET /healthz = %d %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestReadyzReportsFailingChecks(t *testing.T) {
	h := NewHandler(http.NewServeMux(), map[string]Check{
		"postgres":   func(context.Context) error { return nil },
		"clickhouse": func(context.Context) error { return errors.New("connection refused") },
	}, slog.New(slog.DiscardHandler))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz = %d, want 503", rec.Code)
	}
	var body struct {
		Status string            `json:"status"`
		Checks map[string]string `json:"checks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "unavailable" || body.Checks["postgres"] != "ok" || body.Checks["clickhouse"] != "unavailable" {
		t.Errorf("unexpected body: %+v", body)
	}
	if strings.Contains(rec.Body.String(), "connection refused") {
		t.Error("readyz must not expose error details")
	}
}

func TestReadyzLogsWhyAndRunsChecksTogether(t *testing.T) {
	var buf bytes.Buffer
	slow := func(ctx context.Context) error {
		<-ctx.Done() // hangs until the probe's time is up
		return ctx.Err()
	}
	h := NewHandler(http.NewServeMux(), map[string]Check{
		"postgres":   slow,
		"clickhouse": func(context.Context) error { return errors.New("connection refused") },
		"other":      func(context.Context) error { return nil },
	}, logging.New(&buf, slog.LevelDebug, "json"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil))
	if !strings.Contains(rec.Body.String(), `"other":"ok"`) {
		t.Errorf("a hanging check must not fail the others: %s", rec.Body)
	}
	var reasons []string
	for _, line := range logLines(t, &buf) {
		if line["msg"] == "readiness check failed" {
			reasons = append(reasons, fmt.Sprint(line["check"], ": ", line[logging.KeyError]))
		}
	}
	slices.Sort(reasons)
	want := []string{"clickhouse: connection refused", "postgres: context deadline exceeded"}
	if !slices.Equal(reasons, want) {
		t.Errorf("logged reasons %v, want %v", reasons, want)
	}
}

func TestCrossOriginUnsafeRequestIsRejected(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(
		"POST /api/v1/ping",
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
	)
	h := NewHandler(mux, nil, slog.New(slog.DiscardHandler))

	cross := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/ping", nil)
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, cross)
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site POST = %d, want 403", rec.Code)
	}

	same := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/ping", nil)
	same.Header.Set("Sec-Fetch-Site", "same-origin")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, same)
	if rec.Code != http.StatusNoContent {
		t.Errorf("same-origin POST = %d, want 204", rec.Code)
	}
}

func TestRunServesAndShutsDown(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		discard := slog.New(slog.DiscardHandler)
		done <- Run(ctx, "127.0.0.1:0", NewHandler(http.NewServeMux(), nil, discard), time.Second, discard, ready)
	}()

	addr := <-ready
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/healthz", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "ok") {
		t.Errorf("GET /healthz = %d %s", resp.StatusCode, body)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}
