package domain

// Extractor turns one raw Result in one platform format into Observables. Name (the format plus the extractor's
// version, e.g. "shodan.host-search.v1/1") is stored with each sighting, so Observables from an older extractor
// can be told apart and extracted again after a fix; a change to an extractor's output must bump its version.
//
// Extract adds to set and returns an error only when it cannot read raw at all; the extract step then skips that
// Result. Extractors live in the Connector packages (internal/connectors, ADR-0015).
type Extractor struct {
	Name    string
	Extract func(raw []byte, set *ObservableSet) error
}

// Extractors are the extractors per Result format (the Schema a Connector stores each Result with). cmd/intelcron
// builds them from the Connector packages and hands them to the extract step and Test search (ADR-0015).
type Extractors map[string]Extractor

// For returns the extractor for a format, or false when there is none: Results in that format cannot be read yet.
func (e Extractors) For(schema string) (Extractor, bool) {
	x, ok := e[schema]
	return x, ok
}
