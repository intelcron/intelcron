package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/riverqueue/river/rivertype"

	"github.com/intelcron/intelcron/internal/platform/logging"
)

func TestJobLogging(t *testing.T) {
	var buf bytes.Buffer
	log := logging.New(&buf, slog.LevelInfo, "json")
	last := func() map[string]any {
		t.Helper()
		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		var entry map[string]any
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &entry); err != nil {
			t.Fatalf("not JSON: %v: %s", err, buf.String())
		}
		return entry
	}
	job := &rivertype.JobRow{ID: 42, Kind: "fetch_run", Attempt: 2, MaxAttempts: 5}

	// Lines logged while the job is worked carry its fields.
	err := logFields(t.Context(), job, func(ctx context.Context) error {
		log.InfoContext(ctx, "page fetched")
		return nil
	})
	if got := last(); err != nil || got[logging.KeyJobKind] != "fetch_run" || got[logging.KeyJobID] != float64(42) ||
		got[logging.KeyAttempt] != float64(2) {
		t.Errorf("worked job: %v %v", got, err)
	}

	h := errorLogger{log: log}
	h.HandleError(t.Context(), job, errors.New("platform unreachable"))
	if got := last(); got["level"] != "WARN" || got["msg"] != "job attempt failed; retrying" ||
		got[logging.KeyError] != "platform unreachable" || got["max_attempts"] != float64(5) {
		t.Errorf("retried attempt: %v", got)
	}
	job.Attempt = 5
	h.HandleError(t.Context(), job, errors.New("platform unreachable"))
	if got := last(); got["level"] != "ERROR" || got["msg"] != "job failed; no attempts left" {
		t.Errorf("last attempt: %v", got)
	}
	h.HandlePanic(t.Context(), job, "index out of range", "goroutine 1 [running]:\nmain.go:1")
	got := last()
	stack, _ := got[logging.KeyStack].(string)
	if got["level"] != "ERROR" || got[logging.KeyError] != "index out of range" ||
		!strings.Contains(stack, "goroutine 1") || got[logging.KeyJobKind] != "fetch_run" {
		t.Errorf("panic: %v", got)
	}

	// River only gets its warnings and errors, unless the process logs at debug.
	if riverLogger(log).Enabled(t.Context(), slog.LevelInfo) {
		t.Error("River logs at info")
	}
	if !riverLogger(logging.New(&buf, slog.LevelDebug, "json")).Enabled(t.Context(), slog.LevelDebug) {
		t.Error("River is quiet at debug")
	}
}

func TestRiverPanicLineIsDropped(t *testing.T) {
	for _, level := range []slog.Level{slog.LevelInfo, slog.LevelDebug} {
		var buf bytes.Buffer
		log := riverLogger(logging.New(&buf, level, "json"))
		log.ErrorContext(t.Context(), "JobExecutor"+riverPanicMessage, slog.String("panic_val", "boom"))
		if buf.Len() != 0 {
			t.Errorf("level %s: River's panic line logged: %s", level, &buf)
		}
		log.With(slog.String("x", "y")).ErrorContext(t.Context(), "JobExecutor"+riverPanicMessage)
		if buf.Len() != 0 {
			t.Errorf("level %s: River's panic line logged through With: %s", level, &buf)
		}
		log.ErrorContext(t.Context(), "elector: lost leadership")
		if !strings.Contains(buf.String(), "lost leadership") {
			t.Errorf("level %s: River's other errors must pass: %q", level, &buf)
		}
	}
}
