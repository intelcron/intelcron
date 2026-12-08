package query

import (
	"context"
	"iter"
)

// RawResult is one stored raw Result of a Run, in its platform's API format (schema).
type RawResult struct {
	Page, Index int
	Schema      string
	Raw         []byte
}

// RawResultsReader streams a Run's raw Results in page order (adapters/clickhouse).
type RawResultsReader interface {
	StreamRun(ctx context.Context, orgID, queryID, runID string) iter.Seq2[RawResult, error]
}

// RawResultsOfRun streams the raw Results of a fetched Run for extraction by the intel context (ADR-0007:
// intel never reads raw_results itself). Internal, called from workers; no signed-in user.
type RawResultsOfRun struct{ Store RawResultsReader }

// Handle streams the Results one at a time (never a whole Run in memory).
func (q RawResultsOfRun) Handle(ctx context.Context, orgID, queryID, runID string) iter.Seq2[RawResult, error] {
	return q.Store.StreamRun(ctx, orgID, queryID, runID)
}
