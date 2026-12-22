package postgres

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/monitoring/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/monitoring/app/query"
	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// Store implements the monitoring use cases' persistence on PostgreSQL. sqlc types never leave this package.
type Store struct{ pool *pgxpool.Pool }

var (
	_ command.Store = Store{}
	_ query.Store   = Store{}
)

// New returns a Store on pool.
func New(pool *pgxpool.Pool) Store { return Store{pool: pool} }

func (s Store) q() *db.Queries { return db.New(s.pool) }

// CreateQuery implements command.Store.
func (s Store) CreateQuery(ctx context.Context, q domain.Query) (domain.Query, error) {
	oid, err := toUUID(q.OrgID)
	if err != nil {
		return domain.Query{}, err
	}
	aid, err := toUUID(q.AuthorID)
	if err != nil {
		return domain.Query{}, err
	}
	fid, err := optionalUUID(q.FolderID)
	if err != nil {
		return domain.Query{}, err
	}
	row, err := s.q().CreateQuery(ctx, db.CreateQueryParams{
		OrgID:        oid,
		AuthorID:     aid,
		Name:         q.Name,
		Description:  q.Description,
		Connector:    q.Connector,
		QueryString:  q.QueryString,
		ScheduleKind: string(q.Schedule.Kind),
		Schedule:     q.Schedule.Value,
		TrackedTypes: q.TrackedTypes,
		Labels:       q.Labels,
		FolderID:     fid,
		Status:       string(q.Status),
		MaxResults:   int32(q.MaxResults), //nolint:gosec // G115: checked 1..100,000
		Confidence:   string(q.Confidence),
		Tlp:          string(q.TLP),
	})
	if err != nil {
		return domain.Query{}, err
	}
	q.ID, q.CreatedAt, q.UpdatedAt = uuidString(row.ID), row.CreatedAt.Time, row.UpdatedAt.Time
	return q, nil
}

// Query implements query.Store.
func (s Store) Query(ctx context.Context, orgID, id string) (domain.Query, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return domain.Query{}, err
	}
	qid, err := toUUID(id)
	if err != nil {
		return domain.Query{}, domain.ErrNotFound
	}
	row, err := s.q().QueryByID(ctx, db.QueryByIDParams{OrgID: oid, ID: qid})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Query{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Query{}, err
	}
	out := []domain.Query{toQuery(row)}
	if err := withLastRuns(ctx, s.q(), out); err != nil {
		return domain.Query{}, err
	}
	return out[0], nil
}

