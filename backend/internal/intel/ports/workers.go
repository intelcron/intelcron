// Package ports holds the intel context's River workers.
package ports

import (
	"context"

	"github.com/riverqueue/river"

	"github.com/intelcron/intelcron/internal/intel/app/command"
	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// ExtractRunWorker extracts the Observables of a fetched Run and completes it (River, docs/design/run-pipeline.md §4).
type ExtractRunWorker struct {
	river.WorkerDefaults[jobs.ExtractRunArgs]
	Extract command.ExtractRun
}

// Work implements river.Worker. An error retries the job; extraction is safe to repeat.
func (w ExtractRunWorker) Work(ctx context.Context, job *river.Job[jobs.ExtractRunArgs]) error {
	return w.Extract.Handle(ctx, job.Args.RunID)
}

// WriteFalsePositivesWorker writes False positive mark changes to ClickHouse: the outbox job of a mark or unmark
// (ADR-0012).
type WriteFalsePositivesWorker struct {
	river.WorkerDefaults[jobs.WriteFalsePositivesArgs]
	Write command.WriteMarkChanges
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
	return w.Write.Handle(ctx, changes)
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
