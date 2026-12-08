package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"
)

// lastLine decodes the last JSON line in buf.
func lastLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	lines := bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n"))
	var entry map[string]any
	if err := json.Unmarshal(lines[len(lines)-1], &entry); err != nil {
		t.Fatalf("not JSON: %v: %s", err, buf.String())
	}
	return entry
}

func TestContextFieldsOnEveryLine(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, slog.LevelInfo, "json")

	ctx := Scope(t.Context())
	Annotate(ctx, slog.String(KeyRequestID, "r-1"))
	// A derived context (as the session middleware makes) still adds to the same scope.
	inner := With(ctx, slog.String(KeyJobKind, "fetch_run"))
	inner = With(inner, slog.String(KeyRunID, "run-1"))
	Annotate(inner, slog.String(KeyUserID, "u-1"), slog.String(KeyRequestID, "r-2"))

	log.InfoContext(inner, "deep in the call chain", KeyQueryID, "q-1")
	got := lastLine(t, &buf)
	for k, want := range map[string]string{
		KeyRequestID: "r-2", KeyUserID: "u-1", KeyJobKind: "fetch_run", KeyRunID: "run-1", KeyQueryID: "q-1",
	} {
		if got[k] != want {
			t.Errorf("%s = %v, want %q: %v", k, got[k], want, got)
		}
	}

	// The outer context sees what the inner one annotated, but not With's fields.
	log.InfoContext(ctx, "access")
	got = lastLine(t, &buf)
	if got[KeyUserID] != "u-1" || got[KeyRunID] != nil {
		t.Errorf("outer line: %v", got)
	}

	// Without a context, or a scope, nothing is added and nothing breaks.
	log.Info("plain")
	Annotate(context.Background(), slog.String(KeyUserID, "nobody"))
	if got := lastLine(t, &buf); got[KeyUserID] != nil {
		t.Errorf("plain line: %v", got)
	}
	// Context fields are redacted like any other.
	log.InfoContext(With(t.Context(), slog.String("session_token", "s3cret")), "x")
	if got := lastLine(t, &buf); got["session_token"] != redacted {
		t.Errorf("secret from context: %v", got)
	}
}

func TestAtLeast(t *testing.T) {
	var buf bytes.Buffer
	log := AtLeast(New(&buf, slog.LevelDebug, "json"), slog.LevelWarn).With("lib", "river")
	log.Info("chatty")
	log.WarnContext(With(t.Context(), slog.String(KeyJobID, "7")), "worth seeing")
	if got := lastLine(t, &buf); got["msg"] != "worth seeing" || got["lib"] != "river" || got[KeyJobID] != "7" ||
		bytes.Contains(buf.Bytes(), []byte("chatty")) {
		t.Errorf("AtLeast: %s", buf.String())
	}
}

// A grouped logger nests the context fields in its group (documented on New); this pins that behaviour.
func TestGroupedLoggerNestsContextFields(t *testing.T) {
	var buf bytes.Buffer
	ctx := With(t.Context(), slog.String(KeyJobID, "7"))
	New(&buf, slog.LevelInfo, "json").WithGroup("detail").InfoContext(ctx, "x")
	got := lastLine(t, &buf)
	detail, _ := got["detail"].(map[string]any)
	if _, top := got[KeyJobID]; top || detail[KeyJobID] != "7" {
		t.Errorf("job_id: want it inside the group, got %v", got)
	}
}
