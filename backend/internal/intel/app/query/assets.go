package query

import (
	"context"
	"slices"

	"github.com/intelcron/intelcron/internal/intel/domain"
)

// AssetMatchReader tells which Observables match an Asset (adapters/clickhouse: asset_matches, ADR-0021), for the
// Asset badge on a page of an Observable list.
type AssetMatchReader interface {
	// MatchedObservables returns the matching ones, by domain.Key.
	MatchedObservables(ctx context.Context, orgID string, observables []domain.Observable) (map[string]bool, error)
	// TrackedMatchedObservables returns, by domain.Key, the matching ones whose type a Query that found them
	// tracks (trackedKeys: domain.TrackedKeys), for the Organization-wide list.
	TrackedMatchedObservables(
		ctx context.Context,
		orgID string,
		observables []domain.Observable,
		trackedKeys []string,
	) (map[string]bool, error)
}

// ObservableAssets returns the Assets an Observable matches (the alerting context, ADR-0007), adapted in
// cmd/intelcron: IPs first, then ranges and domains.
type ObservableAssets interface {
	MatchingAssets(ctx context.Context, orgID string, o domain.Observable) ([]domain.MatchingAsset, error)
}

// matchedOnPage returns, by domain.Key, which of a page's Observables match an Asset; nil reader: none.
func matchedOnPage(
	ctx context.Context,
	r AssetMatchReader,
	orgID string,
	page []domain.Observable,
) (map[string]bool, error) {
	if r == nil || len(page) == 0 {
		return map[string]bool{}, nil
	}
	return r.MatchedObservables(ctx, orgID, page)
}

// matchedOnPageTracked is matchedOnPage for the Organization-wide list, by trackedKeys.
func matchedOnPageTracked(
	ctx context.Context,
	r AssetMatchReader,
	orgID string,
	page []domain.Observable,
	trackedKeys []string,
) (map[string]bool, error) {
	if r == nil || len(page) == 0 || len(trackedKeys) == 0 {
		return map[string]bool{}, nil
	}
	return r.TrackedMatchedObservables(ctx, orgID, page, trackedKeys)
}

// TrackedOnly keeps the types among tracked (a Query's Tracked Observable types): only Observables of a tracked type
// count as matching an Asset (docs/PRODUCT.md: Asset, ADR-0021).
func TrackedOnly(types []domain.ObservableType, tracked []string) []domain.ObservableType {
	var out []domain.ObservableType
	for _, t := range types {
		if slices.Contains(tracked, string(t)) {
			out = append(out, t)
		}
	}
	return out
}

// trackedObservables keeps the Observables of a tracked type.
func trackedObservables(observables []domain.Observable, tracked []string) []domain.Observable {
	out := make([]domain.Observable, 0, len(observables))
	for _, o := range observables {
		if slices.Contains(tracked, string(o.Type)) {
			out = append(out, o)
		}
	}
	return out
}

// keySet turns domain.TrackedKeys into a set.
func keySet(keys []string) map[string]bool {
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out
}
