package ports

import (
	"context"
	"log/slog"

	"github.com/riverqueue/river"

	"github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// ScheduleRunsWorker runs the scheduler's periodic job (River, ADR-0006/0008).
type ScheduleRunsWorker struct {
	river.WorkerDefaults[jobs.ScheduleRunsArgs]
	Schedule command.ScheduleDueRuns
	Log      *slog.Logger
}

// Work implements river.Worker.
func (w ScheduleRunsWorker) Work(ctx context.Context, _ *river.Job[jobs.ScheduleRunsArgs]) error {
	sum, err := w.Schedule.Handle(ctx)
	if err != nil {
		return err
	}
	if w.Log != nil && (sum.Queued > 0 || sum.Busy > 0) {
		w.Log.InfoContext(ctx, "scheduled runs", "queued", sum.Queued, "busy", sum.Busy, "advanced", sum.Advanced)
	}
	return nil
}
