// Package clickhouse is the collection context's ClickHouse adapter: raw Results, one insert per fetched page
// (docs/design/run-pipeline.md §2, ADR-0008).
package clickhouse

import (
	"context"
	"fmt"
	"iter"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
)

// RawResults implements command.RawResultsStore.
type RawResults struct{ conn driver.Conn }

var (
	_ command.RawResultsStore = RawResults{}
	_ query.RawResultsReader  = RawResults{}
)

// NewRawResults returns a RawResults on conn.
func NewRawResults(conn driver.Conn) RawResults { return RawResults{conn: conn} }

const insertRawResults = `INSERT INTO raw_results
    (org_id, query_id, run_id, page, idx, connector, schema, fetched_at, raw)`

// InsertPage stores one fetched page as one ClickHouse insert (one part per page, never a half page).
func (r RawResults) InsertPage(ctx context.Context, p command.RawPage) error {
	batch, err := r.conn.PrepareBatch(ctx, insertRawResults)
	if err != nil {
		return fmt.Errorf("raw results: %w", err)
	}
	defer func() { _ = batch.Abort() }()
	fetched := p.FetchedAt.UTC().Truncate(time.Millisecond)
	for i, raw := range p.Results {
		if err := batch.Append(
			p.OrgID,
			p.QueryID,
			p.RunID,
			uint32(p.Page), //nolint:gosec // G115: page and index are small
			uint32(i),
			p.Connector,
			p.Schema,
			fetched,
			string(raw),
		); err != nil {
			return fmt.Errorf("raw results: %w", err)
		}
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("send raw results: %w", err)
	}
	return nil
}

// selectRunResults reads one Run in sort-key order (org_id, query_id, run_id prefix, then page, idx).
const selectRunResults = `SELECT page, idx, schema, raw FROM raw_results
WHERE org_id = toUUID(?) AND query_id = toUUID(?) AND run_id = toUUID(?)
ORDER BY page, idx`

// StreamRun implements query.RawResultsReader: rows are read from the server as they come, one at a time.
func (r RawResults) StreamRun(ctx context.Context, orgID, queryID, runID string) iter.Seq2[query.RawResult, error] {
	return func(yield func(query.RawResult, error) bool) {
		rows, err := r.conn.Query(ctx, selectRunResults, orgID, queryID, runID)
		if err != nil {
			yield(query.RawResult{}, fmt.Errorf("raw results: %w", err))
			return
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var (
				page, idx uint32
				schema    string
				raw       string
			)
			if err := rows.Scan(&page, &idx, &schema, &raw); err != nil {
				yield(query.RawResult{}, fmt.Errorf("raw results: %w", err))
				return
			}
			if !yield(query.RawResult{Page: int(page), Index: int(idx), Schema: schema, Raw: []byte(raw)}, nil) {
				return
			}
		}
		if err := rows.Err(); err != nil {
			yield(query.RawResult{}, fmt.Errorf("raw results: %w", err))
		}
	}
}
