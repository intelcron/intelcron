// Package postgres is the intel context's PostgreSQL adapter: the history of False positive marks, with who and
// the note (ADR-0012), and the per-Organization lock for Observable state updates (ADR-0013).
package postgres

import (
	"context"
	"encoding/hex"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/intel/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/intel/app/command"
	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// Marks stores the history of False positive marks and queues their copy to ClickHouse (outbox).
type Marks struct {
	pool *pgxpool.Pool
	jobs jobs.TxInserter
}

var (
	_ command.MarkStore   = Marks{}
	_ command.MarkHistory = Marks{}
	_ query.MarkReader    = Marks{}
)

// New returns Marks on pool; inserter queues the outbox jobs (nil only for read-only use).
func New(pool *pgxpool.Pool, inserter jobs.TxInserter) Marks {
	return Marks{pool: pool, jobs: inserter}
}

// CurrentMarks implements query.MarkReader: the current marks on these Observables, for any Query or the Organization.
func (s Marks) CurrentMarks(ctx context.Context, orgID string, observables []domain.Observable) ([]domain.Mark, error) {
	if len(observables) == 0 {
		return nil, nil
	}
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	return current(ctx, db.New(s.pool), oid, observables)
}

func current(
	ctx context.Context,
	q *db.Queries,
	oid pgtype.UUID,
	observables []domain.Observable,
) ([]domain.Mark, error) {
	wanted := map[string]bool{}
	types, values := make([]string, 0, len(observables)), make([]string, 0, len(observables))
	for _, i := range observables {
		wanted[domain.Key(i.Type, i.Value)] = true
		types, values = append(types, string(i.Type)), append(values, i.Value)
	}
	rows, err := q.CurrentMarks(
		ctx,
		db.CurrentMarksParams{OrgID: oid, ObservableTypes: types, ObservableValues: values},
	)
	if err != nil {
		return nil, fmt.Errorf("current false positive marks: %w", err)
	}
	var out []domain.Mark
	for _, r := range rows {
		if !wanted[domain.Key(domain.ObservableType(r.ObservableType), r.ObservableValue)] {
			continue // the ANY filters also match other combinations of the types and values
		}
		m := domain.Mark{
			Scope: domain.ScopeOrg, QueryID: uuidString(r.QueryID),
			Observable: domain.Observable{Type: domain.ObservableType(r.ObservableType), Value: r.ObservableValue},
			By:         uuidString(r.ChangedBy), At: r.ChangedAt.Time,
		}
		if m.QueryID != "" {
			m.Scope = domain.ScopeQuery
		}
		if r.Reason != nil {
			m.Reason = domain.FPReason(*r.Reason)
		}
		if r.Note != nil {
			m.Note = *r.Note
		}
		out = append(out, m)
	}
	return out, nil
}

// Mark implements command.MarkStore: one transaction with a history row per Observable and the outbox job.
func (s Marks) Mark(
	ctx context.Context,
	orgID, queryID string,
	r domain.MarkRequest,
	by string,
) ([]domain.MarkChange, error) {
	ids, err := parseIDs(orgID, queryID, by)
	if err != nil {
		return nil, err
	}
	target := ids.query // the Query of a Query mark; none for the Organization
	if r.Scope == domain.ScopeOrg {
		target = pgtype.UUID{}
	}
	var note *string
	if r.Note != "" {
		note = &r.Note
	}
	reason := string(r.Reason)
	return s.change(ctx, func(q *db.Queries) ([]domain.MarkChange, error) {
		existing, err := current(ctx, q, ids.org, r.Observables)
		if err != nil {
			return nil, err
		}
		marked := map[string]bool{}
		for _, m := range existing {
			if m.QueryID == uuidString(target) {
				marked[domain.Key(m.Observable.Type, m.Observable.Value)] = true
			}
		}
		out := make([]domain.MarkChange, 0, len(r.Observables))
		for _, observable := range r.Observables {
			action := "mark"
			if marked[domain.Key(observable.Type, observable.Value)] {
				action = "change"
			}
			at, err := q.InsertChange(ctx, db.InsertChangeParams{
				OrgID:           ids.org,
				QueryID:         target,
				ObservableType:  string(observable.Type),
				ObservableValue: observable.Value,
				Action:          action,
				Reason:          &reason,
				Note:            note,
				ChangedBy:       ids.by,
			})
			if err != nil {
				return nil, fmt.Errorf("insert false positive change: %w", err)
			}
			out = append(
				out,
				domain.MarkChange{
					OrgID:      orgID,
					Observable: observable,
					QueryID:    uuidString(target),
					Reason:     r.Reason,
					Version:    at.Time,
				},
			)
		}
		return out, nil
	})
}

// Unmark implements command.MarkStore: an unmark row for each current mark that applies to these Observables on the
// Query (its own and the Organization's).
func (s Marks) Unmark(
	ctx context.Context,
	orgID, queryID string,
	observables []domain.Observable,
	by string,
) ([]domain.MarkChange, error) {
	ids, err := parseIDs(orgID, queryID, by)
	if err != nil {
		return nil, err
	}
	return s.change(ctx, func(q *db.Queries) ([]domain.MarkChange, error) {
		existing, err := current(ctx, q, ids.org, observables)
		if err != nil {
			return nil, err
		}
		var out []domain.MarkChange
		for _, m := range existing {
			if m.Scope == domain.ScopeQuery && m.QueryID != uuidString(ids.query) {
				continue // another Query's own mark
			}
			target := pgtype.UUID{}
			if m.Scope == domain.ScopeQuery {
				target = ids.query
			}
			at, err := q.InsertChange(ctx, db.InsertChangeParams{
				OrgID:           ids.org,
				QueryID:         target,
				ObservableType:  string(m.Observable.Type),
				ObservableValue: m.Observable.Value,
				Action:          "unmark",
				ChangedBy:       ids.by,
			})
			if err != nil {
				return nil, fmt.Errorf("insert false positive change: %w", err)
			}
			out = append(
				out,
				domain.MarkChange{
					OrgID:      orgID,
					Observable: m.Observable,
					QueryID:    m.QueryID,
					Removed:    true,
					Version:    at.Time,
				},
			)
		}
		return out, nil
	})
}

// change runs write in a transaction and queues the outbox job with its changes (ADR-0008: in the same
// transaction).
func (s Marks) change(
	ctx context.Context,
	write func(*db.Queries) ([]domain.MarkChange, error),
) ([]domain.MarkChange, error) {
	var out []domain.MarkChange
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		changes, err := write(db.New(tx))
		if err != nil || len(changes) == 0 {
			out = changes
			return err
		}
		if _, err := s.jobs.InsertTx(ctx, tx, jobs.WriteFalsePositivesArgs{Changes: ToJob(changes)}, nil); err != nil {
			return fmt.Errorf("queue false positive copy: %w", err)
		}
		out = changes
		return nil
	})
	return out, err
}

