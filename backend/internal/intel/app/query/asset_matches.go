package query

import (
	"context"

	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// AssetMatchScope is whose Observables an Assets tab lists: a Query's (Members nil), or a Unified view's members'.
type AssetMatchScope struct {
	QueryID string
	// Tracked are the Query's Tracked Observable types that can match an Asset (IP, domain, URL; ADR-0021).
	Tracked []domain.ObservableType
	Members []domain.ViewMember
}

// AssetMatchRow is one stored match: an Observable and the id of an Asset it matches.
type AssetMatchRow struct {
	Observable domain.Observable
	AssetID    string
}

// ObservableAssetMatchStore reads the matches of a scope's Observables (adapters/clickhouse: asset_matches,
// ADR-0021), without False positives, sorted by Observable (type, value), then Asset.
type ObservableAssetMatchStore interface {
	CountAssetMatches(ctx context.Context, orgID string, scope AssetMatchScope) (int, error)
	AssetMatchRows(
		ctx context.Context,
		orgID string,
		scope AssetMatchScope,
		limit, offset int,
		row func(AssetMatchRow) error,
	) error
}

// AssetDirectory reads Assets from the alerting context (ADR-0007), adapted in cmd/intelcron.
type AssetDirectory interface {
	// AssetsByIDs returns the Assets that still exist, by id.
	AssetsByIDs(ctx context.Context, orgID string, ids []string) (map[string]domain.MatchingAsset, error)
	// CountAssets returns how many Assets the Organization has.
	CountAssets(ctx context.Context, orgID string) (int, error)
}

// ObservableAssetMatch is one row of an Assets tab: an Observable and an Asset it matches.
type ObservableAssetMatch struct {
	Observable domain.Observable
	Asset      domain.MatchingAsset
}

// AssetMatchPage is one page of an Assets tab.
type AssetMatchPage struct {
	Items          []ObservableAssetMatch
	Page, PageSize int
	Total          int
	// Assets is how many Assets the Organization has (0: nothing to match against yet).
	Assets int
}

// AssetMatchExport is an Assets tab as CSV lines.
type AssetMatchExport struct {
	// Name is the Query's or Unified view's name, for the file name.
	Name string
	// Rows is how many lines were counted; Lines gives at most this many.
	Rows int
	read func(ctx context.Context, line func(ObservableAssetMatch) error) error
}

// Lines calls line for each row, in order; it stops at the first error.
func (e AssetMatchExport) Lines(ctx context.Context, line func(ObservableAssetMatch) error) error {
	if e.Rows == 0 || e.read == nil {
		return nil
	}
	return e.read(ctx, line)
}

// assetLookupBatch is how many Asset ids an export looks up in PostgreSQL at once.
const assetLookupBatch = 1000

// AssetMatches lists and exports the Assets a Query's or Unified view's Observables match (docs/PRODUCT.md: Asset):
// every type, without False positives, silenced Assets included. Everyone signed in may read and export them.
type AssetMatches struct {
	Queries   Queries
	Directory QueryDirectory
	Views     Views
	Store     ObservableAssetMatchStore
	Assets    AssetDirectory
}

// scope returns a Query's or (viewID != "") a Unified view's scope and name; domain.ErrNotFound when it is not in
// the Organization. A view without members has a nil scope.
func (a AssetMatches) scope(ctx context.Context, queryID, viewID string) (*AssetMatchScope, string, error) {
	if viewID != "" {
		view, err := a.Views.View(ctx, viewID)
		if err != nil {
			return nil, "", err
		}
		if len(view.Members) == 0 {
			return nil, view.Name, nil
		}
		return &AssetMatchScope{Members: view.Members}, view.Name, nil
	}
	facts, err := a.Queries.Query(ctx, queryID)
	if err != nil {
		return nil, "", err
	}
	name := ""
	if a.Directory != nil {
		all, err := a.Directory.Queries(ctx)
		if err != nil {
			return nil, "", err
		}
		for _, q := range all {
			if q.ID == facts.ID {
				name = q.Name
			}
		}
	}
	matchable := []domain.ObservableType{domain.IP, domain.Domain, domain.URL}
	return &AssetMatchScope{QueryID: facts.ID, Tracked: TrackedOnly(matchable, facts.TrackedTypes)}, name, nil
}

// List returns one page for a Query, or for a Unified view when viewID is set. domain.ErrNotFound for one outside
// the Organization, domain.InvalidFieldError for a bad page.
func (a AssetMatches) List(ctx context.Context, queryID, viewID string, page, pageSize int) (AssetMatchPage, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return AssetMatchPage{}, err
	}
	if page, pageSize, err = checkPage(page, pageSize); err != nil {
		return AssetMatchPage{}, err
	}
	scope, _, err := a.scope(ctx, queryID, viewID)
	if err != nil {
		return AssetMatchPage{}, err
	}
	out := AssetMatchPage{Items: []ObservableAssetMatch{}, Page: page, PageSize: pageSize}
	if out.Assets, err = a.Assets.CountAssets(ctx, p.OrgID); err != nil {
		return AssetMatchPage{}, err
	}
	if scope == nil || out.Assets == 0 {
		return out, nil
	}
	if out.Total, err = a.Store.CountAssetMatches(ctx, p.OrgID, *scope); err != nil || out.Total == 0 {
		return out, err
	}
	var rows []AssetMatchRow
	err = a.Store.AssetMatchRows(ctx, p.OrgID, *scope, pageSize, (page-1)*pageSize, func(r AssetMatchRow) error {
		rows = append(rows, r)
		return nil
	})
	if err != nil {
		return AssetMatchPage{}, err
	}
	out.Items, err = a.withAssets(ctx, p.OrgID, rows)
	return out, err
}

