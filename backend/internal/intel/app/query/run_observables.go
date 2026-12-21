package query

import (
	"context"
	"time"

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

// SeenObservable is an Observable a Run saw (new or seen before), with when its Query first saw it.
type SeenObservable struct {
	Observable domain.Observable
	FirstSeen  time.Time
}

// RunSeenObservableStore reads the Observables a Run saw (adapters/clickhouse.QueryObservables).
type RunSeenObservableStore interface {
	// RunSeenObservables returns the Observables of the given types whose latest sighting for the Query is this Run,
	// without False positives, by type and value.
	RunSeenObservables(
		ctx context.Context,
		orgID, queryID, runID string,
		types []domain.ObservableType,
	) ([]SeenObservable, error)
}

// SeenObservablesOfRun gives the alerting context a complete Run's Observables for the Asset hit rule, which fires on
// every Observable a Run sees, not only new ones (ADR-0007: through intel's app layer). It is called right after the
// Run completes, while the Run is still each Observable's latest sighting. False positives never count
// (docs/PRODUCT.md: False positive). Internal: called by the evaluate_run job, no signed-in user.
type SeenObservablesOfRun struct{ Store RunSeenObservableStore }

// Handle returns nothing for no types.
func (s SeenObservablesOfRun) Handle(
	ctx context.Context,
	orgID, queryID, runID string,
	types []string,
) ([]SeenObservable, error) {
	if len(types) == 0 {
		return []SeenObservable{}, nil
	}
	typed := make([]domain.ObservableType, len(types))
	for i, t := range types {
		typed[i] = domain.ObservableType(t)
	}
	return s.Store.RunSeenObservables(ctx, orgID, queryID, runID, typed)
}
