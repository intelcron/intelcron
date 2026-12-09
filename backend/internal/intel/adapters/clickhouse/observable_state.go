package clickhouse

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/ext"

	"github.com/intelcron/intelcron/internal/intel/app/command"
	"github.com/intelcron/intelcron/internal/intel/domain"
)

// ObservableState reads and writes the Observable state tables (ADR-0013): one finished row per Observable per Query
// (query_observable_state) and per Organization (org_observable_state); implements command.ObservableState.
type ObservableState struct{ conn driver.Conn }

var _ command.ObservableState = ObservableState{}

// NewObservableState returns an ObservableState on the same connection as s.
func NewObservableState(conn driver.Conn) ObservableState { return ObservableState{conn: conn} }

// withObservables sends the Observables as the external table "observables" (type, value) with the query, so a Run's
// Observables never become part of the SQL text (max_query_size).
func withObservables(ctx context.Context, observables []domain.Observable) (context.Context, error) {
	tbl, err := ext.NewTable("observables", ext.Column("type", "String"), ext.Column("value", "String"))
	if err != nil {
		return nil, fmt.Errorf("create observables table: %w", err)
	}
	for _, i := range observables {
		if err := tbl.Append(string(i.Type), i.Value); err != nil {
			return nil, fmt.Errorf("append observable: %w", err)
		}
	}
	return clickhouse.Context(ctx, clickhouse.WithExternalTable(tbl)), nil
}

// inObservables filters a state table on the external table's Observables; both sort keys end in (type, value).
const inObservables = "(type, value) IN (SELECT type, value FROM observables)"

// QueryStates implements command.ObservableState.
func (s ObservableState) QueryStates(
	ctx context.Context,
	orgID, queryID string,
	observables []domain.Observable,
) (map[string]domain.QueryObservableState, error) {
	out := map[string]domain.QueryObservableState{}
	if len(observables) == 0 {
		return out, nil
	}
	ctx, err := withObservables(ctx, observables)
	if err != nil {
		return nil, fmt.Errorf("query Observable state: %w", err)
	}
	rows, err := s.conn.Query(
		ctx,
		`SELECT type, value, first_seen, last_seen, toString(first_run), toString(last_run), runs_seen, last_ref
FROM query_observable_state FINAL
WHERE org_id = toUUID(?) AND query_id = toUUID(?) AND `+inObservables,
		orgID,
		queryID,
	)
	if err != nil {
		return nil, fmt.Errorf("query Observable state: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			r           domain.QueryObservableState
			typ         string
			runs        uint32
			first, last time.Time
		)
		if err := rows.Scan(
			&typ,
			&r.Observable.Value,
			&first,
			&last,
			&r.FirstRun,
			&r.LastRun,
			&runs,
			&r.LastRef,
		); err != nil {
			return nil, fmt.Errorf("query Observable state: %w", err)
		}
		r.Observable.Type, r.FirstSeen, r.LastSeen, r.RunsSeen = domain.ObservableType(typ), first, last, int(runs)
		out[domain.Key(r.Observable.Type, r.Observable.Value)] = r
	}
	return out, rows.Err()
}

// WriteQueryStates implements command.ObservableState: one insert.
func (s ObservableState) WriteQueryStates(
	ctx context.Context,
	orgID, queryID string,
	version time.Time,
	rows []domain.QueryObservableState,
) error {
	if len(rows) == 0 {
		return nil
	}
	batch, err := s.conn.PrepareBatch(
		ctx,
		`INSERT INTO query_observable_state
    (org_id, query_id, type, value, first_seen, last_seen, first_run, last_run, runs_seen, last_ref, version)`,
	)
	if err != nil {
		return fmt.Errorf("query Observable state: %w", err)
	}
	defer func() { _ = batch.Abort() }()
	v := version.UTC().Truncate(time.Millisecond)
	for _, r := range rows {
		if err := batch.Append(
			orgID,
			queryID,
			string(r.Observable.Type),
			r.Observable.Value,
			r.FirstSeen.UTC(),
			r.LastSeen.UTC(),
			r.FirstRun,
			r.LastRun,
			uint32(r.RunsSeen), //nolint:gosec // G115: a count of Runs
			r.LastRef,
			v,
		); err != nil {
			return fmt.Errorf("query Observable state: %w", err)
		}
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("query Observable state: %w", err)
	}
	return nil
}