// withLastRuns fills in when each Query's last Run ended (one query for all of them).
func withLastRuns(ctx context.Context, q *db.Queries, queries []domain.Query) error {
	if len(queries) == 0 {
		return nil
	}
	ids := make([]pgtype.UUID, 0, len(queries))
	for _, query := range queries {
		id, err := toUUID(query.ID)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	rows, err := q.LastRunTimes(ctx, ids)
	if err != nil {
		return err
	}
	last := make(map[string]*time.Time, len(rows))
	for _, r := range rows {
		last[uuidString(r.QueryID)] = optionalTime(r.LastRunAt)
	}
	for i := range queries {
		queries[i].LastRunAt = last[queries[i].ID]
	}
	return nil
}

// ListQueries implements query.Store.
func (s Store) ListQueries(ctx context.Context, orgID string, f query.Filter) ([]domain.Query, int, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, 0, err
	}
	authors, err := uuids(f.Authors, "/author")
	if err != nil {
		return nil, 0, err
	}
	folders, err := uuids(f.Folders, "/folder")
	if err != nil {
		return nil, 0, err
	}
	q := s.q()
	rows, err := q.ListQueries(ctx, db.ListQueriesParams{
		OrgID:      oid,
		Connectors: nonNil(f.Connectors),
		Authors:    authors,
		Labels:     nonNil(f.Labels),
		Statuses:   nonNil(f.Statuses),
		Folders:    folders,
		Search:     f.Search,
		Sort:       f.Sort,
		Lim:        int32(f.PageSize),                //nolint:gosec // G115: bounded by query.MaxPageSize
		Off:        int32((f.Page - 1) * f.PageSize), //nolint:gosec // G115: bounded by the page checks
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := q.CountQueries(ctx, db.CountQueriesParams{
		OrgID:      oid,
		Connectors: nonNil(f.Connectors),
		Authors:    authors,
		Labels:     nonNil(f.Labels),
		Statuses:   nonNil(f.Statuses),
		Folders:    folders,
		Search:     f.Search,
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]domain.Query, len(rows))
	for i, r := range rows {
		out[i] = toQuery(db.QueryByIDRow(r))
	}
	if err := withLastRuns(ctx, q, out); err != nil {
		return nil, 0, err
	}
	return out, int(total), nil
}

// FacetCounts implements query.Store: facet → value → number of Queries.
func (s Store) FacetCounts(ctx context.Context, orgID string) (map[string]map[string]int, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().QueryFacetCounts(ctx, oid)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]int{"connector": {}, "status": {}, "author": {}, "label": {}}
	for _, r := range rows {
		out[r.Facet][r.Value] = int(r.N)
	}
	return out, nil
}

// QueryRefs implements query.Store.
func (s Store) QueryRefs(ctx context.Context, orgID string) ([]query.QueryRef, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().QueryTree(ctx, oid)
	if err != nil {
		return nil, err
	}
	out := make([]query.QueryRef, len(rows))
	for i, r := range rows {
		out[i] = query.QueryRef{
			ID:           uuidString(r.ID),
			Name:         r.Name,
			Connector:    r.Connector,
			FolderID:     uuidString(r.FolderID),
			Status:       domain.Status(r.Status),
			Labels:       nonNil(r.Labels),
			AuthorID:     uuidString(r.AuthorID),
			Confidence:   domain.Confidence(r.Confidence),
			TLP:          domain.TLP(r.Tlp),
			TrackedTypes: nonNil(r.TrackedTypes),
		}
	}
	return out, nil
}

// Folders implements query.Store.
func (s Store) Folders(ctx context.Context, orgID string) ([]domain.Folder, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().ListFolders(ctx, oid)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Folder, len(rows))
	for i, r := range rows {
		out[i] = domain.Folder{
			ID:        uuidString(r.ID),
			OrgID:     orgID,
			ParentID:  uuidString(r.ParentID),
			Name:      r.Name,
			CreatedAt: r.CreatedAt.Time,
		}
	}
	return out, nil
}

// FolderExists implements command.Store.
func (s Store) FolderExists(ctx context.Context, orgID, id string) (bool, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return false, err
	}
	fid, err := toUUID(id)
	if err != nil {
		return false, nil //nolint:nilerr // an id that is not a UUID is simply no Folder
	}
	return s.q().FolderExists(ctx, db.FolderExistsParams{OrgID: oid, ID: fid})
}

// CreateFolder implements command.Store.
func (s Store) CreateFolder(ctx context.Context, f domain.Folder, createdBy string) (domain.Folder, error) {
	oid, err := toUUID(f.OrgID)
	if err != nil {
		return domain.Folder{}, err
	}
	pid, err := optionalUUID(f.ParentID)
	if err != nil {
		return domain.Folder{}, err
	}
	by, err := toUUID(createdBy)
	if err != nil {
		return domain.Folder{}, err
	}
	row, err := s.q().CreateFolder(ctx, db.CreateFolderParams{OrgID: oid, ParentID: pid, Name: f.Name, CreatedBy: by})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return domain.Folder{}, domain.ErrFolderNameTaken
	}
	if err != nil {
		return domain.Folder{}, err
	}
	f.ID, f.CreatedAt = uuidString(row.ID), row.CreatedAt.Time
	return f, nil
}

