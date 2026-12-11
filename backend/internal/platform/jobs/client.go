package jobs

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

// jobTimeout bounds one attempt of a job that does not set its own. An extract attempt handles one Run's Results
// (docs/design/run-pipeline.md) in seconds, so 10 minutes only stops a job that hangs. fetch_run sets none: a fetch
// takes a page per rate-limit slot, up to 1,000 pages, under its own deadline from the Query's Max results.
const jobTimeout = 10 * time.Minute

// NewInserter returns an insert-only River client (it never works jobs).
func NewInserter(pool *pgxpool.Pool) (*river.Client[pgx.Tx], error) {
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		return nil, fmt.Errorf("create river inserter: %w", err)
	}
	return client, nil
}

// Options configure the River client of a process.
type Options struct {
	// Scheduler: take part in leader election and run the periodic scheduler job (only the leader inserts it).
	Scheduler bool
	// Queues this process works, with how many jobs at once.
	Queues map[string]int
	// Workers for the job kinds of those queues.
	Workers *river.Workers
	// SchedulerInterval is how often the scheduler job runs: at least scheduleRunsPeriod, as the job is unique per
	// that period and more frequent inserts would be skipped (default one minute).
	SchedulerInterval time.Duration
	// Log gets failed and panicked jobs (with their job_kind, job_id and attempt) and River's warnings; nil
	// discards them.
	Log *slog.Logger
}

// NewClient returns the River client for a process: leader election only for the scheduler role (pure
// workers do not take part, ADR-0006). Start and Stop it with the process.
func NewClient(pool *pgxpool.Pool, o Options) (*river.Client[pgx.Tx], error) {
	if len(o.Queues) == 0 {
		return nil, errors.New("river client needs at least one queue")
	}
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	cfg := &river.Config{
		Logger:                 riverLogger(log),
		ErrorHandler:           errorLogger{log: log},
		Middleware:             []rivertype.Middleware{river.WorkerMiddlewareFunc(logFields)},
		Workers:                o.Workers,
		Queues:                 map[string]river.QueueConfig{},
		LeaderElectionDisabled: !o.Scheduler,
		JobTimeout:             jobTimeout,
	}
	for name, n := range o.Queues {
		cfg.Queues[name] = river.QueueConfig{MaxWorkers: n}
	}
	if o.Scheduler {
		interval := o.SchedulerInterval
		if interval == 0 {
			interval = scheduleRunsPeriod
		}
		if interval < scheduleRunsPeriod {
			return nil, fmt.Errorf("scheduler interval %s: must be at least %s", interval, scheduleRunsPeriod)
		}
		cfg.PeriodicJobs = []*river.PeriodicJob{
			river.NewPeriodicJob(river.PeriodicInterval(interval), func() (river.JobArgs, *river.InsertOpts) {
				return ScheduleRunsArgs{}, nil
			}, &river.PeriodicJobOpts{ID: "schedule_runs", RunOnStart: true}),
		}
	}
	client, err := river.NewClient(riverpgxv5.New(pool), cfg)
	if err != nil {
		return nil, fmt.Errorf("create river client: %w", err)
	}
	return client, nil
}
