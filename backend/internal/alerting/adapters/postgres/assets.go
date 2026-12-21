package postgres

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/alerting/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/app/query"
	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// Assets is the alerting context's store of Assets: every change that can change matches (an Asset added, a type or
// value changed, Assets deleted, an upload that adds some) bumps the Organization's Asset generation and queues a
// rematch_assets job in the same transaction (ADR-0021); implements command.AssetStore, query.AssetReader and
// command.AssetGenerations.
type Assets struct {
	Store
	inserter jobs.TxInserter
}

var (
	_ command.AssetStore       = Assets{}
	_ command.AssetGenerations = Assets{}
	_ query.AssetReader        = Assets{}
)

// NewAssets returns Assets on pool, queueing jobs with inserter.
func NewAssets(pool *pgxpool.Pool, inserter jobs.TxInserter) Assets {
	return Assets{Store: New(pool), inserter: inserter}
}

// assetsChanged bumps the Organization's Asset generation and queues its rescan, in tx.
func (s Assets) assetsChanged(ctx context.Context, tx pgx.Tx, orgID string, oid pgtype.UUID) error {
	gen, err := db.New(tx).BumpAssetGeneration(ctx, oid)
	if err != nil {
		return fmt.Errorf("bump asset generation: %w", err)
	}
	if _, err := s.inserter.InsertTx(ctx, tx, jobs.RematchAssetsArgs{OrgID: orgID, Generation: gen}, nil); err != nil {
		return fmt.Errorf("queue rematch_assets: %w", err)
	}
	return nil
}

// inTx runs fn in a transaction.
func (s Assets) inTx(ctx context.Context, fn func(tx pgx.Tx, q *db.Queries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(tx, db.New(tx)) })
}

// assetRow is the shape every Asset query returns.
type assetRow struct {
	ID           pgtype.UUID
	Type         string
	Value        string
	Organization string
	Description  string
	Labels       []string
	Silenced     bool
	CreatedBy    pgtype.UUID
	CreatedAt    pgtype.Timestamptz
	UpdatedBy    pgtype.UUID
	UpdatedAt    pgtype.Timestamptz
}

// asset returns the row as an Asset; Start and End are not read back (they follow from the value).
func (r assetRow) asset(orgID string) domain.Asset {
	labels := r.Labels
	if labels == nil {
		labels = []string{}
	}
	return domain.Asset{
		ID:           uuidString(r.ID),
		OrgID:        orgID,
		Type:         domain.AssetType(r.Type),
		Value:        r.Value,
		Organization: r.Organization,
		Description:  r.Description,
		Labels:       labels,
		Silenced:     r.Silenced,
		CreatedBy:    uuidString(r.CreatedBy),
		CreatedAt:    r.CreatedAt.Time,
		UpdatedBy:    uuidString(r.UpdatedBy),
		UpdatedAt:    r.UpdatedAt.Time,
	}
}

// ListAssets implements query.AssetReader.
func (s Store) ListAssets(ctx context.Context, orgID string, f domain.AssetFilter) (domain.AssetPage, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return domain.AssetPage{}, err
	}
	types, searchIP := assetTypes(f.Types), searchAddr(f.Search)
	q := s.q()
	rows, err := q.ListAssets(ctx, listParams(oid, f, (f.Page-1)*f.PageSize, f.PageSize))
	if err != nil {
		return domain.AssetPage{}, err
	}
	total, err := q.CountAssets(ctx, db.CountAssetsParams{
		OrgID:         oid,
		Types:         types,
		Organizations: nonNil(f.Organizations),
		Labels:        nonNil(f.Labels),
		Silenced:      f.Silenced,
		Search:        f.Search,
		SearchIp:      searchIP,
	})
	if err != nil {
		return domain.AssetPage{}, err
	}
	facets, err := q.AssetFacetCounts(ctx, oid)
	if err != nil {
		return domain.AssetPage{}, err
	}
	page := domain.AssetPage{
		Items:         make([]domain.Asset, len(rows)),
		Total:         int(total),
		Types:         []domain.AssetFacet{},
		Organizations: []domain.AssetFacet{},
		Labels:        []domain.AssetFacet{},
		Silenced:      []domain.AssetFacet{},
	}
	for i, r := range rows {
		page.Items[i] = assetRow(r).asset(orgID)
	}
	for _, fc := range facets {
		v := domain.AssetFacet{Value: fc.Value, Count: int(fc.N)}
		switch fc.Facet {
		case "type":
			page.Types = append(page.Types, v)
		case "organization":
			page.Organizations = append(page.Organizations, v)
		case "label":
			page.Labels = append(page.Labels, v)
		case "silenced":
			page.Silenced = append(page.Silenced, v)
		}
	}
	for _, fs := range [][]domain.AssetFacet{page.Types, page.Organizations, page.Labels, page.Silenced} {
		slices.SortFunc(fs, func(a, b domain.AssetFacet) int {
			return cmp.Or(
				cmp.Compare(strings.ToLower(a.Value), strings.ToLower(b.Value)),
				cmp.Compare(a.Value, b.Value),
			)
		})
	}
	return page, nil
}

