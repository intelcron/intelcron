package command

import (
	"context"
	"fmt"

	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// RunStore is the persistence of Run state while a Run is fetched (adapters/postgres.RunStore).
type RunStore interface {
	// StartFetch moves a queued or interrupted Run to fetching and returns what fetching needs
	// (domain.ErrRunNotFetchable when it is already past fetching).
	StartFetch(ctx context.Context, runID string) (domain.FetchTarget, error)
	// Checkpoint records the pages and Results stored so far and the cursor of the next page.
	Checkpoint(ctx context.Context, runID string, pagesDone, results int, cursor string) error
	// FinishFetch marks the fetch complete and queues the extract job, in one transaction.
	FinishFetch(ctx context.Context, runID string, r domain.FetchResult) error
	FailRun(ctx context.Context, runID string, f domain.FetchFailure) error
	SkipRun(ctx context.Context, runID, reason string) error
	// StartExtract returns a fetched Run waiting for extraction (domain.ErrRunNotExtractable otherwise).
	StartExtract(ctx context.Context, runID string) (domain.ExtractTarget, error)
	// CompleteRun marks an extracting Run succeeded with its Observable counts (domain.ErrRunNotExtractable when it
	// no longer is extracting).
	CompleteRun(ctx context.Context, runID string, c domain.Completion) error
	FailExtract(ctx context.Context, runID, reason string) error
}

// RunLifecycle is how the collection and intel contexts move a Run through fetching and extraction (ADR-0007:
// monitoring owns Runs; other contexts change them through its app layer). Internal calls from workers; no signed-in
// user.
type RunLifecycle struct{ Store RunStore }

// StartFetch moves a queued Run to fetching and returns what the fetch needs.
func (l RunLifecycle) StartFetch(ctx context.Context, runID string) (domain.FetchTarget, error) {
	return l.Store.StartFetch(ctx, runID)
}

// Checkpoint records a fetch's progress: pages done, Results so far and the next page's cursor.
func (l RunLifecycle) Checkpoint(ctx context.Context, runID string, pagesDone, results int, cursor string) error {
	return l.Store.Checkpoint(ctx, runID, pagesDone, results, cursor)
}

// FinishFetch records a fetch that got every page; the Run moves on to extraction.
func (l RunLifecycle) FinishFetch(ctx context.Context, runID string, r domain.FetchResult) error {
	return l.Store.FinishFetch(ctx, runID, r)
}

// FailRun ends a Run as failed during fetching, with the failing page and the reason.
func (l RunLifecycle) FailRun(ctx context.Context, runID string, f domain.FetchFailure) error {
	return l.Store.FailRun(ctx, runID, f)
}

// SkipRun ends a Run as skipped, with the reason.
func (l RunLifecycle) SkipRun(ctx context.Context, runID, reason string) error {
	return l.Store.SkipRun(ctx, runID, reason)
}

// StartExtract moves a fetched Run to extracting and returns what extraction needs.
func (l RunLifecycle) StartExtract(ctx context.Context, runID string) (domain.ExtractTarget, error) {
	return l.Store.StartExtract(ctx, runID)
}

// CompleteRun ends a Run as succeeded, with its counts.
func (l RunLifecycle) CompleteRun(ctx context.Context, runID string, c domain.Completion) error {
	return l.Store.CompleteRun(ctx, runID, c)
}

// FailExtract ends a Run as failed during extraction, with the reason.
func (l RunLifecycle) FailExtract(ctx context.Context, runID, reason string) error {
	return l.Store.FailExtract(ctx, runID, reason)
}

// ManualRuns queues Run now Runs (adapters/postgres.RunStore).
type ManualRuns interface {
	// QueueManualRun inserts a queued Run and its fetch job in one transaction and returns the Run. With an
	// idempotency key that already has a Run, it returns that Run instead. domain.ErrRunActive when the Query
	// already has an active Run.
	QueueManualRun(ctx context.Context, q domain.Query, requestedBy, idempotencyKey string) (domain.Run, error)
}

// QueryReader reads a Query of the Organization (adapters/postgres.Store).
type QueryReader interface {
	Query(ctx context.Context, orgID, id string) (domain.Query, error)
}

// MaxIdempotencyKeyLength bounds the Idempotency-Key header (ADR-0009).
const MaxIdempotencyKeyLength = 200

// RunNow queues a Run of a Query right away, outside its Schedule (docs/PRODUCT.md: Run; ADR-0009). It does
// not move the Schedule. Admins run any Query, Analysts their own (ADR-0010).
type RunNow struct {
	Queries    QueryReader
	Runs       ManualRuns
	Connectors ConnectorStates
}

// Handle errors: domain.ErrNotFound, auth.ErrForbidden, domain.InvalidFieldError (Idempotency-Key),
// domain.CannotRunError, domain.ErrRunActive.
func (r RunNow) Handle(ctx context.Context, queryID, idempotencyKey string) (domain.Run, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return domain.Run{}, err
	}
	if idempotencyKey == "" || len(idempotencyKey) > MaxIdempotencyKeyLength {
		return domain.Run{}, domain.InvalidFieldError{
			Field:  "Idempotency-Key",
			Reason: fmt.Sprintf("Send an Idempotency-Key of 1 to %d characters.", MaxIdempotencyKeyLength),
		}
	}
	q, err := r.Queries.Query(ctx, p.OrgID, queryID)
	if err != nil {
		return domain.Run{}, err
	}
	if err := CanChange(p, q); err != nil {
		return domain.Run{}, err
	}
	if q.Status != domain.Active {
		return domain.Run{}, domain.CannotRunError{Reason: "This Query is paused. Resume it to run it."}
	}
	enabled, err := r.Connectors.Enabled(ctx, p.OrgID)
	if err != nil {
		return domain.Run{}, err
	}
	if on, known := enabled[q.Connector]; known && !on {
		return domain.Run{}, domain.CannotRunError{
			Reason: "This Query's Connector is disabled. An Admin can enable it on the Connectors page.",
		}
	}
	return r.Runs.QueueManualRun(ctx, q, p.UserID, idempotencyKey)
}
