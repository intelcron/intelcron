// Package jobs holds the River job contracts between bounded contexts (jobs.go) and the River client per process
// role (client.go, ADR-0006, ADR-0008). Plumbing only: the jobs' work lives in the contexts' ports. It is where a
// failed job attempt or a panic in a job is logged (ADR-0016: log once, at the boundary that handles the error).
package jobs

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// Queues: the scheduler's own work, and the Run pipeline's fetch and extract work for workers (extraction is
// CPU-bound and has its own concurrency).
const (
	QueueScheduler = "scheduler"
	QueueRuns      = river.QueueDefault
	QueueExtract   = "extract"
	// QueueNotify sends Alerts to Channels, apart from the Run pipeline so a slow mail server never holds up Runs.
	QueueNotify = "notify"
)

// ScheduleRunsArgs is the scheduler's periodic job: turn due Schedules into queued Runs.
type ScheduleRunsArgs struct{}

// Kind implements river.JobArgs.
func (ScheduleRunsArgs) Kind() string { return "schedule_runs" }

// scheduleRunsPeriod is the shortest time between two scheduler jobs: the job is unique per period, so a leader that
// was just elected does not queue a second one in the same minute.
const scheduleRunsPeriod = time.Minute

// InsertOpts implements river.JobArgsWithInsertOpts: on the scheduler queue, at most one per scheduleRunsPeriod.
func (ScheduleRunsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       QueueScheduler,
		MaxAttempts: 1,
		UniqueOpts:  river.UniqueOpts{ByPeriod: scheduleRunsPeriod},
	}
}

// FetchRunArgs asks a worker to fetch a queued Run's pages (docs/design/run-pipeline.md §2).
type FetchRunArgs struct {
	RunID string `json:"run_id"`
}

// Kind implements river.JobArgs.
func (FetchRunArgs) Kind() string { return "fetch_run" }

// InsertOpts implements river.JobArgsWithInsertOpts: one job per Run.
func (FetchRunArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueRuns, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// TxInserter queues jobs in the same PostgreSQL transaction as the data they follow from (ADR-0008).
type TxInserter interface {
	InsertTx(
		ctx context.Context,
		tx pgx.Tx,
		args river.JobArgs,
		opts *river.InsertOpts,
	) (*rivertype.JobInsertResult, error)
}

// ExtractRunArgs asks a worker to extract the Observables of a fully fetched Run (docs/design/run-pipeline.md §4).
type ExtractRunArgs struct {
	RunID string `json:"run_id"`
}

// Kind implements river.JobArgs.
func (ExtractRunArgs) Kind() string { return "extract_run" }

// InsertOpts implements river.JobArgsWithInsertOpts: one job per Run, on the extract queue.
func (ExtractRunArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueExtract, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// WriteFalsePositivesArgs asks a worker to write False positive mark changes to ClickHouse (ADR-0012): the outbox
// for the copy the API writes right after the PostgreSQL commit. The changes carry no personal data.
type WriteFalsePositivesArgs struct {
	Changes []FalsePositiveChange `json:"changes"`
}

// FalsePositiveChange is one change to a mark (an empty QueryID: for the whole Organization).
type FalsePositiveChange struct {
	OrgID   string    `json:"org_id"`
	Type    string    `json:"type"`
	Value   string    `json:"value"`
	QueryID string    `json:"query_id,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	Removed bool      `json:"removed,omitempty"`
	Version time.Time `json:"version"`
}

// Kind implements river.JobArgs.
func (WriteFalsePositivesArgs) Kind() string { return "write_false_positives" }

// InsertOpts implements river.JobArgsWithInsertOpts: on the default queue, which every worker works.
func (WriteFalsePositivesArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueRuns}
}

// RemoveDeletedQueryArgs asks a worker to take a deleted Query out of the Organization's Observable rows
// (docs/PRODUCT.md: Query; ADR-0013), so it no longer counts in Found in or the facets. Queued in the transaction that
// deletes it.
type RemoveDeletedQueryArgs struct {
	OrgID   string `json:"org_id"`
	QueryID string `json:"query_id"`
}

// Kind implements river.JobArgs.
func (RemoveDeletedQueryArgs) Kind() string { return "remove_deleted_query" }

// InsertOpts implements river.JobArgsWithInsertOpts: on the default queue, once per Query.
func (RemoveDeletedQueryArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueRuns, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// SendAlertArgs asks a worker to send one delivery: the message of one Alert rule for one Run (ADR-0014). Queued
// in the transaction that stores the delivery.
type SendAlertArgs struct {
	DeliveryID string `json:"delivery_id"`
}

// Kind implements river.JobArgs.
func (SendAlertArgs) Kind() string { return "send_alert" }

// SendAlertMaxAttempts bounds the attempts to send one Alert message: River waits about attempt⁴ seconds between
// attempts, so 8 attempts span about an hour (ADR-0014).
const SendAlertMaxAttempts = 8

// InsertOpts implements river.JobArgsWithInsertOpts: on the notify queue, once per delivery.
func (SendAlertArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       QueueNotify,
		MaxAttempts: SendAlertMaxAttempts,
		UniqueOpts:  river.UniqueOpts{ByArgs: true},
	}
}

// EvaluateRunArgs asks a worker to evaluate a complete Run's Alert rules (docs/design/run-pipeline.md §6). Queued in
// the transaction that completes the Run.
type EvaluateRunArgs struct {
	RunID string `json:"run_id"`
}

// Kind implements river.JobArgs.
func (EvaluateRunArgs) Kind() string { return "evaluate_run" }

// InsertOpts implements river.JobArgsWithInsertOpts: on the default queue, once per Run.
func (EvaluateRunArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueRuns, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// RematchAssetsArgs asks a worker to bring an Organization's Asset matches up to one Asset generation (ADR-0021).
// Queued in the transaction that bumps the generation. The generation is part of the args on purpose: a job unique
// per Organization alone would also swallow a change made while one is running.
type RematchAssetsArgs struct {
	OrgID      string `json:"org_id"`
	Generation int64  `json:"generation"`
}

// Kind implements river.JobArgs.
func (RematchAssetsArgs) Kind() string { return "rematch_assets" }

// InsertOpts implements river.JobArgsWithInsertOpts: on the default queue, once per generation.
func (RematchAssetsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueRuns, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}