// Asset implements command.AssetStore.
func (s Store) Asset(ctx context.Context, orgID, id string) (domain.Asset, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return domain.Asset{}, err
	}
	aid, err := toUUID(id)
	if err != nil {
		return domain.Asset{}, domain.ErrNotFound
	}
	r, err := s.q().AssetByID(ctx, db.AssetByIDParams{OrgID: oid, ID: aid})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Asset{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Asset{}, err
	}
	return assetRow(r).asset(orgID), nil
}

// AssetsByIDs implements query.MatchedAssetReader; ids that are not the Organization's Assets (any more) are left
// out.
func (s Store) AssetsByIDs(ctx context.Context, orgID string, ids []string) ([]domain.Asset, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	uids := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		u, err := toUUID(id)
		if err != nil {
			return nil, err
		}
		uids = append(uids, u)
	}
	rows, err := s.q().AssetsByIDs(ctx, db.AssetsByIDsParams{OrgID: oid, Ids: uids})
	if err != nil {
		return nil, fmt.Errorf("assets by id: %w", err)
	}
	out := make([]domain.Asset, len(rows))
	for i, r := range rows {
		out[i] = assetRow(r).asset(orgID)
	}
	return out, nil
}

// CreateAsset implements command.AssetStore.
func (s Assets) CreateAsset(ctx context.Context, a domain.Asset, userID string) (domain.Asset, error) {
	oid, err := toUUID(a.OrgID)
	if err != nil {
		return domain.Asset{}, err
	}
	uid, err := toUUID(userID)
	if err != nil {
		return domain.Asset{}, err
	}
	start, end := addrs(a)
	var r db.CreateAssetRow
	err = s.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		r, err = q.CreateAsset(ctx, db.CreateAssetParams{
			OrgID:        oid,
			Type:         string(a.Type),
			Value:        a.Value,
			RangeStart:   start,
			RangeEnd:     end,
			Organization: a.Organization,
			Description:  a.Description,
			Labels:       nonNil(a.Labels),
			Silenced:     a.Silenced,
			UserID:       uid,
		})
		if err != nil {
			return err
		}
		return s.assetsChanged(ctx, tx, a.OrgID, oid)
	})
	if isAssetTaken(err) {
		return domain.Asset{}, domain.ErrAssetExists
	}
	if err != nil {
		return domain.Asset{}, err
	}
	return assetRow(r).asset(a.OrgID), nil
}

// UpdateAsset implements command.AssetStore; only a changed type or value bumps the generation.
func (s Assets) UpdateAsset(ctx context.Context, a domain.Asset, userID string) (domain.Asset, error) {
	oid, err := toUUID(a.OrgID)
	if err != nil {
		return domain.Asset{}, err
	}
	aid, err := toUUID(a.ID)
	if err != nil {
		return domain.Asset{}, domain.ErrNotFound
	}
	uid, err := toUUID(userID)
	if err != nil {
		return domain.Asset{}, err
	}
	start, end := addrs(a)
	var r db.UpdateAssetRow
	err = s.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		r, err = q.UpdateAsset(ctx, db.UpdateAssetParams{
			Type:         string(a.Type),
			Value:        a.Value,
			RangeStart:   start,
			RangeEnd:     end,
			Organization: a.Organization,
			Description:  a.Description,
			Labels:       nonNil(a.Labels),
			Silenced:     a.Silenced,
			UserID:       uid,
			OrgID:        oid,
			ID:           aid,
		})
		if err != nil || !r.ValueChanged {
			return err
		}
		return s.assetsChanged(ctx, tx, a.OrgID, oid)
	})
	switch {
	case isAssetTaken(err):
		return domain.Asset{}, domain.ErrAssetExists
	case errors.Is(err, pgx.ErrNoRows):
		return domain.Asset{}, domain.ErrNotFound
	case err != nil:
		return domain.Asset{}, err
	}
	return assetRow{
		ID: r.ID, Type: r.Type, Value: r.Value, Organization: r.Organization, Description: r.Description,
		Labels: r.Labels, Silenced: r.Silenced, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
		UpdatedBy: r.UpdatedBy, UpdatedAt: r.UpdatedAt,
	}.asset(a.OrgID), nil
}

