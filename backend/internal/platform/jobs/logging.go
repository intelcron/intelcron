package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/intelcron/intelcron/internal/platform/logging"
)

// jobFields returns the fields every line about job has (ADR-0016).
func jobFields(job *rivertype.JobRow) []slog.Attr {
	return []slog.Attr{
		slog.String(logging.KeyJobKind, job.Kind),
		slog.Int64(logging.KeyJobID, job.ID),
		slog.Int(logging.KeyAttempt, job.Attempt),
	}
}

// logFields is worker middleware that puts the job's fields on every line logged while it is worked.
func logFields(ctx context.Context, job *rivertype.JobRow, doInner func(context.Context) error) error {
	return doInner(logging.With(ctx, jobFields(job)...))
}

// errorLogger is River's ErrorHandler: it logs each failed attempt once, at warn while River retries it and at
// error when it gave up, and a panic with its stack trace (River itself logs these at info, without the attempt or
// the stack). It never changes what River does next.
type errorLogger struct {
	log *slog.Logger
}

var _ river.ErrorHandler = errorLogger{}

// HandleError implements river.ErrorHandler.
func (h errorLogger) HandleError(ctx context.Context, job *rivertype.JobRow, err error) *river.ErrorHandlerResult {
	attrs := append(jobFields(job), slog.Int(logging.KeyMaxAttempts, job.MaxAttempts), slog.Any(logging.KeyError, err))
	if job.Attempt >= job.MaxAttempts {
		h.log.LogAttrs(ctx, slog.LevelError, "job failed; no attempts left", attrs...)
		return nil
	}
	h.log.LogAttrs(ctx, slog.LevelWarn, "job attempt failed; retrying", attrs...)
	return nil
}

// HandlePanic implements river.ErrorHandler.
func (h errorLogger) HandlePanic(
	ctx context.Context,
	job *rivertype.JobRow,
	panicVal any,
	trace string,
) *river.ErrorHandlerResult {
	attrs := append(
		jobFields(job),
		slog.Int(logging.KeyMaxAttempts, job.MaxAttempts),
		slog.String(logging.KeyError, fmt.Sprint(panicVal)),
		slog.String(logging.KeyStack, trace),
	)
	h.log.LogAttrs(ctx, slog.LevelError, "job panicked", attrs...)
	return nil
}

// riverLogger is the logger River gets: only its warnings and errors, unless the process logs at debug. River logs
// routine events (leadership, job errors already logged by errorLogger) at info. River's own error line for a job
// panic is dropped at every level: errorLogger.HandlePanic logs it once, with the attempt and the stack (ADR-0016).
func riverLogger(log *slog.Logger) *slog.Logger {
	if !log.Enabled(context.Background(), slog.LevelDebug) {
		log = logging.AtLeast(log, slog.LevelWarn)
	}
	return slog.New(dropRiverPanicLine{log.Handler()})
}

// riverPanicMessage ends the line River's job executor logs when a worker panics (River v0.51,
// internal/jobexecutor). If River rewords it, the panic is logged twice again, never lost.
const riverPanicMessage = ": panic recovery; possible bug with Worker"

// dropRiverPanicLine drops River's line about a job panic, which errorLogger already logs.
type dropRiverPanicLine struct {
	slog.Handler
}

func (h dropRiverPanicLine) Handle(ctx context.Context, r slog.Record) error {
	if strings.HasSuffix(r.Message, riverPanicMessage) {
		return nil
	}
	return h.Handler.Handle(ctx, r)
}

func (h dropRiverPanicLine) WithAttrs(attrs []slog.Attr) slog.Handler {
	return dropRiverPanicLine{h.Handler.WithAttrs(attrs)}
}

func (h dropRiverPanicLine) WithGroup(name string) slog.Handler {
	return dropRiverPanicLine{h.Handler.WithGroup(name)}
}
