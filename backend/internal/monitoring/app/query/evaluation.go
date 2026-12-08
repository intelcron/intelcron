package query

import (
	"context"

	"github.com/intelcron/intelcron/internal/monitoring/domain"
)

// EvaluationStore reads a Run with its Query and the Query's earlier complete Runs (adapters/postgres.RunStore).
type EvaluationStore interface {
	// EvaluationFacts returns domain.ErrNotFound when there is no such Run.
	EvaluationFacts(ctx context.Context, runID string, previous int) (domain.EvaluationFacts, error)
}

// PreviousRuns is how many earlier complete Runs evaluation compares with (Anomaly: the previous 14 Runs;
// docs/PRODUCT.md: Alert rule).
const PreviousRuns = 14

// RunForEvaluation gives the alerting context the facts to evaluate a Run's Alert rules (ADR-0007: through
// monitoring's app layer). Internal: called by the evaluate_run job, no signed-in user.
type RunForEvaluation struct{ Store EvaluationStore }

// Handle errors: domain.ErrNotFound.
func (r RunForEvaluation) Handle(ctx context.Context, runID string) (domain.EvaluationFacts, error) {
	return r.Store.EvaluationFacts(ctx, runID, PreviousRuns)
}

// CompleteRunCounter counts a Query's complete Runs (adapters/postgres.RunStore).
type CompleteRunCounter interface {
	CompleteRuns(ctx context.Context, queryID string) (int, error)
}

// CountCompleteRuns gives the alerting context how many complete Runs a Query has (Anomaly's learning phase).
// Callers have already checked that the Query is in the signed-in user's Organization.
type CountCompleteRuns struct{ Store CompleteRunCounter }

// Handle returns the count.
func (c CountCompleteRuns) Handle(ctx context.Context, queryID string) (int, error) {
	return c.Store.CompleteRuns(ctx, queryID)
}
