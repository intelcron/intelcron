package query

import (
	"context"

	"github.com/intelcron/intelcron/internal/intel/domain"
)

// NewObservable is an Observable a Run saw first, with its last ref (the Result it was last seen in, for the link to
// its page on the platform; "" for none).
type NewObservable struct {
	Observable domain.Observable
	Ref        string
}

// RunObservableStore reads the Observables a Run saw first (adapters/clickhouse.QueryObservables).
type RunObservableStore interface {
	// RunNewObservables returns the Observables of the given types that the Run saw first for its Query, without
	// False positives, by type and value.
	RunNewObservables(
		ctx context.Context,
		orgID, queryID, runID string,
		types []domain.ObservableType,
	) ([]NewObservable, error)
}

// NewObservablesOfRun gives the alerting context a complete Run's new Observables for the New hit rule (ADR-0007:
// through intel's app layer). False positives never count (docs/PRODUCT.md: False positive). Internal: called by the
// evaluate_run job, no signed-in user.
type NewObservablesOfRun struct{ Store RunObservableStore }

// Handle returns nothing for no types.
func (n NewObservablesOfRun) Handle(
	ctx context.Context,
	orgID, queryID, runID string,
	types []string,
) ([]NewObservable, error) {
	if len(types) == 0 {
		return []NewObservable{}, nil
	}
	typed := make([]domain.ObservableType, len(types))
	for i, t := range types {
		typed[i] = domain.ObservableType(t)
	}
	return n.Store.RunNewObservables(ctx, orgID, queryID, runID, typed)
}