// ChangesAfter implements command.MarkHistory: a page of all changes, oldest first, after the change with id
// after ("" = from the start).
func (s Marks) ChangesAfter(ctx context.Context, after string, limit int) ([]domain.MarkChange, string, error) {
	var aid pgtype.UUID
	if after != "" {
		var err error
		if aid, err = toUUID(after); err != nil {
			return nil, "", err
		}
	} else {
		aid = pgtype.UUID{Valid: true} // the zero UUID sorts before every UUIDv7
	}
	pageSize := int32(limit) //nolint:gosec // G115: a small page size
	rows, err := db.New(s.pool).ChangesAfter(ctx, db.ChangesAfterParams{After: aid, PageSize: pageSize})
	if err != nil {
		return nil, "", fmt.Errorf("false positive changes after: %w", err)
	}
	out := make([]domain.MarkChange, len(rows))
	last := after
	for i, r := range rows {
		c := domain.MarkChange{
			OrgID: uuidString(r.OrgID), QueryID: uuidString(r.QueryID),
			Observable: domain.Observable{Type: domain.ObservableType(r.ObservableType), Value: r.ObservableValue},
			Removed:    r.Action == "unmark", Version: r.ChangedAt.Time,
		}
		if r.Reason != nil {
			c.Reason = domain.FPReason(*r.Reason)
		}
		out[i] = c
		last = uuidString(r.ID)
	}
	return out, last, nil
}

// ToJob turns changes into the outbox job's arguments.
func ToJob(changes []domain.MarkChange) []jobs.FalsePositiveChange {
	out := make([]jobs.FalsePositiveChange, len(changes))
	for i, c := range changes {
		out[i] = jobs.FalsePositiveChange{
			OrgID: c.OrgID, Type: string(c.Observable.Type), Value: c.Observable.Value, QueryID: c.QueryID,
			Reason: string(c.Reason), Removed: c.Removed, Version: c.Version,
		}
	}
	return out
}

type markIDs struct{ org, query, by pgtype.UUID }

func parseIDs(orgID, queryID, by string) (markIDs, error) {
	var ids markIDs
	var err error
	if ids.org, err = toUUID(orgID); err != nil {
		return ids, err
	}
	if ids.query, err = toUUID(queryID); err != nil {
		return ids, domain.ErrNotFound
	}
	if ids.by, err = toUUID(by); err != nil {
		return ids, err
	}
	return ids, nil
}

func toUUID(s string) (pgtype.UUID, error) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil {
		return u, fmt.Errorf("invalid id %q: %w", s, err)
	}
	return u, nil
}

func uuidString(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	h := hex.EncodeToString(u.Bytes[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}
