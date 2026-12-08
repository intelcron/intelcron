package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/intelcron/intelcron/internal/monitoring/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/monitoring/app/query"
	"github.com/intelcron/intelcron/internal/monitoring/domain"
)

var (
	_ command.ViewStore = Store{}
	_ query.ViewReader  = Store{}
)

// UsableQueries implements command.ViewStore.
func (s Store) UsableQueries(ctx context.Context, orgID string, ids []string) ([]string, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	qids := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		if u, err := toUUID(id); err == nil {
			qids = append(qids, u)
		}
	}
	rows, err := s.q().UsableQueries(ctx, db.UsableQueriesParams{OrgID: oid, Ids: qids})
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = uuidString(r)
	}
	return out, nil
}

// CreateUnifiedView implements command.ViewStore: the view and its members in one transaction.
func (s Store) CreateUnifiedView(ctx context.Context, orgID, authorID string, v domain.NewUnifiedView) (string, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return "", err
	}
	aid, err := toUUID(authorID)
	if err != nil {
		return "", err
	}
	var folder pgtype.UUID
	if v.FolderID != "" {
		if folder, err = toUUID(v.FolderID); err != nil {
			return "", domain.InvalidFieldError{Field: "/folderId", Reason: "No such Folder."}
		}
	}
	members := make([]pgtype.UUID, 0, len(v.QueryIDs))
	for _, id := range v.QueryIDs {
		u, err := toUUID(id)
		if err != nil {
			return "", domain.InvalidFieldError{
				Field:  "/queryIds",
				Reason: "Some of these Queries do not exist (anymore).",
			}
		}
		members = append(members, u)
	}
	var id string
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		row, err := q.CreateUnifiedView(
			ctx,
			db.CreateUnifiedViewParams{
				OrgID: oid, Name: v.Name, Description: v.Description, FolderID: folder, AuthorID: aid,
			},
		)
		if err != nil {
			return err
		}
		id = uuidString(row.ID)
		return q.AddViewMembers(ctx, db.AddViewMembersParams{ViewID: row.ID, AddedBy: aid, QueryIds: members})
	})
	return id, err
}

// UnifiedView implements query.ViewReader.
func (s Store) UnifiedView(ctx context.Context, orgID, id string) (domain.UnifiedView, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return domain.UnifiedView{}, err
	}
	vid, err := toUUID(id)
	if err != nil {
		return domain.UnifiedView{}, domain.ErrNotFound
	}
	row, err := s.q().UnifiedViewByID(ctx, db.UnifiedViewByIDParams{OrgID: oid, ID: vid})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.UnifiedView{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.UnifiedView{}, err
	}
	out := []domain.UnifiedView{toView(row)}
	if err := s.withMembers(ctx, out); err != nil {
		return domain.UnifiedView{}, err
	}
	return out[0], nil
}

// ListUnifiedViews implements query.ViewReader.
func (s Store) ListUnifiedViews(
	ctx context.Context,
	orgID string,
	f query.ViewFilter,
) ([]domain.UnifiedView, int, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, 0, err
	}
	authors, err := uuids(f.Authors, "/author")
	if err != nil {
		return nil, 0, err
	}
	q := s.q()
	rows, err := q.ListUnifiedViews(ctx, db.ListUnifiedViewsParams{
		OrgID:      oid,
		Authors:    authors,
		Connectors: nonNil(f.Connectors),
		Search:     f.Search,
		Lim:        int32(f.PageSize),                //nolint:gosec // G115: bounded by query.MaxPageSize
		Off:        int32((f.Page - 1) * f.PageSize), //nolint:gosec // G115: bounded by the page checks
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := q.CountUnifiedViews(
		ctx,
		db.CountUnifiedViewsParams{OrgID: oid, Authors: authors, Connectors: nonNil(f.Connectors), Search: f.Search},
	)
	if err != nil {
		return nil, 0, err
	}
	out := make([]domain.UnifiedView, len(rows))
	for i, r := range rows {
		out[i] = toView(r)
	}
	if err := s.withMembers(ctx, out); err != nil {
		return nil, 0, err
	}
	return out, int(total), nil
}

// ViewFacetCounts implements query.ViewReader.
func (s Store) ViewFacetCounts(ctx context.Context, orgID string) (map[string]map[string]int, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().UnifiedViewFacets(ctx, oid)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]int{"connector": {}, "author": {}}
	for _, r := range rows {
		out[r.Facet][r.Value] = int(r.N)
	}
	return out, nil
}

// ViewRefs implements query.ViewReader.
func (s Store) ViewRefs(ctx context.Context, orgID string) ([]query.ViewRef, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().ViewTree(ctx, oid)
	if err != nil {
		return nil, err
	}
	out := make([]query.ViewRef, len(rows))
	for i, r := range rows {
		out[i] = query.ViewRef{ID: uuidString(r.ID), Name: r.Name, FolderID: uuidString(r.FolderID)}
	}
	return out, nil
}

