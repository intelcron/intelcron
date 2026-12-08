package httpapi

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
	"strings"
	"testing"

	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
	"github.com/intelcron/intelcron/internal/platform/logging"
)

func TestWriteProblem(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteProblem(rec, http.StatusConflict, "Query was changed by someone else")
	if rec.Code != http.StatusConflict || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	var p Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.Type != "about:blank" || p.Title != "Conflict" || p.Status != 409 || p.Detail == nil ||
		*p.Detail != "Query was changed by someone else" {
		t.Errorf("problem = %+v", p)
	}

	rec = httptest.NewRecorder()
	WriteProblem(rec, http.StatusInternalServerError, "")
	if body := rec.Body.String(); !json.Valid([]byte(body)) || strings.Contains(body, "detail") {
		t.Errorf("empty detail must be omitted: %s", body)
	}
}

// failingAPI answers GetAuthConfig with an internal error; any other operation is not implemented.
type failingAPI struct {
	gen.StrictServerInterface
}

func (failingAPI) GetAuthConfig(
	context.Context,
	gen.GetAuthConfigRequestObject,
) (gen.GetAuthConfigResponseObject, error) {
	return nil, errors.New("postgres: connection refused")
}

func TestMountLogsFailuresWithTheOperation(t *testing.T) {
	var buf bytes.Buffer
	log := logging.New(&buf, slog.LevelInfo, "json")
	mux := http.NewServeMux()
	Mount(mux, failingAPI{}, Options{}, log)

	ctx := logging.Scope(t.Context())
	logging.Annotate(ctx, slog.String(logging.KeyRequestID, "r-1"))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, BasePath+"/auth-config", nil))

	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "postgres") {
		t.Fatalf("answer: %d %s (never the internal error)", rec.Code, rec.Body)
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("one JSON line: %v: %s", err, buf.String())
	}
	if line["msg"] != "api handler failed" || line["level"] != "ERROR" || line[logging.KeyRequestID] != "r-1" ||
		line[logging.KeyOperation] != "GetAuthConfig" || line[logging.KeyError] != "postgres: connection refused" {
		t.Errorf("error line: %v", line)
	}
}

// brokenCSV is a body that fails after part of the export was written.
type brokenCSV struct{}

func (brokenCSV) Read([]byte) (int, error) { return 0, errors.New("read with WriteTo") }

func (brokenCSV) WriteTo(w io.Writer) (int64, error) {
	n, _ := io.WriteString(w, "value,type\n")
	return int64(n), fmt.Errorf("%w: clickhouse: timeout", ErrResponseStarted)
}

// exportingAPI answers ExportOrgObservables with a CSV that breaks off.
type exportingAPI struct {
	gen.StrictServerInterface
}

func (exportingAPI) ExportOrgObservables(
	context.Context,
	gen.ExportOrgObservablesRequestObject,
) (gen.ExportOrgObservablesResponseObject, error) {
	return gen.ExportOrgObservables200TextCsvResponse{
		ObservableCsvTextCsvResponse: gen.ObservableCsvTextCsvResponse{Body: brokenCSV{}},
	}, nil
}

func TestMountAbortsAStartedResponse(t *testing.T) {
	var buf bytes.Buffer
	log := logging.New(&buf, slog.LevelInfo, "json")
	mux := http.NewServeMux()
	Mount(mux, exportingAPI{}, Options{}, log)

	rec := httptest.NewRecorder()
	defer func() {
		if err, _ := recover().(error); !errors.Is(err, http.ErrAbortHandler) {
			t.Fatalf("want http.ErrAbortHandler for net/http to drop the connection, recovered %v", err)
		}
		if strings.Contains(rec.Body.String(), "problem") || strings.Contains(rec.Body.String(), "{") {
			t.Errorf("no problem appended to the started body: %q", rec.Body)
		}
		if !strings.Contains(buf.String(), `"msg":"api response aborted"`) ||
			!strings.Contains(buf.String(), `"level":"ERROR"`) {
			t.Errorf("error line: %s", buf.String())
		}
	}()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, BasePath+"/observables/export", nil))
}
