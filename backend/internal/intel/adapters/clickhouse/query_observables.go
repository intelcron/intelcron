package clickhouse

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
)

// QueryObservables reads a Query's unique Observables from query_observable_state (one finished row per Observable,
// ADR-0013); implements query.ObservableStore.
type QueryObservables struct{ conn driver.Conn }

var (
	_ query.ObservableStore        = QueryObservables{}
	_ query.RunObservableStore     = QueryObservables{}
	_ query.RunSeenObservableStore = QueryObservables{}
)

// NewQueryObservables returns a QueryObservables on the same connection as s.
func NewQueryObservables(conn driver.Conn) QueryObservables { return QueryObservables{conn: conn} }

// sortColumns maps the API's sort fields to columns of queryRows (only these strings reach the SQL).
var sortColumns = map[string]string{
	"observable": "value",
	"type":       "type",
	"firstSeen":  "first_seen",
	"lastSeen":   "last_seen",
	"timesSeen":  "times_seen",
}

// queryRows: the Query's Observables, one row each (FINAL keeps the newest version), filtered on the sort-key prefix
// (org_id, query_id, type); key_hash for the export's False positive column.
const queryRows = `SELECT type, value, first_seen, last_seen, toUInt64(runs_seen) AS times_seen, key_hash
FROM query_observable_state FINAL
WHERE org_id = toUUID(?) AND query_id = toUUID(?) AND type IN (?)%s`

// merged returns the merged-Observables subquery and its arguments; asset keeps only Observables that match an Asset.
func merged(
	orgID, queryID string,
	types []domain.ObservableType,
	search string,
	fp domain.FPFilter,
	asset bool,
) (string, []any) {
	names := typeNames(types)
	args := []any{orgID, queryID, names}
	extra := ""
	if search != "" {
		extra = " AND positionCaseInsensitiveUTF8(value, ?) > 0"
		args = append(args, search)
	}
	if cond, a := fpWhere(fp, orgID, queryID); cond != "" {
		extra += " AND " + cond
		args = append(args, a...)
	}
	if asset {
		extra += " AND " + assetMatched("key_hash")
		args = append(args, orgID)
	}
	return fmt.Sprintf(queryRows, extra), args
}

// zeroUUID is the query_id of a mark for the whole Organization in false_positives (ADR-0012).
const zeroUUID = "00000000-0000-0000-0000-000000000000"

// queryMarked: a query_observable_state row's Observable is marked for the Query or the whole Organization (current
// marks, ADR-0012). It compares the stored key_hash, so values are not read per row (ADR-0013); ClickHouse builds the
// set of marked hashes once per query. Arguments: org id, Query id.
const queryMarked = `key_hash IN (SELECT cityHash64(type, value) FROM false_positives FINAL
    WHERE org_id = toUUID(?) AND query_id IN (toUUID(?), toUUID('` + zeroUUID + `')))`

// fpWhere is the condition for a False positive filter on a Query's Observables (empty: none).
func fpWhere(fp domain.FPFilter, orgID, queryID string) (string, []any) {
	switch fp {
	case domain.FPHide:
		return "NOT " + queryMarked, []any{orgID, queryID}
	case domain.FPOnly:
		return queryMarked, []any{orgID, queryID}
	default: // FPInclude: no condition
		return "", nil
	}
}

// lastSeenWhere is the condition for the chosen Last seen buckets (empty: all).
func lastSeenWhere(buckets []string, now time.Time) (string, []any) {
	cond, args := lastSeenCond(buckets, now)
	if cond == "" {
		return "", nil
	}
	return " WHERE " + cond, args
}

// lastSeenCond is "(… OR …)" over the chosen Last seen buckets of a last_seen column (empty: no condition).
func lastSeenCond(buckets []string, now time.Time) (string, []any) {
	if len(buckets) == 0 {
		return "", nil
	}
	day, week, month := domain.LastSeenBounds(now)
	var (
		conds []string
		args  []any
	)
	for _, b := range buckets {
		switch b {
		case domain.LastSeen24h:
			conds = append(conds, "last_seen >= ?")
			args = append(args, day)
		case domain.LastSeen7d:
			conds = append(conds, "(last_seen >= ? AND last_seen < ?)")
			args = append(args, week, day)
		case domain.LastSeen30d:
			conds = append(conds, "(last_seen >= ? AND last_seen < ?)")
			args = append(args, month, week)
		case domain.LastSeenOlder:
			conds = append(conds, "last_seen < ?")
			args = append(args, month)
		}
	}
	return "(" + strings.Join(conds, " OR ") + ")", args
}