// DeleteAssets implements command.AssetStore.
func (s Assets) DeleteAssets(ctx context.Context, orgID string, ids []string) (int, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return 0, err
	}
	var n int64
	err = s.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		n, err = q.DeleteAssets(ctx, db.DeleteAssetsParams{OrgID: oid, Ids: toUUIDs(ids)})
		if err != nil || n == 0 {
			return err
		}
		return s.assetsChanged(ctx, tx, orgID, oid)
	})
	return int(n), err
}

// SilenceAssets implements command.AssetStore.
func (s Store) SilenceAssets(
	ctx context.Context,
	orgID, userID string,
	ids []string,
	silenced bool,
) (int, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return 0, err
	}
	uid, err := toUUID(userID)
	if err != nil {
		return 0, err
	}
	n, err := s.q().SilenceAssets(ctx, db.SilenceAssetsParams{
		Silenced: silenced,
		UserID:   uid,
		OrgID:    oid,
		Ids:      toUUIDs(ids),
	})
	return int(n), err
}

// listParams are the ListAssets parameters for a filter and one window of rows.
func listParams(oid pgtype.UUID, f domain.AssetFilter, off, limit int) db.ListAssetsParams {
	return db.ListAssetsParams{
		OrgID:         oid,
		Types:         assetTypes(f.Types),
		Organizations: nonNil(f.Organizations),
		Labels:        nonNil(f.Labels),
		Silenced:      f.Silenced,
		Search:        f.Search,
		SearchIp:      searchAddr(f.Search),
		Sort:          f.Sort,
		Off:           int32(off),   //nolint:gosec // G115: at most the Organization's Assets
		Lim:           int32(limit), //nolint:gosec // G115: at most exportBatch
	}
}

func assetTypes(in []domain.AssetType) []string {
	out := make([]string, len(in))
	for i, t := range in {
		out[i] = string(t)
	}
	return out
}

// searchAddr is the search as an IP (to find the ranges covering it), or nil.
func searchAddr(search string) *netip.Addr {
	if ip, ok := domain.ParseSearchIP(search); ok {
		return &ip
	}
	return nil
}

// exportBatch is how many Assets an export reads at a time, so a large export is never held in memory.
const exportBatch = 5000

// ExportAssets implements query.AssetReader: every Asset the filter finds, in its sort order, a batch at a time.
func (s Store) ExportAssets(
	ctx context.Context,
	orgID string,
	f domain.AssetFilter,
	each func(domain.Asset) error,
) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	for off := 0; ; off += exportBatch {
		rows, err := s.q().ListAssets(ctx, listParams(oid, f, off, exportBatch))
		if err != nil {
			return fmt.Errorf("export assets: %w", err)
		}
		for _, r := range rows {
			if err := each(assetRow(r).asset(orgID)); err != nil {
				return err
			}
		}
		if len(rows) < exportBatch {
			return nil
		}
	}
}

// importBatch is how many Assets one upsert statement writes.
const importBatch = 2000

// upsertRow is one Asset in the JSON batch of UpsertAssets.
type upsertRow struct {
	Type         string   `json:"type"`
	Value        string   `json:"value"`
	RangeStart   *string  `json:"range_start"`
	RangeEnd     *string  `json:"range_end"`
	Organization string   `json:"organization"`
	Description  string   `json:"description"`
	Labels       []string `json:"labels"`
	Silenced     bool     `json:"silenced"`
}

