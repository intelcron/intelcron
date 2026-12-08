// Package monitoring is the monitoring bounded context (ADR-0007). It owns Queries, Schedules, Runs (state and
// statuses), Labels, Folders, Unified views and Events.
//
// Layout once it has code: domain/ (standard library only), app/command and app/query (declare the
// interfaces they need), adapters/ (databases, external services) and ports/ (HTTP handlers, River workers).
// Other contexts never import its adapters or read its tables.
package monitoring
