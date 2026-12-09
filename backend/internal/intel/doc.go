// Package intel is the intel bounded context (ADR-0007). It owns Observables (types, normalization), extracting a
// Run's Observables with the extractors of the Connector packages (ADR-0015), sightings, unique Observables per Query
// and Organization (query_observable_state, org_observable_state; ADR-0013), False positives and Tracked Observable
// types.
//
// Layout: domain/ (standard library only), app/command and app/query (declare the
// interfaces they need), adapters/ (databases, external services) and ports/ (HTTP handlers, River workers).
// Other contexts never import its adapters or read its tables.
package intel
