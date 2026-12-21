package query

import (
	"context"

	"github.com/intelcron/intelcron/internal/intel/domain"
)

// AssetMatchReader tells which Observables match an Asset (adapters/clickhouse: asset_matches, ADR-0021), for the
// Asset badge on a page of an Observable list.
type AssetMatchReader interface {
	// MatchedObservables returns the matching ones, by domain.Key.
	MatchedObservables(ctx context.Context, orgID string, observables []domain.Observable) (map[string]bool, error)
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
