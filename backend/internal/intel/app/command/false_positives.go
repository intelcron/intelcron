package command

import (
	"context"
	"log/slog"

	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/logging"
)

// Queries tells intel about a Query of the signed-in user's Organization (monitoring's app layer);
// domain.ErrNotFound when there is none.
type Queries interface {
	Query(ctx context.Context, queryID string) (domain.QueryFacts, error)
}

// MarkStore keeps the history of False positive marks (adapters/postgres, ADR-0012). Each call is one
// transaction that also queues the copy to ClickHouse (outbox), and returns the changes it made.
type MarkStore interface {
	// Mark sets (or replaces) the marks of a request, for the Query or the Organization.
	Mark(ctx context.Context, orgID, queryID string, r domain.MarkRequest, by string) ([]domain.MarkChange, error)
	// Unmark removes the marks that apply to these Observables on the Query: its own and the Organization's.
	Unmark(
		ctx context.Context,
		orgID, queryID string,
		observables []domain.Observable,
		by string,
	) ([]domain.MarkChange, error)
}

// MarkIndex holds the current marks next to the Observables (adapters/clickhouse, ADR-0012). Writing a change twice is
// harmless.
type MarkIndex interface {
	WriteMarks(ctx context.Context, changes []domain.MarkChange) error
}

// writeNow copies changes to ClickHouse right after the commit, so a list reloaded straight away shows them. A
// failure only delays that: the outbox job writes them again.
func writeNow(ctx context.Context, index MarkIndex, log *slog.Logger, changes []domain.MarkChange) {
	if err := index.WriteMarks(ctx, changes); err != nil {
		log.WarnContext(ctx, "false positive marks not copied yet; the outbox job copies them", logging.KeyError, err)
	}
}

// mayMark: a Query's author and Admins mark its Observables (ADR-0010). An Organization-wide mark is set from a Query
// the user may mark on (any Analyst or Admin, docs/PRODUCT.md: False positive).
func mayMark(ctx context.Context, queries Queries, queryID string) (auth.Principal, domain.QueryFacts, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return p, domain.QueryFacts{}, err
	}
	q, err := queries.Query(ctx, queryID)
	if err != nil {
		return p, q, err
	}
	if p.Role != auth.RoleAdmin && q.AuthorID != p.UserID {
		return p, q, auth.ErrForbidden
	}
	return p, q, nil
}

// MarkFalsePositives marks Observables of a Query as False positives (docs/PRODUCT.md: False positive).
type MarkFalsePositives struct {
	Queries Queries
	Store   MarkStore
	Index   MarkIndex
	// Log is the process logger (required).
	Log *slog.Logger
}

// Handle errors: domain.ErrNotFound, auth.ErrForbidden, domain.InvalidFieldError.
func (m MarkFalsePositives) Handle(ctx context.Context, queryID string, r domain.MarkRequest) error {
	p, q, err := mayMark(ctx, m.Queries, queryID)
	if err != nil {
		return err
	}
	r, err = domain.CheckMarkRequest(r)
	if err != nil {
		return err
	}
	changes, err := m.Store.Mark(ctx, p.OrgID, q.ID, r, p.UserID)
	if err != nil {
		return err
	}
	writeNow(ctx, m.Index, m.Log, changes)
	return nil
}

// UnmarkFalsePositives removes the marks that apply to Observables of a Query (its own and the Organization's).
type UnmarkFalsePositives struct {
	Queries Queries
	Store   MarkStore
	Index   MarkIndex
	// Log is the process logger (required).
	Log *slog.Logger
}

// Handle errors: domain.ErrNotFound, auth.ErrForbidden, domain.InvalidFieldError.
func (u UnmarkFalsePositives) Handle(ctx context.Context, queryID string, observables []domain.Observable) error {
	p, q, err := mayMark(ctx, u.Queries, queryID)
	if err != nil {
		return err
	}
	observables, err = domain.CheckObservables(observables)
	if err != nil {
		return err
	}
	changes, err := u.Store.Unmark(ctx, p.OrgID, q.ID, observables, p.UserID)
	if err != nil {
		return err
	}
	writeNow(ctx, u.Index, u.Log, changes)
	return nil
}

// WriteMarkChanges writes mark changes to ClickHouse: the outbox job's work (ports, River). No user: the job was
// queued by a checked change.
type WriteMarkChanges struct{ Index MarkIndex }

// Handle writes the changes; an error retries the job.
func (w WriteMarkChanges) Handle(ctx context.Context, changes []domain.MarkChange) error {
	return w.Index.WriteMarks(ctx, changes)
}

// MarkHistory reads all changes to marks in pages (adapters/postgres).
type MarkHistory interface {
	// ChangesAfter returns up to limit changes after the change with id after ("" = from the start), and the id of
	// the last one.
	ChangesAfter(ctx context.Context, after string, limit int) ([]domain.MarkChange, string, error)
}

// CopyMarks copies every change from the history to ClickHouse (ADR-0012), so ClickHouse has all current marks:
// after the migration that introduced them, or to rebuild the table. Run by `intelcron migrate`; safe to repeat,
// as each change is written with its own version.
type CopyMarks struct {
	History MarkHistory
	Index   MarkIndex
}

// copyPage is how many changes one ClickHouse insert carries.
const copyPage = 10_000

// Handle returns how many changes it copied.
func (c CopyMarks) Handle(ctx context.Context) (int, error) {
	after, n := "", 0
	for {
		changes, last, err := c.History.ChangesAfter(ctx, after, copyPage)
		if err != nil {
			return n, err
		}
		if len(changes) == 0 {
			return n, nil
		}
		if err := c.Index.WriteMarks(ctx, changes); err != nil {
			return n, err
		}
		n += len(changes)
		after = last
	}
}