// OrgStates implements command.ObservableState.
func (s ObservableState) OrgStates(
	ctx context.Context,
	orgID string,
	observables []domain.Observable,
) (map[string]domain.OrgObservableState, error) {
	out := map[string]domain.OrgObservableState{}
	if len(observables) == 0 {
		return out, nil
	}
	ctx, err := withObservables(ctx, observables)
	if err != nil {
		return nil, fmt.Errorf("org Observable state: %w", err)
	}
	rows, err := s.conn.Query(ctx, `SELECT type, value, first_seen, last_seen, arrayMap(x -> toString(x), queries)
FROM org_observable_state FINAL
WHERE org_id = toUUID(?) AND `+inObservables, orgID)
	if err != nil {
		return nil, fmt.Errorf("org Observable state: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			r   domain.OrgObservableState
			typ string
		)
		if err := rows.Scan(&typ, &r.Observable.Value, &r.FirstSeen, &r.LastSeen, &r.Queries); err != nil {
			return nil, fmt.Errorf("org Observable state: %w", err)
		}
		r.Observable.Type = domain.ObservableType(typ)
		out[domain.Key(r.Observable.Type, r.Observable.Value)] = r
	}
	return out, rows.Err()
}

// WriteOrgStates implements command.ObservableState: one insert.
func (s ObservableState) WriteOrgStates(
	ctx context.Context,
	orgID string,
	version time.Time,
	rows []domain.OrgObservableState,
) error {
	if len(rows) == 0 {
		return nil
	}
	batch, err := s.conn.PrepareBatch(
		ctx,
		`INSERT INTO org_observable_state (org_id, type, value, first_seen, last_seen, queries, n_queries, version)`,
	)
	if err != nil {
		return fmt.Errorf("org Observable state: %w", err)
	}
	defer func() { _ = batch.Abort() }()
	for _, r := range rows {
		if err := batch.Append(
			orgID,
			string(r.Observable.Type),
			r.Observable.Value,
			r.FirstSeen.UTC(),
			r.LastSeen.UTC(),
			r.Queries,
			uint16(len(r.Queries)), //nolint:gosec // G115: a count of Queries
			version.UTC(),
		); err != nil {
			return fmt.Errorf("org Observable state: %w", err)
		}
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("org Observable state: %w", err)
	}
	return nil
}

// RemoveQuery implements command.ObservableState: rewrites, server-side, every Organization row that lists the Query
// without it (first and last seen stay: the Observable was seen then). One full pass over the Organization's rows, once
// per deleted Query. The version goes as a string: a bound time.Time would lose its microseconds.
func (s ObservableState) RemoveQuery(ctx context.Context, orgID, queryID string, version time.Time) error {
	err := s.conn.Exec(
		ctx,
		`INSERT INTO org_observable_state (org_id, type, value, first_seen, last_seen, queries, n_queries, version)
SELECT org_id, type, value, first_seen, last_seen,
       arrayFilter(q -> q != toUUID(?), queries) AS qs, toUInt16(length(qs)),
       toDateTime64(?, 6, 'UTC')
FROM org_observable_state FINAL
WHERE org_id = toUUID(?) AND has(queries, toUUID(?))`,
		queryID,
		version.UTC().Format("2006-01-02 15:04:05.000000"),
		orgID,
		queryID,
	)
	if err != nil {
		return fmt.Errorf("remove deleted query: %w", err)
	}
	return nil
}
