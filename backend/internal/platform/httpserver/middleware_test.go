package httpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/intelcron/intelcron/internal/platform/logging"
)

// logLines decodes every JSON line in buf.
func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range bytes.Lines(buf.Bytes()) {
		var entry map[string]any
		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatalf("not JSON: %v: %s", err, line)
		}
		out = append(out, entry)
	}
	return out
}

// newLogged returns the root handler with routes that answer, log from deep inside a handler, panic and abort.
func newLogged(t *testing.T, level slog.Level) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	log := logging.New(&buf, level, "json")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/queries/{queryId}", func(w http.ResponseWriter, r *http.Request) {
		logging.Annotate(r.Context(), slog.String(logging.KeyUserID, "u-1"))
		log.WarnContext(r.Context(), "something worth a look")
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("short and stout"))
	})
	mux.HandleFunc("GET /api/v1/boom", func(http.ResponseWriter, *http.Request) { panic("nil map") })
	mux.HandleFunc("GET /api/v1/abort", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	mux.HandleFunc("GET /api/v1/half", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[`))
		panic("nil map")
	})
	return NewHandler(mux, nil, log), &buf
}

func TestAccessLogAndRequestID(t *testing.T) {
	h, buf := newLogged(t, slog.LevelInfo)
	rec := httptest.NewRecorder()
	h.ServeHTTP(
		rec,
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/queries/q-1?q=secret-search", nil),
	)

	id := rec.Header().Get(RequestIDHeader)
	if len(id) != 36 || rec.Code != http.StatusTeapot {
		t.Fatalf("response: %d, request id %q", rec.Code, id)
	}
	lines := logLines(t, buf)
	if len(lines) != 2 {
		t.Fatalf("want the handler's line and one access line: %v", lines)
	}
	if lines[0][logging.KeyRequestID] != id || lines[0][logging.KeyUserID] != "u-1" {
		t.Errorf("the handler's line carries the request id and user: %v", lines[0])
	}
	access := lines[1]
	for k, want := range map[string]any{
		"msg": "http request", "level": "INFO", logging.KeyRequestID: id, logging.KeyUserID: "u-1",
		logging.KeyMethod: "GET", logging.KeyRoute: "GET /api/v1/queries/{queryId}",
		logging.KeyPath: "/api/v1/queries/q-1", logging.KeyStatus: float64(http.StatusTeapot),
		logging.KeyBytes: float64(15),
	} {
		if access[k] != want {
			t.Errorf("access %s = %v, want %v", k, access[k], want)
		}
	}
	if _, ok := access[logging.KeyDurationMS]; !ok || strings.Contains(buf.String(), "secret-search") {
		t.Errorf("access line has a duration and never the query string: %v", access)
	}
}

func TestRequestIDFromProxy(t *testing.T) {
	h, _ := newLogged(t, slog.LevelInfo)
	for incoming, kept := range map[string]bool{
		"edge-7f3a.b_9":           true,
		"has space":               false,
		"<script>":                false,
		strings.Repeat("a", 65):   false,
		strings.Repeat("a", 64):   true,
		"":                        false,
		"ünïcode":                 false,
		"0190a000-0000-7000-8000": true,
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", nil)
		req.Header.Set(RequestIDHeader, incoming)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		got := rec.Header().Get(RequestIDHeader)
		if (got == incoming) != kept || got == "" {
			t.Errorf("incoming %q: answered %q, kept %v", incoming, got, kept)
		}
	}
}

func TestPanicBecomesA500WithStack(t *testing.T) {
	h, buf := newLogged(t, slog.LevelInfo)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/boom", nil))
	if rec.Code != http.StatusInternalServerError || rec.Header().Get("Content-Type") != "application/problem+json" ||
		!strings.Contains(rec.Body.String(), `"title":"Internal Server Error"`) {
		t.Fatalf("response: %d %s", rec.Code, rec.Body)
	}
	lines := logLines(t, buf)
	if len(lines) != 2 {
		t.Fatalf("want the panic line and the access line: %v", lines)
	}
	panicked, access := lines[0], lines[1]
	id := rec.Header().Get(RequestIDHeader)
	stack, _ := panicked[logging.KeyStack].(string)
	if panicked["level"] != "ERROR" || panicked[logging.KeyError] != "nil map" ||
		panicked[logging.KeyRequestID] != id || !strings.Contains(stack, "middleware_test.go") {
		t.Errorf("panic line: %v", panicked)
	}
	if access["level"] != "WARN" || access[logging.KeyStatus] != float64(http.StatusInternalServerError) {
		t.Errorf("access line of a panic: %v", access)
	}

	// http.ErrAbortHandler is net/http's own way to abort: passed through, not logged as a bug.
	defer func() {
		if err, _ := recover().(error); !errors.Is(err, http.ErrAbortHandler) {
			t.Errorf("ErrAbortHandler: recovered %v", err)
		}
	}()
	h.ServeHTTP(
		httptest.NewRecorder(),
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/abort", nil),
	)
}

func TestPanicAfterWritingAbortsTheResponse(t *testing.T) {
	h, buf := newLogged(t, slog.LevelInfo)
	defer func() {
		if err, _ := recover().(error); !errors.Is(err, http.ErrAbortHandler) {
			t.Fatalf("want http.ErrAbortHandler for net/http to drop the connection, recovered %v", err)
		}
		lines := logLines(t, buf)
		if len(lines) != 2 {
			t.Fatalf("want the panic line and the access line: %v", lines)
		}
		panicked, access := lines[0], lines[1]
		if panicked["level"] != "ERROR" || panicked[logging.KeyError] != "nil map" {
			t.Errorf("panic line: %v", panicked)
		}
		if access["level"] != "WARN" || access["aborted"] != true ||
			access[logging.KeyStatus] != float64(http.StatusOK) {
			t.Errorf("access line of an aborted response: %v", access)
		}
	}()
	h.ServeHTTP(
		httptest.NewRecorder(),
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/half", nil),
	)
}

func TestProbesAndUIFilesLogAtDebug(t *testing.T) {
	h, buf := newLogged(t, slog.LevelInfo)
	for _, path := range []string{"/healthz", "/readyz", "/assets/app.js"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
	}
	if buf.Len() != 0 {
		t.Errorf("logged at info: %s", buf)
	}
	h, buf = newLogged(t, slog.LevelDebug)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", nil))
	if lines := logLines(t, buf); len(lines) != 1 || lines[0][logging.KeyRoute] != "GET /healthz" {
		t.Errorf("debug: %v", lines)
	}
}