func toQuery(r db.QueryByIDRow) domain.Query {
	return domain.Query{
		ID:           uuidString(r.ID),
		OrgID:        uuidString(r.OrgID),
		AuthorID:     uuidString(r.AuthorID),
		Name:         r.Name,
		Description:  r.Description,
		Connector:    r.Connector,
		QueryString:  r.QueryString,
		Schedule:     domain.Schedule{Kind: domain.ScheduleKind(r.ScheduleKind), Value: r.Schedule},
		TrackedTypes: r.TrackedTypes,
		Labels:       r.Labels,
		FolderID:     uuidString(r.FolderID),
		Status:       domain.Status(r.Status),
		CreatedAt:    r.CreatedAt.Time,
		UpdatedAt:    r.UpdatedAt.Time,
		NextRunAt:    optionalTime(r.NextRunAt),
		MaxResults:   int(r.MaxResults),
		Confidence:   domain.Confidence(r.Confidence),
		TLP:          domain.TLP(r.Tlp),
	}
}

func optionalTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func uuids(ids []string, field string) ([]pgtype.UUID, error) {
	out := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		u, err := toUUID(id)
		if err != nil {
			return nil, domain.InvalidFieldError{Field: field, Reason: fmt.Sprintf("%q is not an id.", id)}
		}
		out = append(out, u)
	}
	return out, nil
}

