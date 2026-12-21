package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/monitoring/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// RunStore implements command.RunStore on PostgreSQL; finishing a fetch queues the extract job in the same
// transaction (ADR-0008).
type RunStore struct {
	pool *pgxpool.Pool
	jobs jobs.TxInserter
}

var _ command.RunStore = RunStore{}

// NewRunStore returns a RunStore that queues extract jobs with inserter.
func NewRunStore(pool *pgxpool.Pool, inserter jobs.TxInserter) RunStore {
	return RunStore{pool: pool, jobs: inserter}
}

// StartFetch implements command.RunStore.
func (s RunStore) StartFetch(ctx context.Context, runID string) (domain.FetchTarget, error) {
	id, err := toUUID(runID)
	if err != nil {
		return domain.FetchTarget{}, domain.ErrRunNotFetchable
	}
	var t domain.FetchTarget
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if _, err := q.StartFetch(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrRunNotFetchable
		} else if err != nil {
			return err
		}
		r, err := q.RunForFetch(ctx, id)
		if err != nil {
			return err
		}
		t = domain.FetchTarget{
			RunID: runID, OrgID: uuidString(r.OrgID), QueryID: uuidString(r.QueryID), AuthorID: uuidString(r.AuthorID),
			Connector: r.Connector, QueryString: r.QueryString, QueryActive: r.QueryStatus == string(domain.Active),
			MaxResults: int(r.MaxResults), PagesDone: int(r.PagesDone), Results: int(r.Results), Cursor: r.Cursor,
		}
		return nil
	})
	return t, err
}

// Checkpoint implements command.RunStore.
func (s RunStore) Checkpoint(ctx context.Context, runID string, pagesDone, results int, cursor string) error {
	id, err := toUUID(runID)
	if err != nil {
		return err
	}
	return db.New(s.pool).CheckpointRun(ctx, db.CheckpointRunParams{
		ID:        id,
		PagesDone: int32(pagesDone), //nolint:gosec // G115: bounded by Max results
		Results:   int32(results),   //nolint:gosec // G115: bounded by Max results
		Cursor:    cursor,
	})
}

// FinishFetch implements command.RunStore.
func (s RunStore) FinishFetch(ctx context.Context, runID string, r domain.FetchResult) error {
	id, err := toUUID(runID)
	if err != nil {
		return err
	}
	var total *int32
	if r.TotalAvailable != nil {
		v := int32(min(*r.TotalAvailable, 1<<31-1)) //nolint:gosec // G115: clamped
		total = &v
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		n, err := db.New(tx).FinishFetch(ctx, db.FinishFetchParams{
			ID:             id,
			PagesDone:      int32(r.PagesDone), //nolint:gosec // G115: bounded by Max results
			Results:        int32(r.Results),   //nolint:gosec // G115: bounded by Max results
			TotalAvailable: total,
			Capped:         r.Capped,
			QuotaUsed:      int32(r.QuotaUsed), //nolint:gosec // G115: platform credits
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrRunNotFetchable
		}
		_, err = s.jobs.InsertTx(ctx, tx, jobs.ExtractRunArgs{RunID: runID}, nil)
		return err
	})
}

// FailRun implements command.RunStore.
func (s RunStore) FailRun(ctx context.Context, runID string, f domain.FetchFailure) error {
	id, err := toUUID(runID)
	if err != nil {
		return err
	}
	page := int32(f.FailedPage) //nolint:gosec // G115: a page number
	reason := f.Reason
	return db.New(s.pool).FailRun(ctx, db.FailRunParams{
		ID:          id,
		Partial:     f.Partial,
		FailedPage:  &page,
		ErrorReason: &reason,
		QuotaUsed:   int32(f.QuotaUsed), //nolint:gosec // G115: platform credits
	})
}

// SkipRun implements command.RunStore.
func (s RunStore) SkipRun(ctx context.Context, runID, reason string) error {
	id, err := toUUID(runID)
	if err != nil {
		return err
	}
	return db.New(s.pool).SkipRun(ctx, db.SkipRunParams{ID: id, ErrorReason: &reason})
}

// StartExtract implements command.RunStore.
func (s RunStore) StartExtract(ctx context.Context, runID string) (domain.ExtractTarget, error) {
	id, err := toUUID(runID)
	if err != nil {
		return domain.ExtractTarget{}, domain.ErrRunNotExtractable
	}
	r, err := db.New(s.pool).RunForExtract(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ExtractTarget{}, domain.ErrRunNotExtractable
	}
	if err != nil {
		return domain.ExtractTarget{}, err
	}
	return domain.ExtractTarget{
		RunID:        runID,
		OrgID:        uuidString(r.OrgID),
		QueryID:      uuidString(r.QueryID),
		Connector:    r.Connector,
		FetchedAt:    r.FetchedAt.Time,
		QueryDeleted: r.IsDeleted,
	}, nil
}