// withAssets adds the Assets to rows; a row whose Asset was deleted since its match was stored is left out.
func (a AssetMatches) withAssets(
	ctx context.Context,
	orgID string,
	rows []AssetMatchRow,
) ([]ObservableAssetMatch, error) {
	out := make([]ObservableAssetMatch, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(rows))
	seen := map[string]bool{}
	for _, r := range rows {
		if !seen[r.AssetID] {
			seen[r.AssetID] = true
			ids = append(ids, r.AssetID)
		}
	}
	assets, err := a.Assets.AssetsByIDs(ctx, orgID, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if asset, ok := assets[r.AssetID]; ok {
			out = append(out, ObservableAssetMatch{Observable: r.Observable, Asset: asset})
		}
	}
	return out, nil
}

// Export returns every row of List as an export; domain.ExportTooLargeError for more than domain.ExportMaxRows.
func (a AssetMatches) Export(ctx context.Context, queryID, viewID string) (AssetMatchExport, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return AssetMatchExport{}, err
	}
	scope, name, err := a.scope(ctx, queryID, viewID)
	if err != nil || scope == nil {
		return AssetMatchExport{Name: name}, err
	}
	rows, err := a.Store.CountAssetMatches(ctx, p.OrgID, *scope)
	if err != nil {
		return AssetMatchExport{}, err
	}
	if rows > domain.ExportMaxRows {
		return AssetMatchExport{}, domain.ExportTooLargeError{Rows: rows}
	}
	orgID := p.OrgID
	return AssetMatchExport{Name: name, Rows: rows,
		read: func(ctx context.Context, line func(ObservableAssetMatch) error) error {
			var batch []AssetMatchRow
			flush := func() error {
				items, err := a.withAssets(ctx, orgID, batch)
				if err != nil {
					return err
				}
				batch = batch[:0]
				for _, it := range items {
					if err := line(it); err != nil {
						return err
					}
				}
				return nil
			}
			err := a.Store.AssetMatchRows(ctx, orgID, *scope, rows, 0, func(r AssetMatchRow) error {
				batch = append(batch, r)
				if len(batch) == assetLookupBatch {
					return flush()
				}
				return nil
			})
			if err != nil {
				return err
			}
			return flush()
		}}, nil
}