// ListQueryObservables implements query.ObservableStore: one sorted page and the number of matching Observables.
func (s QueryObservables) ListQueryObservables(
	ctx context.Context,
	orgID, queryID string,
	f domain.ObservableListFilter,
) ([]query.ObservableRow, int, error) {
	col, ok := sortColumns[f.SortField]
	if !ok {
		return nil, 0, fmt.Errorf("query observables: unknown sort field %q", f.SortField)
	}
	dir := "ASC"
	if f.Descending {
		dir = "DESC"
	}
	sub, args := merged(orgID, queryID, f.Types, f.Search, f.FP, f.AssetMatch)
	where, whereArgs := lastSeenWhere(f.LastSeen, f.Now)
	args = append(args, whereArgs...)

	var total uint64
	if err := s.conn.QueryRow(ctx, "SELECT count() FROM ("+sub+")"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("query observables: %w", err)
	}
	if total == 0 || f.Limit == 0 { // Limit 0: the count only
		return nil, int(total), nil
	}
	list := "SELECT type, value, first_seen, last_seen, times_seen FROM (" + sub + ")" + where +
		" ORDER BY " + col + " " + dir + ", type, value LIMIT ? OFFSET ?"
	rows, err := s.conn.Query(ctx, list, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("query observables: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []query.ObservableRow
	for rows.Next() {
		var (
			typ, value  string
			first, last time.Time
			seen        uint64
		)
		if err := rows.Scan(&typ, &value, &first, &last, &seen); err != nil {
			return nil, 0, fmt.Errorf("query observables: %w", err)
		}
		out = append(
			out,
			query.ObservableRow{
				Type:      domain.ObservableType(typ),
				Value:     value,
				FirstSeen: first,
				LastSeen:  last,
				TimesSeen: int(seen),
			},
		)
	}
	return out, int(total), rows.Err()
}

// QueryObservableFacets implements query.ObservableStore.
func (s QueryObservables) QueryObservableFacets(
	ctx context.Context,
	orgID, queryID string,
	types []domain.ObservableType,
	now time.Time,
	fp domain.FPFilter,
) (query.ObservableFacets, error) {
	sub, args := merged(orgID, queryID, types, "", fp, false)
	day, week, month := domain.LastSeenBounds(now)
	q := `SELECT type, ` + lastSeenBucket + ` AS bucket,
       count()
FROM (` + sub + `) GROUP BY type, bucket`
	rows, err := s.conn.Query(ctx, q, append([]any{day, week, month}, args...)...)
	if err != nil {
		return query.ObservableFacets{}, fmt.Errorf("observable facets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := query.ObservableFacets{Types: map[domain.ObservableType]int{}, LastSeen: map[string]int{}}
	for rows.Next() {
		var (
			typ, bucket string
			n           uint64
		)
		if err := rows.Scan(&typ, &bucket, &n); err != nil {
			return query.ObservableFacets{}, fmt.Errorf("observable facets: %w", err)
		}
		out.Types[domain.ObservableType(typ)] += int(n)
		out.LastSeen[bucket] += int(n)
	}
	return out, rows.Err()
}

// MarkedObservablesByRun implements query.ObservableStore: per first Run and type, the Query's marked Observables.
func (s QueryObservables) MarkedObservablesByRun(
	ctx context.Context,
	orgID, queryID string,
) (map[string]map[string]int, error) {
	out := map[string]map[string]int{}
	rows, err := s.conn.Query(ctx, `SELECT toString(first_run), type, count() FROM query_observable_state FINAL
WHERE org_id = toUUID(?) AND query_id = toUUID(?) AND `+queryMarked+`
GROUP BY first_run, type`, orgID, queryID, orgID, queryID)
	if err != nil {
		return nil, fmt.Errorf("new Observables by Run: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			run, typ string
			n        uint64
		)
		if err := rows.Scan(&run, &typ, &n); err != nil {
			return nil, fmt.Errorf("new Observables by Run: %w", err)
		}
		if out[run] == nil {
			out[run] = map[string]int{}
		}
		out[run][typ] = int(n)
	}
	return out, rows.Err()
}

// runNewObservables: the Observables of the given types that a Run saw first for its Query, without False
// positives (the Query's marks and the Organization's). Arguments: org id, Query id, types, Run id, then queryMarked's.
const runNewObservables = `SELECT type, value, last_ref FROM query_observable_state FINAL
WHERE org_id = toUUID(?) AND query_id = toUUID(?) AND type IN (?) AND first_run = toUUID(?) AND NOT ` + queryMarked + `
ORDER BY type, value`

// RunNewObservables implements query.RunObservableStore.
func (s QueryObservables) RunNewObservables(
	ctx context.Context,
	orgID, queryID, runID string,
	types []domain.ObservableType,
) ([]query.NewObservable, error) {
	names := typeNames(types)
	rows, err := s.conn.Query(ctx, runNewObservables, orgID, queryID, names, runID, orgID, queryID)
	if err != nil {
		return nil, fmt.Errorf("new Observables of a Run: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []query.NewObservable{}
	for rows.Next() {
		var typ, value, ref string
		if err := rows.Scan(&typ, &value, &ref); err != nil {
			return nil, fmt.Errorf("new Observables of a Run: %w", err)
		}
		out = append(out, query.NewObservable{
			Observable: domain.Observable{Type: domain.ObservableType(typ), Value: value},
			Ref:        ref,
		})
	}
	return out, rows.Err()
}

// runSeenObservables: the Observables of the given types whose latest sighting for the Query is the Run, with the
// Query's first sighting, without False positives (the Query's marks and the Organization's). Arguments: org id,
// Query id, types, Run id, then queryMarked's.
const runSeenObservables = `SELECT type, value, first_seen FROM query_observable_state FINAL
WHERE org_id = toUUID(?) AND query_id = toUUID(?) AND type IN (?) AND last_run = toUUID(?) AND NOT ` + queryMarked + `
ORDER BY type, value`

// RunSeenObservables implements query.RunSeenObservableStore.
func (s QueryObservables) RunSeenObservables(
	ctx context.Context,
	orgID, queryID, runID string,
	types []domain.ObservableType,
) ([]query.SeenObservable, error) {
	rows, err := s.conn.Query(ctx, runSeenObservables, orgID, queryID, typeNames(types), runID, orgID, queryID)
	if err != nil {
		return nil, fmt.Errorf("read the observables of a run: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []query.SeenObservable{}
	for rows.Next() {
		var (
			typ, value string
			first      time.Time
		)
		if err := rows.Scan(&typ, &value, &first); err != nil {
			return nil, fmt.Errorf("read the observables of a run: %w", err)
		}
		out = append(out, query.SeenObservable{
			Observable: domain.Observable{Type: domain.ObservableType(typ), Value: value},
			FirstSeen:  first,
		})
	}
	return out, rows.Err()
}
