package ports

import (
	"context"

	"github.com/riverqueue/river"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// FetchRunWorker fetches a queued Run's pages (River, docs/design/run-pipeline.md §2).
type FetchRunWorker struct {
	river.WorkerDefaults[jobs.FetchRunArgs]
	Fetch command.FetchRun
}

// Work implements river.Worker. An error retries the job, which continues after the last checkpoint.
func (w FetchRunWorker) Work(ctx context.Context, job *river.Job[jobs.FetchRunArgs]) error {
	return w.Fetch.Handle(ctx, job.Args.RunID)
}
