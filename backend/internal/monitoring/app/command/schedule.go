package command

import (
	"context"
	"log/slog"
	"time"

	"github.com/intelcron/intelcron/internal/monitoring/domain"
)

// ScheduleOutcome is what applying a plan did to one Query.
type ScheduleOutcome int

const (
	// Skipped means the Query changed meanwhile or another scheduler handles it.
	Skipped ScheduleOutcome = iota
	// Advanced means only the next Run time moved (new Query, disabled Connector, no Run due).
	Advanced
	// Queued means a Run was queued with its fetch job.
	Queued
	// Busy means a Run was due but the Query's previous Run is still active; the next Run time moved on.
	Busy
)

// SchedulerStore is the persistence the scheduler needs (adapters/postgres.SchedulerStore).
type SchedulerStore interface {
	DueQueries(ctx context.Context, now time.Time, limit int) ([]domain.DueQuery, error)
	// Apply carries out a plan in one transaction if the Query still has the expected next Run time: the Run
	// and its fetch job (unless a Run is still active or that Schedule time has one), then the next Run time.
	Apply(ctx context.Context, p domain.SchedulePlan) (ScheduleOutcome, error)
}

// ConnectorStates says which Connectors an Organization has enabled (the collection context's app layer).
type ConnectorStates interface {
	Enabled(ctx context.Context, orgID string) (map[string]bool, error)
}

// ScheduleSummary counts what one scheduling pass did.
type ScheduleSummary struct{ Queued, Advanced, Busy, Skipped int }

// ScheduleDueRuns turns due Schedules into queued Runs (docs/design/run-pipeline.md §1). It runs on the
// elected scheduler only, every minute; safe to run twice (the plan is applied only while still due).
type ScheduleDueRuns struct {
	Store      SchedulerStore
	Connectors ConnectorStates
	Now        func() time.Time
	Log        *slog.Logger
}

// batch is how many due Queries one round looks at.
const batch = 500

// Handle processes every due Query; a Query whose Schedule fails to parse is logged and left alone.
func (c ScheduleDueRuns) Handle(ctx context.Context) (ScheduleSummary, error) {
	var sum ScheduleSummary
	now := c.Now().UTC()
	enabled := map[string]map[string]bool{} // per Organization
	for {
		due, err := c.Store.DueQueries(ctx, now, batch)
		if err != nil {
			return sum, err
		}
		progressed := false
		for _, q := range due {
			states, ok := enabled[q.OrgID]
			if !ok {
				if states, err = c.Connectors.Enabled(ctx, q.OrgID); err != nil {
					return sum, err
				}
				enabled[q.OrgID] = states
			}
			on, known := states[q.Connector]
			plan, err := domain.PlanSchedule(q, now, on || !known)
			if err != nil {
				if c.Log != nil {
					c.Log.WarnContext(
						ctx,
						"query schedule not valid; not scheduled",
						"query",
						q.ID,
						"error",
						err.Error(),
					)
				}
				sum.Skipped++
				continue
			}
			outcome, err := c.Store.Apply(ctx, plan)
			if err != nil {
				return sum, err
			}
			switch outcome {
			case Queued:
				sum.Queued++
				progressed = true
			case Advanced:
				sum.Advanced++
				progressed = true
			case Busy:
				sum.Busy++
				progressed = true
			default:
				sum.Skipped++
			}
		}
		// Done when the last round was not full, or nothing moved (left-over Queries are another scheduler's).
		if len(due) < batch || !progressed {
			return sum, nil
		}
	}
}