func optionalUUID(s string) (pgtype.UUID, error) {
	if s == "" {
		return pgtype.UUID{}, nil
	}
	return toUUID(s)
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

// ListRuns implements query.RunsStore.
func (s Store) ListRuns(ctx context.Context, orgID, queryID string, limit, offset int) ([]domain.Run, int, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, 0, err
	}
	qid, err := toUUID(queryID)
	if err != nil {
		return nil, 0, domain.ErrNotFound
	}
	q := s.q()
	rows, err := q.ListRuns(ctx, db.ListRunsParams{
		OrgID:   oid,
		QueryID: qid,
		Limit:   int32(limit),  //nolint:gosec // G115: bounded page size
		Offset:  int32(offset), //nolint:gosec // G115: bounded page size
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := q.CountRuns(ctx, db.CountRunsParams{OrgID: oid, QueryID: qid})
	if err != nil {
		return nil, 0, err
	}
	out := make([]domain.Run, len(rows))
	for i, r := range rows {
		if out[i], err = runFrom(r); err != nil {
			return nil, 0, err
		}
	}
	return out, int(total), nil
}

// UpdateQuery implements command.QueryEditor.
func (s Store) UpdateQuery(ctx context.Context, q domain.Query, version string) (domain.Query, error) {
	micros, err := strconv.ParseInt(version, 10, 64)
	if err != nil {
		return domain.Query{}, domain.ErrVersionMismatch
	}
	oid, err := toUUID(q.OrgID)
	if err != nil {
		return domain.Query{}, err
	}
	qid, err := toUUID(q.ID)
	if err != nil {
		return domain.Query{}, domain.ErrNotFound
	}
	fid, err := optionalUUID(q.FolderID)
	if err != nil {
		return domain.Query{}, domain.InvalidFieldError{Field: "/folderId", Reason: "No such Folder."}
	}
	var next pgtype.Timestamptz
	if q.NextRunAt != nil {
		next = pgtype.Timestamptz{Time: *q.NextRunAt, Valid: true}
	}
	updated, err := s.q().UpdateQuery(ctx, db.UpdateQueryParams{
		Name:         q.Name,
		Description:  q.Description,
		QueryString:  q.QueryString,
		ScheduleKind: string(q.Schedule.Kind),
		Schedule:     q.Schedule.Value,
		TrackedTypes: q.TrackedTypes,
		Labels:       q.Labels,
		FolderID:     fid,
		Status:       string(q.Status),
		MaxResults:   int32(q.MaxResults), //nolint:gosec // G115: checked 1..100,000
		NextRunAt:    next,
		OrgID:        oid,
		ID:           qid,
		Confidence:   string(q.Confidence),
		Tlp:          string(q.TLP),
		Version:      pgtype.Timestamptz{Time: time.UnixMicro(micros), Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Query{}, domain.ErrVersionMismatch
	}
	if err != nil {
		return domain.Query{}, err
	}
	q.UpdatedAt = updated.Time
	return q, nil
}

// runFrom maps a Run row (ListRuns and RunByID have the same columns).
func runFrom(r db.ListRunsRow) (domain.Run, error) {
	run := domain.Run{
		ID: uuidString(r.ID), ScheduledFor: r.ScheduledFor.Time, Status: domain.RunStatus(r.Status),
		StartedAt: optionalTime(r.StartedAt), FinishedAt: optionalTime(r.FinishedAt),
		PagesDone: int(r.PagesDone), Results: int(r.Results), Capped: r.Capped, Partial: r.Partial,
		QuotaUsed: int(r.QuotaUsed), UniqueObservables: int(r.UniqueObservables), NewObservables: int(r.NewObservables),
		Trigger: domain.RunTrigger(r.Trigger),
	}
	if len(r.NewByType) > 0 {
		if err := json.Unmarshal(r.NewByType, &run.NewByType); err != nil {
			return domain.Run{}, fmt.Errorf("decode new observables by type: %w", err)
		}
	}
	if r.TotalAvailable != nil {
		v := int(*r.TotalAvailable)
		run.TotalAvailable = &v
	}
	if r.FailedPage != nil {
		v := int(*r.FailedPage)
		run.FailedPage = &v
	}
	if r.ErrorReason != nil {
		run.ErrorReason = *r.ErrorReason
	}
	return run, nil
}

// DeletedQueryRefs implements query.DeletedStore.
func (s Store) DeletedQueryRefs(ctx context.Context, orgID string) ([]query.QueryRef, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().DeletedQueries(ctx, oid)
	if err != nil {
		return nil, err
	}
	out := make([]query.QueryRef, len(rows))
	for i, r := range rows {
		out[i] = query.QueryRef{
			ID:        uuidString(r.ID),
			Name:      r.Name,
			Connector: r.Connector,
			Status:    domain.Paused,
			Labels:    []string{},
		}
	}
	return out, nil
}

// QueryIsDeleted implements query.DeletedStore: false for an unknown Query.
func (s Store) QueryIsDeleted(ctx context.Context, id string) (bool, error) {
	qid, err := toUUID(id)
	if err != nil {
		return false, nil //nolint:nilerr // not a Query id, so not a deleted Query
	}
	deleted, err := s.q().QueryIsDeleted(ctx, qid)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return deleted, err
}

// QueryDeleter deletes Queries (a soft delete) and queues the removal of the Query from the Organization's Observable
// rows in the same transaction (ADR-0008 outbox); implements command.QueryDeleter.
type QueryDeleter struct {
	Store
	jobs jobs.TxInserter
}

var _ command.QueryDeleter = QueryDeleter{}

// NewQueryDeleter returns a QueryDeleter on pool.
func NewQueryDeleter(pool *pgxpool.Pool, inserter jobs.TxInserter) QueryDeleter {
	return QueryDeleter{Store: New(pool), jobs: inserter}
}

// DeleteQuery implements command.QueryDeleter: domain.ErrNotFound when there is no such (undeleted) Query.
func (d QueryDeleter) DeleteQuery(ctx context.Context, orgID, id, by string) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	qid, err := toUUID(id)
	if err != nil {
		return domain.ErrNotFound
	}
	uid, err := toUUID(by)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		if _, err := db.New(tx).
			DeleteQuery(ctx, db.DeleteQueryParams{OrgID: oid, ID: qid, DeletedBy: uid}); errors.Is(
			err,
			pgx.ErrNoRows,
		) {
			return domain.ErrNotFound
		} else if err != nil {
			return err
		}
		// A deleted Query leaves its Unified views (docs/PRODUCT.md: Unified view).
		if err := db.New(tx).RemoveQueryFromViews(ctx, qid); err != nil {
			return err
		}
		_, err := d.jobs.InsertTx(ctx, tx, jobs.RemoveDeletedQueryArgs{OrgID: orgID, QueryID: id}, nil)
		return err
	})
}
