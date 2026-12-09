// Package ports holds the intel context's River workers and the HTTP handlers of the generated API.
package ports

import (
	"context"
	"log/slog"

	"github.com/riverqueue/river"

	"github.com/intelcron/intelcron/internal/intel/app/command"
	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/jobs"
	"github.com/intelcron/intelcron/internal/platform/logging"
)

// Log keys of the workers' lines (ADR-0016: the fixed keys are in platform/logging).
const (
	keyObservables = "observables"
	keyNew         = "new"
	keySkipped     = "skipped"
	keyReason      = "reason"
	keyPage        = "page"
	keyIndex       = "index"
	keyChanges     = "changes"
)

// ExtractRunWorker extracts the Observables of a fetched Run and completes it (River, docs/design/run-pipeline.md §4).
// It logs one line per Run that ends: "run extracted" (info; warn when Results were skipped, after a line per skipped
// Result for the first few) or "run failed during extraction" (warn, with the reason).
type ExtractRunWorker struct {
	river.WorkerDefaults[jobs.ExtractRunArgs]
	Extract command.ExtractRun
	// Log is the process logger (required).
	Log *slog.Logger
}

// Work implements river.Worker. An error retries the job; extraction is safe to repeat.
func (w ExtractRunWorker) Work(ctx context.Context, job *river.Job[jobs.ExtractRunArgs]) error {
	res, err := w.Extract.Handle(ctx, job.Args.RunID)
	if err != nil {
		return err
	}
	w.logResult(ctx, job.Args.RunID, res)
	return nil
}

// logResult logs how the Run ended; nothing when it was not extracting.
func (w ExtractRunWorker) logResult(ctx context.Context, runID string, res command.Extraction) {
	ids := []slog.Attr{
		slog.String(logging.KeyRunID, runID),
		slog.String(logging.KeyQueryID, res.QueryID),
		slog.String(logging.KeyConnector, res.Connector),
	}
	switch res.Status {
	case command.ExtractionCompleted:
		for _, s := range res.SkippedErrors {
			w.Log.LogAttrs(
				ctx,
				slog.LevelWarn,
				"skipped a result that could not be read",
				append(
					ids,
					slog.Int(keyPage, s.Page),
					slog.Int(keyIndex, s.Index),
					slog.Any(logging.KeyError, s.Err),
				)...)
		}
		level := slog.LevelInfo
		if res.Skipped > 0 {
			level = slog.LevelWarn
		}
		w.Log.LogAttrs(ctx, level, "run extracted", append(ids,
			slog.Int(keyObservables, res.Observables), slog.Int(keyNew, res.New), slog.Int(keySkipped, res.Skipped))...)
	case command.ExtractionFailed:
		w.Log.LogAttrs(
			ctx,
			slog.LevelWarn,
			"run failed during extraction",
			append(ids, slog.String(keyReason, res.Reason))...)
	}
}

// WriteFalsePositivesWorker writes False positive mark changes to ClickHouse: the outbox job of a mark or unmark
// (ADR-0012).
type WriteFalsePositivesWorker struct {
	river.WorkerDefaults[jobs.WriteFalsePositivesArgs]
	Write command.WriteMarkChanges
	// Log is the process logger (required).
	Log *slog.Logger
}

// Work implements river.Worker. An error retries the job; writing a change again is harmless.
func (w WriteFalsePositivesWorker) Work(ctx context.Context, job *river.Job[jobs.WriteFalsePositivesArgs]) error {
	changes := make([]domain.MarkChange, len(job.Args.Changes))
	for i, c := range job.Args.Changes {
		changes[i] = domain.MarkChange{
			OrgID:      c.OrgID,
			Observable: domain.Observable{Type: domain.ObservableType(c.Type), Value: c.Value},
			QueryID:    c.QueryID,
			Reason:     domain.FPReason(c.Reason),
			Removed:    c.Removed,
			Version:    c.Version,
		}
	}
	if err := w.Write.Handle(ctx, changes); err != nil {
		return err
	}
	w.Log.DebugContext(ctx, "false positive marks copied", keyChanges, len(changes))
	return nil
}

// RemoveDeletedQueryWorker takes a deleted Query out of the Organization's Observable rows.
type RemoveDeletedQueryWorker struct {
	river.WorkerDefaults[jobs.RemoveDeletedQueryArgs]
	Remove command.RemoveDeletedQuery
}

// Work implements river.Worker. An error retries the job; it is safe to repeat.
func (w RemoveDeletedQueryWorker) Work(ctx context.Context, job *river.Job[jobs.RemoveDeletedQueryArgs]) error {
	return w.Remove.Handle(ctx, job.Args.OrgID, job.Args.QueryID)
}
