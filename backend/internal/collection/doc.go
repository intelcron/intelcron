// Package collection is the collection bounded context (ADR-0007). It owns Connectors, fetching Results page by page,
// shared rate limits, quota estimates and usage, raw Results and Test searches.
//
// Layout once it has code: domain/ (standard library only), app/command and app/query (declare the
// interfaces they need), adapters/ (databases, external services) and ports/ (HTTP handlers, River workers).
// Other contexts never import its adapters or read its tables.
package collection
