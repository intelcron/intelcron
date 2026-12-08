// Package query holds the intel context's read use cases.
package query

import (
	"fmt"

	"github.com/intelcron/intelcron/internal/intel/domain"
)

// ExtractObservables extracts the unique Observables from a page of Results in one format (schema), with the
// extractor for it. Used by Test search (counts only, nothing stored).
type ExtractObservables struct {
	// Extractors read the Results per format (from the Connector packages, ADR-0015).
	Extractors domain.Extractors
}

// Handle returns the Observables in the order first seen, or an error for an unknown schema or a broken Result.
func (x ExtractObservables) Handle(schema string, results [][]byte) ([]domain.Observable, error) {
	ex, ok := x.Extractors.For(schema)
	if !ok {
		return nil, fmt.Errorf("no Observable extractor for %q", schema)
	}
	var set domain.ObservableSet
	for i, r := range results {
		if err := ex.Extract(r, &set); err != nil {
			return nil, fmt.Errorf("result %d: %w", i, err)
		}
	}
	return set.Items(), nil
}