// CompleteRun implements command.RunStore.
func (s RunStore) CompleteRun(ctx context.Context, runID string, c domain.Completion) error {
	id, err := toUUID(runID)
	if err != nil {
		return domain.ErrRunNotExtractable
	}
	byType := c.NewByType
	if byType == nil {
		byType = map[string]int{}
	}
	raw, err := json.Marshal(byType)
	if err != nil {
		return fmt.Errorf("encode new observables by type: %w", err)
	}
	// The Run completes and its evaluate_run job is queued in one transaction (docs/design/run-pipeline.md §6).
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		n, err := db.New(tx).CompleteRun(ctx, db.CompleteRunParams{
			ID:                id,
			UniqueObservables: int32(min(c.UniqueObservables, 1<<31-1)), //nolint:gosec // G115: clamped
			NewByType:         raw,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrRunNotExtractable
		}
		_, err = s.jobs.InsertTx(ctx, tx, jobs.EvaluateRunArgs{RunID: runID}, nil)
		return err
	})
}

// FailExtract implements command.RunStore.
func (s RunStore) FailExtract(ctx context.Context, runID, reason string) error {
	id, err := toUUID(runID)
	if err != nil {
		return err
	}
	return db.New(s.pool).FailExtract(ctx, db.FailExtractParams{ID: id, ErrorReason: &reason})
}

// QueueManualRun implements command.ManualRuns: the Run and its fetch_run job in one transaction (ADR-0008).
func (s RunStore) QueueManualRun(
	ctx context.Context,
	q domain.Query,
	requestedBy, idempotencyKey string,
) (domain.Run, error) {
	oid, err := toUUID(q.OrgID)
	if err != nil {
		return domain.Run{}, err
	}
	qid, err := toUUID(q.ID)
	if err != nil {
		return domain.Run{}, domain.ErrNotFound
	}
	uid, err := toUUID(requestedBy)
	if err != nil {
		return domain.Run{}, err
	}
	var runID pgtype.UUID
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		dbq := db.New(tx)
		existing, err := dbq.RunByIdempotencyKey(
			ctx,
			db.RunByIdempotencyKeyParams{QueryID: qid, IdempotencyKey: &idempotencyKey},
		)
		if err == nil {
			runID = existing // a retried request: the Run it already started
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		runID, err = dbq.InsertManualRun(
			ctx,
			db.InsertManualRunParams{OrgID: oid, QueryID: qid, RequestedBy: uid, IdempotencyKey: &idempotencyKey},
		)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "runs_one_active_per_query" {
			return domain.ErrRunActive
		}
		if err != nil {
			return err
		}
		_, err = s.jobs.InsertTx(ctx, tx, jobs.FetchRunArgs{RunID: uuidString(runID)}, nil)
		return err
	})
	if err != nil {
		return domain.Run{}, err
	}
	row, err := db.New(s.pool).RunByID(ctx, db.RunByIDParams{OrgID: oid, ID: runID})
	if err != nil {
		return domain.Run{}, err
	}
	return runFrom(db.ListRunsRow(row))
}

// EvaluationFacts implements query.EvaluationStore.
func (s RunStore) EvaluationFacts(ctx context.Context, runID string, previous int) (domain.EvaluationFacts, error) {
	id, err := toUUID(runID)
	if err != nil {
		return domain.EvaluationFacts{}, domain.ErrNotFound
	}
	q := db.New(s.pool)
	r, err := q.RunForEvaluation(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.EvaluationFacts{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.EvaluationFacts{}, err
	}
	counts, err := q.PreviousResults(ctx, db.PreviousResultsParams{
		QueryID: r.QueryID,
		RunID:   r.ID,
		Before:  r.FinishedAt,
		MaxRuns: int32(previous), //nolint:gosec // G115: a small constant
	})
	if err != nil {
		return domain.EvaluationFacts{}, err
	}
	prev := make([]int, len(counts))
	for i, c := range counts {
		prev[i] = int(c)
	}
	return domain.EvaluationFacts{
		RunID:        uuidString(r.ID),
		OrgID:        uuidString(r.OrgID),
		QueryID:      uuidString(r.QueryID),
		QueryName:    r.Name,
		TLP:          domain.TLP(r.Tlp),
		Confidence:   domain.Confidence(r.Confidence),
		Connector:    r.Connector,
		TrackedTypes: r.TrackedTypes,
		Complete:     r.Status == string(domain.RunSucceeded),
		Results:      int(r.Results),
		StartedAt:    r.StartedAt.Time,
		FinishedAt:   r.FinishedAt.Time,
		Previous:     prev,
	}, nil
}

// CompleteRuns implements query.CompleteRunCounter.
func (s RunStore) CompleteRuns(ctx context.Context, queryID string) (int, error) {
	id, err := toUUID(queryID)
	if err != nil {
		return 0, domain.ErrNotFound
	}
	n, err := db.New(s.pool).CountCompleteRuns(ctx, id)
	return int(n), err
}
