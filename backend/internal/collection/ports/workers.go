package ports

import (
	"context"
	"time"

	"github.com/riverqueue/river"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// FetchRunWorker fetches a queued Run's pages (River, docs/design/run-pipeline.md §2).
type FetchRunWorker struct {
	river.WorkerDefaults[jobs.FetchRunArgs]
	Fetch command.FetchRun
}

// Timeout implements river.Worker: none from River, as the fetch sets its own deadline from the Query's Max
// results (command.FetchTimeout); River's 10-minute default would end a Run of many pages halfway.
func (FetchRunWorker) Timeout(*river.Job[jobs.FetchRunArgs]) time.Duration { return -1 }

// Work implements river.Worker. An error retries the job, which continues after the last checkpoint.
func (w FetchRunWorker) Work(ctx context.Context, job *river.Job[jobs.FetchRunArgs]) error {
	return w.Fetch.Handle(ctx, job.Args.RunID)
}
