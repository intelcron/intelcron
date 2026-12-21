package query

import (
	"context"

	"github.com/intelcron/intelcron/internal/intel/domain"
)

// OrgObservableScanner streams an Organization's Observables of some types (adapters/clickhouse:
// org_observable_state, ADR-0013).
type OrgObservableScanner interface {
	EachOrgObservable(
		ctx context.Context,
		orgID string,
		types []domain.ObservableType,
		each func(domain.Observable) error,
	) error
}

// ScanOrgObservables streams every Observable of these types the Organization has, one at a time, for the alerting
// context's Asset rescan (ADR-0021). A worker calls it, so there is no signed-in user to check.
type ScanOrgObservables struct{ Store OrgObservableScanner }

// Handle calls each for every Observable; an error from each stops the scan and is returned.
func (s ScanOrgObservables) Handle(
	ctx context.Context,
	orgID string,
	types []domain.ObservableType,
	each func(domain.Observable) error,
) error {
	return s.Store.EachOrgObservable(ctx, orgID, types, each)
}
