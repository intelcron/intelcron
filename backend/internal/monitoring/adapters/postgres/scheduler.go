package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/monitoring/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// SchedulerStore implements command.SchedulerStore: due Queries, and applying a plan with its fetch job in
// one transaction.
type SchedulerStore struct {
	pool *pgxpool.Pool
	jobs jobs.TxInserter
}

var _ command.SchedulerStore = SchedulerStore{}

// NewSchedulerStore returns a SchedulerStore that queues fetch jobs with inserter.
func NewSchedulerStore(pool *pgxpool.Pool, inserter jobs.TxInserter) SchedulerStore {
	return SchedulerStore{pool: pool, jobs: inserter}
}

// DueQueries implements command.SchedulerStore.
func (s SchedulerStore) DueQueries(ctx context.Context, now time.Time, limit int) ([]domain.DueQuery, error) {
	lim := int32(limit) //nolint:gosec // G115: a small constant
	rows, err := db.New(s.pool).DueQueries(ctx, db.DueQueriesParams{Now: ts(now), Lim: lim})
	if err != nil {
		return nil, err
	}
	out := make([]domain.DueQuery, len(rows))
	for i, r := range rows {
		out[i] = domain.DueQuery{
			ID: uuidString(r.ID), OrgID: uuidString(r.OrgID), Connector: r.Connector,
			Schedule: domain.Schedule{Kind: domain.ScheduleKind(r.ScheduleKind), Value: r.Schedule},
		}
		if r.NextRunAt.Valid {
			t := r.NextRunAt.Time
			out[i].NextRunAt = &t
		}
	}
	return out, nil
}

// Apply implements command.SchedulerStore.
func (s SchedulerStore) Apply(ctx context.Context, p domain.SchedulePlan) (command.ScheduleOutcome, error) {
	qid, err := toUUID(p.QueryID)
	if err != nil {
		return command.Skipped, err
	}
	outcome := command.Skipped
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		locked, err := q.LockDueQuery(ctx, db.LockDueQueryParams{ID: qid, Expected: optionalTS(p.Expected)})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // changed meanwhile, or another scheduler holds it
		}
		if err != nil {
			return err
		}
		outcome = command.Advanced
		if p.RunAt != nil {
			busy, err := q.HasActiveRun(ctx, qid)
			if err != nil {
				return err
			}
			if busy {
				outcome = command.Busy
			} else {
				runID, err := q.InsertRun(
					ctx,
					db.InsertRunParams{OrgID: locked.OrgID, QueryID: qid, ScheduledFor: ts(*p.RunAt)},
				)
				switch {
				case errors.Is(err, pgx.ErrNoRows): // this Schedule time already has a Run
				case err != nil:
					return err
				default:
					if _, err := s.jobs.InsertTx(
						ctx,
						tx,
						jobs.FetchRunArgs{RunID: uuidString(runID)},
						nil,
					); err != nil {
						return err
					}
					outcome = command.Queued
				}
			}
		}
		return q.SetNextRun(ctx, db.SetNextRunParams{ID: qid, Next: optionalTS(p.Next)})
	})
	return outcome, err
}

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func optionalTS(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return ts(*t)
}