// ImportAssets implements command.AssetStore: adds or updates the Assets, all in one transaction. Only added Assets
// bump the generation: an upload never changes a type or value (those are what it matches existing Assets on).
func (s Assets) ImportAssets(
	ctx context.Context,
	orgID, userID string,
	assets []domain.Asset,
) (domain.AssetImportResult, error) {
	var res domain.AssetImportResult
	oid, err := toUUID(orgID)
	if err != nil {
		return res, err
	}
	uid, err := toUUID(userID)
	if err != nil {
		return res, err
	}
	err = s.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		for batch := range slices.Chunk(assets, importBatch) {
			rows := make([]upsertRow, len(batch))
			for i, a := range batch {
				rows[i] = upsertRow{
					Type: string(a.Type), Value: a.Value, Organization: a.Organization,
					Description: a.Description, Labels: nonNil(a.Labels), Silenced: a.Silenced,
				}
				if a.Start.IsValid() {
					start, end := a.Start.String(), a.End.String()
					rows[i].RangeStart, rows[i].RangeEnd = &start, &end
				}
			}
			payload, err := json.Marshal(rows)
			if err != nil {
				return fmt.Errorf("encode asset batch: %w", err)
			}
			changed, err := q.UpsertAssets(ctx, db.UpsertAssetsParams{OrgID: oid, UserID: uid, Rows: payload})
			if err != nil {
				return fmt.Errorf("upsert assets: %w", err)
			}
			for _, created := range changed {
				if created {
					res.Created++
				} else {
					res.Updated++
				}
			}
		}
		if res.Created == 0 {
			return nil
		}
		return s.assetsChanged(ctx, tx, orgID, oid)
	})
	if err != nil {
		return domain.AssetImportResult{}, fmt.Errorf("import assets: %w", err)
	}
	res.Unchanged = len(assets) - res.Created - res.Updated
	return res, nil
}

// addrs returns the addresses an IP or IP range covers, nil for a domain.
func addrs(a domain.Asset) (start, end *netip.Addr) {
	if !a.Start.IsValid() {
		return nil, nil
	}
	return &a.Start, &a.End
}

// toUUIDs keeps the ids that are UUIDs: others cannot name an Asset, so they are skipped like unknown ones.
func toUUIDs(ids []string) []pgtype.UUID {
	out := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		if u, err := toUUID(id); err == nil {
			out = append(out, u)
		}
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func isAssetTaken(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "assets_org_type_value_key"
}

// AssetGeneration implements command.AssetGenerations.
func (s Assets) AssetGeneration(ctx context.Context, orgID string) (generation, matched int64, err error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return 0, 0, err
	}
	r, err := s.q().AssetGeneration(ctx, oid)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	return r.Generation, r.MatchedGeneration, nil
}

// MatchableAssets implements command.AssetGenerations: the generation and the Assets from one snapshot.
func (s Assets) MatchableAssets(ctx context.Context, orgID string) (int64, []domain.Asset, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return 0, nil, err
	}
	var (
		gen    int64
		assets []domain.Asset
	)
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error {
			q := db.New(tx)
			g, err := q.AssetGeneration(ctx, oid)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			gen = g.Generation
			rows, err := q.MatchableAssets(ctx, oid)
			if err != nil {
				return err
			}
			assets = make([]domain.Asset, len(rows))
			for i, r := range rows {
				assets[i] = domain.Asset{
					ID: uuidString(r.ID), OrgID: orgID, Type: domain.AssetType(r.Type), Value: r.Value,
				}
				if r.RangeStart != nil && r.RangeEnd != nil {
					assets[i].Start, assets[i].End = *r.RangeStart, *r.RangeEnd
				}
			}
			return nil
		})
	if err != nil {
		return 0, nil, fmt.Errorf("read assets for matching: %w", err)
	}
	return gen, assets, nil
}

// SetMatchedGeneration implements command.AssetGenerations.
func (s Assets) SetMatchedGeneration(ctx context.Context, orgID string, generation int64) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	return s.q().SetMatchedGeneration(ctx, db.SetMatchedGenerationParams{OrgID: oid, Generation: generation})
}

// AlertableAssets implements command.AlertableAssets.
func (s Store) AlertableAssets(ctx context.Context, orgID string, before time.Time) ([]domain.Asset, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().AlertableAssets(ctx, db.AlertableAssetsParams{
		OrgID:  oid,
		Before: pgtype.Timestamptz{Time: before, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("read assets for asset hit: %w", err)
	}
	out := make([]domain.Asset, len(rows))
	for i, r := range rows {
		out[i] = domain.Asset{
			ID: uuidString(r.ID), OrgID: orgID, Type: domain.AssetType(r.Type), Value: r.Value,
			Organization: r.Organization,
		}
		if r.RangeStart != nil && r.RangeEnd != nil {
			out[i].Start, out[i].End = *r.RangeStart, *r.RangeEnd
		}
	}
	return out, nil
}

// CountOrgAssets returns how many Assets the Organization has.
func (s Store) CountOrgAssets(ctx context.Context, orgID string) (int, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return 0, err
	}
	n, err := s.q().CountOrgAssets(ctx, oid)
	if err != nil {
		return 0, fmt.Errorf("count assets: %w", err)
	}
	return int(n), nil
}
