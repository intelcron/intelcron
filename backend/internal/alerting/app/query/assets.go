package query

import (
	"context"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// AssetReader reads the Organization's Assets (adapters/postgres).
type AssetReader interface {
	ListAssets(ctx context.Context, orgID string, f domain.AssetFilter) (domain.AssetPage, error)
	// ExportAssets calls each for every Asset the filter finds, in its sort order, without holding them all.
	ExportAssets(ctx context.Context, orgID string, f domain.AssetFilter, each func(domain.Asset) error) error
}

// AssetMatchCounter counts the Observables that match Assets (adapters/clickhouse: asset_matches, ADR-0021).
type AssetMatchCounter interface {
	// CountMatches returns the count per Asset id; an Asset without matches may have no entry. Only Observables whose
	// type a Query that found them tracks count (tracked: each Query's Tracked Observable types, by Query id).
	CountMatches(
		ctx context.Context,
		orgID string,
		assetIDs []string,
		tracked map[string][]string,
	) (map[string]int, error)
}

// TrackedTypes gives the Tracked Observable types of every Query of the signed-in user's Organization that is not
// deleted, by Query id (monitoring's app layer, ADR-0007).
type TrackedTypes interface {
	TrackedTypes(ctx context.Context) (map[string][]string, error)
}

// AssetGenerations tells whether the Organization's matches follow its latest Asset change (adapters/postgres).
type AssetGenerations interface {
	// AssetGeneration returns the current generation and the newest one whose rescan finished.
	AssetGeneration(ctx context.Context, orgID string) (generation, matched int64, err error)
}

// ListAssets lists one page of the Organization's Assets with the filter values in use, each with how many
// Observables match it, and whether a rescan is pending. Every signed-in user may read them (Viewers too).
type ListAssets struct {
	Store       AssetReader
	Users       UserNames
	Matches     AssetMatchCounter
	Generations AssetGenerations
	Tracked     TrackedTypes
}

// Handle errors: domain.InvalidFieldError.
func (l ListAssets) Handle(ctx context.Context, f domain.AssetFilter) (domain.AssetPage, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return domain.AssetPage{}, err
	}
	f, err = domain.CheckAssetFilter(f)
	if err != nil {
		return domain.AssetPage{}, err
	}
	page, err := l.Store.ListAssets(ctx, p.OrgID, f)
	if err != nil {
		return domain.AssetPage{}, err
	}
	page.Page, page.PageSize = f.Page, f.PageSize
	if err := l.addMatches(ctx, p.OrgID, &page); err != nil {
		return domain.AssetPage{}, err
	}
	ids := make([]string, 0, 2*len(page.Items))
	for _, a := range page.Items {
		ids = append(ids, a.CreatedBy, a.UpdatedBy)
	}
	page.Names = map[string]string{}
	if len(ids) > 0 {
		page.Names, err = l.Users.UserNames(ctx, p.OrgID, ids)
		if err != nil {
			return domain.AssetPage{}, err
		}
	}
	return page, nil
}

// addMatches fills in the count of matching Observables per Asset and whether a rescan is pending.
func (l ListAssets) addMatches(ctx context.Context, orgID string, page *domain.AssetPage) error {
	gen, matched, err := l.Generations.AssetGeneration(ctx, orgID)
	if err != nil {
		return err
	}
	page.MatchingPending = gen > matched
	ids := make([]string, len(page.Items))
	for i, a := range page.Items {
		ids[i] = a.ID
	}
	tracked, err := l.Tracked.TrackedTypes(ctx)
	if err != nil {
		return err
	}
	counts, err := l.Matches.CountMatches(ctx, orgID, ids, tracked)
	if err != nil {
		return err
	}
	for i, a := range page.Items {
		page.Items[i].Matches = counts[a.ID]
	}
	return nil
}

// ExportAssets reads every Asset a filter finds, for the CSV export in the upload format. Every signed-in user may
// export (Viewers too).
type ExportAssets struct{ Store AssetReader }

// AssetExport is a checked export, read when its body is written.
type AssetExport struct {
	store  AssetReader
	orgID  string
	filter domain.AssetFilter
}

// Handle checks the filter; it reads nothing yet. Errors: domain.InvalidFieldError.
func (e ExportAssets) Handle(ctx context.Context, f domain.AssetFilter) (AssetExport, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return AssetExport{}, err
	}
	f.Page, f.PageSize = 1, 1 // the export takes no page; only the filters, search and sort are checked
	f, err = domain.CheckAssetFilter(f)
	if err != nil {
		return AssetExport{}, err
	}
	return AssetExport{store: e.Store, orgID: p.OrgID, filter: f}, nil
}

// Each calls each for every Asset of the export.
func (x AssetExport) Each(ctx context.Context, each func(domain.Asset) error) error {
	return x.store.ExportAssets(ctx, x.orgID, x.filter, each)
}

// MatchedAssetIDs reads which Assets an Observable matches (adapters/clickhouse: asset_matches, ADR-0021).
type MatchedAssetIDs interface {
	AssetsMatching(ctx context.Context, orgID, typ, value string) ([]string, error)
}

// MatchedAssetReader reads Assets by id (adapters/postgres).
type MatchedAssetReader interface {
	AssetsByIDs(ctx context.Context, orgID string, ids []string) ([]domain.Asset, error)
}

// MatchingAssets returns the Assets an Observable matches, for its side panel: the stored matches, so the list agrees
// with the Asset badge and the *Matches an Asset* filter. The caller has checked who may read the Observable.
type MatchingAssets struct {
	Matches MatchedAssetIDs
	Store   MatchedAssetReader
}

// Handle returns IPs first, then ranges and domains; an Asset deleted since its match was stored is left out.
func (m MatchingAssets) Handle(ctx context.Context, orgID, typ, value string) ([]domain.Asset, error) {
	ids, err := m.Matches.AssetsMatching(ctx, orgID, typ, value)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return m.Store.AssetsByIDs(ctx, orgID, ids)
}

// AssetCounter counts the Organization's Assets (adapters/postgres).
type AssetCounter interface {
	CountOrgAssets(ctx context.Context, orgID string) (int, error)
}

// AssetLookup gives the intel context the Assets that its Assets tabs list (ADR-0007): by id, and how many there
// are. The caller has checked who may read them (everyone signed in may read Assets).
type AssetLookup struct {
	Store interface {
		MatchedAssetReader
		AssetCounter
	}
}

// ByIDs returns the Assets that still exist.
func (l AssetLookup) ByIDs(ctx context.Context, orgID string, ids []string) ([]domain.Asset, error) {
	return l.Store.AssetsByIDs(ctx, orgID, ids)
}

// Count returns how many Assets the Organization has.
func (l AssetLookup) Count(ctx context.Context, orgID string) (int, error) {
	return l.Store.CountOrgAssets(ctx, orgID)
}