// withMembers fills in the member Queries of these views (one query for all of them).
func (s Store) withMembers(ctx context.Context, views []domain.UnifiedView) error {
	if len(views) == 0 {
		return nil
	}
	ids := make([]pgtype.UUID, 0, len(views))
	at := map[string]int{}
	for i, v := range views {
		id, err := toUUID(v.ID)
		if err != nil {
			return err
		}
		ids = append(ids, id)
		at[v.ID] = i
		views[i].Members = []domain.ViewMember{}
	}
	rows, err := s.q().ViewMembers(ctx, ids)
	if err != nil {
		return err
	}
	for _, r := range rows {
		i := at[uuidString(r.ViewID)]
		views[i].Members = append(views[i].Members, domain.ViewMember{
			QueryID: uuidString(r.ID), Name: r.Name, Connector: r.Connector, Status: domain.Status(r.Status),
			TrackedTypes: nonNil(r.TrackedTypes), AddedAt: r.AddedAt.Time,
		})
	}
	return nil
}

func toView(r db.UnifiedView) domain.UnifiedView {
	return domain.UnifiedView{
		ID: uuidString(r.ID), OrgID: uuidString(r.OrgID), Name: r.Name, Description: r.Description,
		FolderID: uuidString(r.FolderID),
		AuthorID: uuidString(r.AuthorID), CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
}

// UpdateUnifiedView implements command.ViewEditor: domain.ErrVersionMismatch when the view changed meanwhile.
func (s Store) UpdateUnifiedView(ctx context.Context, v domain.UnifiedView, version string) error {
	oid, err := toUUID(v.OrgID)
	if err != nil {
		return err
	}
	vid, err := toUUID(v.ID)
	if err != nil {
		return domain.ErrNotFound
	}
	micros, err := strconv.ParseInt(version, 10, 64)
	if err != nil {
		return domain.ErrVersionMismatch
	}
	var folder pgtype.UUID
	if v.FolderID != "" {
		if folder, err = toUUID(v.FolderID); err != nil {
			return domain.InvalidFieldError{Field: "/folderId", Reason: "No such Folder."}
		}
	}
	_, err = s.q().UpdateUnifiedView(ctx, db.UpdateUnifiedViewParams{
		OrgID: oid, ID: vid, Name: v.Name, Description: v.Description, FolderID: folder,
		Version: pgtype.Timestamptz{Time: time.UnixMicro(micros), Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrVersionMismatch
	}
	return err
}

// AddViewMembers implements command.ViewEditor: under the view's lock, so the 50 limit holds; members it already
// has are left as they are.
func (s Store) AddViewMembers(ctx context.Context, orgID, id, by string, queryIDs []string) error {
	return s.changeMembers(ctx, orgID, id, func(q *db.Queries, vid pgtype.UUID, members int) error {
		uid, err := toUUID(by)
		if err != nil {
			return err
		}
		ids := make([]pgtype.UUID, 0, len(queryIDs))
		for _, qid := range queryIDs {
			u, err := toUUID(qid)
			if err != nil {
				return domain.InvalidFieldError{
					Field:  "/queryIds",
					Reason: "Some of these Queries do not exist (anymore).",
				}
			}
			ids = append(ids, u)
		}
		if members+len(ids) > domain.MaxViewMembers {
			return domain.InvalidFieldError{
				Field:  "/queryIds",
				Reason: fmt.Sprintf("A Unified view has at most %d Queries.", domain.MaxViewMembers),
			}
		}
		_, err = q.AddNewViewMembers(ctx, db.AddNewViewMembersParams{ViewID: vid, AddedBy: uid, QueryIds: ids})
		return err
	})
}

// RemoveViewMember implements command.ViewEditor: under the view's lock, so it never goes below 2 members;
// domain.ErrNotFound when the Query is not a member.
func (s Store) RemoveViewMember(ctx context.Context, orgID, id, queryID string) error {
	return s.changeMembers(ctx, orgID, id, func(q *db.Queries, vid pgtype.UUID, members int) error {
		qid, err := toUUID(queryID)
		if err != nil {
			return domain.ErrNotFound
		}
		if members <= domain.MinViewMembers {
			return domain.ErrTooFewMembers
		}
		n, err := q.RemoveViewMember(ctx, db.RemoveViewMemberParams{ViewID: vid, QueryID: qid})
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
}

// changeMembers runs change in a transaction holding the view's row lock, with its current number of members, then
// counts the change as a new version of the view.
func (s Store) changeMembers(
	ctx context.Context,
	orgID, id string,
	change func(q *db.Queries, vid pgtype.UUID, members int) error,
) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	vid, err := toUUID(id)
	if err != nil {
		return domain.ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		_, err := q.LockUnifiedView(ctx, db.LockUnifiedViewParams{OrgID: oid, ID: vid})
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		members, err := q.CountViewMembers(ctx, vid)
		if err != nil {
			return err
		}
		if err := change(q, vid, int(members)); err != nil {
			return err
		}
		return q.TouchUnifiedView(ctx, vid)
	})
}

// DeleteUnifiedView implements command.ViewEditor: the view and its members; domain.ErrNotFound when there is none.
func (s Store) DeleteUnifiedView(ctx context.Context, orgID, id string) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	vid, err := toUUID(id)
	if err != nil {
		return domain.ErrNotFound
	}
	n, err := s.q().DeleteUnifiedView(ctx, db.DeleteUnifiedViewParams{OrgID: oid, ID: vid})
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

var _ command.ViewEditor = Store{}
