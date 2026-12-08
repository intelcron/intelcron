package clickhouse

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
)

// Exports reads the rows of Observables exports with the lists' filters and sort, streamed row by row; implements
// query.ExportStore. Like the lists, it reads the state tables (one finished row per Observable, ADR-0013) and never
// groups all Observables of the Organization.
type Exports struct{ Sightings }

var _ query.ExportStore = Exports{}

// NewExports returns Exports on the same connection as s.
func NewExports(s Sightings) Exports { return Exports{s} }

func sortDir(desc bool) string {
	if desc {
		return "DESC"
	}
	return "ASC"
}

// CountQueryExport implements query.ExportStore: one row per Observable of the Query.
func (s Exports) CountQueryExport(
	ctx context.Context,
	orgID, queryID string,
	f domain.ObservableListFilter,
) (int, error) {
	sub, args := merged(orgID, queryID, f.Types, f.Search, f.FP)
	where, whereArgs := lastSeenWhere(f.LastSeen, f.Now)
	var n uint64
	if err := s.conn.QueryRow(ctx, "SELECT count() FROM ("+sub+")"+where, append(args, whereArgs...)...).
		Scan(&n); err != nil {
		return 0, fmt.Errorf("count query export: %w", err)
	}
	return int(n), nil
}

// ExportQuery implements query.ExportStore.
func (s Exports) ExportQuery(
	ctx context.Context,
	orgID, queryID string,
	f domain.ObservableListFilter,
	limit int,
	row func(query.ExportRow) error,
) error {
	col, ok := sortColumns[f.SortField]
	if !ok {
		return fmt.Errorf("query export: unknown sort field %q", f.SortField)
	}
	sub, args := merged(orgID, queryID, f.Types, f.Search, f.FP)
	where, whereArgs := lastSeenWhere(f.LastSeen, f.Now)
	args = append(append(args, whereArgs...), limit)
	// The mark that applies on this Query: its own or the Organization's (as the Query's list shows it).
	rows, err := s.conn.Query(ctx, "SELECT type, value, ?, first_seen, last_seen, times_seen, toUInt8("+queryMarked+
		") FROM ("+sub+")"+where+" ORDER BY "+col+" "+sortDir(f.Descending)+", type, value LIMIT ?",
		append([]any{queryID, orgID, queryID}, args...)...)
	if err != nil {
		return fmt.Errorf("query export: %w", err)
	}
	return scanExport(rows, row, "query export")
}

// viewExportTimes adds per member, in the order of qs: first and last seen, in how many Runs, and whether the
// Observable is marked for the Organization or by that member.
const viewExportTimes = ", groupArray(fs) AS q_firsts, groupArray(ls) AS q_lasts, " +
	"groupArray(toUInt64(runs_seen)) AS q_times, groupArray(toUInt8(org_marked OR q_marked)) AS q_fps"

// CountViewExport implements query.ExportStore: one row per member that found each Observable of the view.
func (s Exports) CountViewExport(
	ctx context.Context,
	orgID string,
	members []domain.ViewMember,
	f domain.ViewObservableFilter,
) (int, error) {
	sub, args := viewRows(orgID, members, f.Types, f.Search)
	where, whereArgs := viewConds(f, members)
	var n uint64
	if err := s.conn.QueryRow(ctx, "SELECT toUInt64(sum(length(qs))) FROM ("+sub+")"+where,
		append(args, whereArgs...)...).Scan(&n); err != nil {
		return 0, fmt.Errorf("count view export: %w", err)
	}
	return int(n), nil
}

// ExportView implements query.ExportStore: the view's grouped rows (as its list), expanded to one row per member, the
// members in name order.
func (s Exports) ExportView(
	ctx context.Context,
	orgID string,
	members []domain.ViewMember,
	f domain.ViewObservableFilter,
	limit int,
	row func(query.ExportRow) error,
) error {
	col, ok := viewSortColumns[f.SortField]
	if !ok {
		return fmt.Errorf("view export: unknown sort field %q", f.SortField)
	}
	sub, args := viewRowsWith(orgID, members, f.Types, f.Search, viewExportTimes)
	where, whereArgs := viewConds(f, members)
	byName := slices.Clone(members)
	slices.SortStableFunc(byName, func(a, b domain.ViewMember) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	args = append(append(args, whereArgs...), memberIDs(byName), limit)
	rows, err := s.conn.Query(ctx, `SELECT type, value, toString(tupleElement(m, 1)), tupleElement(m, 2),
       tupleElement(m, 3), tupleElement(m, 4), tupleElement(m, 5)
FROM (`+sub+`)
ARRAY JOIN arrayZip(qs, q_firsts, q_lasts, q_times, q_fps) AS m`+where+`
ORDER BY `+col+" "+sortDir(f.Descending)+
		", type, value, indexOf(arrayMap(x -> toUUID(x), ?), tupleElement(m, 1)) LIMIT ?", args...)
	if err != nil {
		return fmt.Errorf("view export: %w", err)
	}
	return scanExport(rows, row, "view export")
}

// CountOrgExport implements query.ExportStore: per matching Observable, how many of these Queries found it.
func (s Exports) CountOrgExport(
	ctx context.Context,
	orgID string,
	f domain.OrgObservableFilter,
	queryIDs []string,
) (int, error) {
	sub, where, args := orgFiltered(orgID, f)
	var n uint64
	if err := s.conn.QueryRow(ctx, "SELECT toUInt64(sum(arrayCount(q -> q IN (?), qs))) FROM ("+sub+")"+where,
		append([]any{queryIDs}, args...)...).Scan(&n); err != nil {
		return 0, fmt.Errorf("count org export: %w", err)
	}
	return int(n), nil
}

// ExportOrg implements query.ExportStore; an Observable's rows follow the order of queryIDs. The matching Observables
// (at most limit, as the export has at least one row for each) are read like the overview's list; their per-Query
// first and last seen come from query_observable_state, limited to these Queries and types and looked up by the stored
// key_hash (ADR-0013), so only those rows are joined.
func (s Exports) ExportOrg(
	ctx context.Context,
	orgID string,
	f domain.OrgObservableFilter,
	queryIDs []string,
	limit int,
	row func(query.ExportRow) error,
) error {
	col, ok := orgSortColumns[f.SortField]
	if !ok {
		return fmt.Errorf("org export: unknown sort field %q", f.SortField)
	}
	dir := sortDir(f.Descending)
	sub, where, subArgs := orgFiltered(orgID, f)
	matching := "SELECT type, value, " + col + " AS sk FROM (" + sub + ")" + where +
		" ORDER BY sk " + dir + ", type, value LIMIT ?"
	matchingArgs := append(slices.Clone(subArgs), limit)

	// q_fp: marked for the Organization or by this Query (checked on the stored key_hash, ADR-0012).
	sightings := `SELECT type, value, query_id, first_seen AS q_first, last_seen AS q_last,
        toUInt64(runs_seen) AS q_times,
        toUInt8(key_hash IN (SELECT cityHash64(type, value) FROM false_positives FINAL
                WHERE org_id = toUUID(?) AND query_id = toUUID('` + zeroUUID + `'))
            OR (key_hash, query_id) IN (SELECT cityHash64(type, value), query_id FROM false_positives FINAL
                WHERE org_id = toUUID(?) AND query_id IN (?))) AS q_fp
    FROM query_observable_state FINAL
    WHERE org_id = toUUID(?) AND query_id IN (?)`
	args := append([]any{}, matchingArgs...)
	args = append(args, orgID, orgID, queryIDs, orgID, queryIDs)
	if len(f.Types) > 0 {
		names := make([]string, len(f.Types))
		for i, t := range f.Types {
			names[i] = string(t)
		}
		sightings += " AND type IN (?)"
		args = append(args, names)
	}
	sightings += " AND key_hash IN (SELECT cityHash64(type, value) FROM (" + matching + "))"
	args = append(append(args, matchingArgs...), queryIDs, limit)

	rows, err := s.conn.Query(ctx, `SELECT o.type, o.value, toString(s.query_id), s.q_first, s.q_last, s.q_times, s.q_fp
FROM (`+matching+`) AS o
INNER JOIN (`+sightings+`) AS s ON o.type = s.type AND o.value = s.value
ORDER BY o.sk `+dir+`, o.type, o.value, indexOf(arrayMap(x -> toUUID(x), ?), s.query_id) LIMIT ?`, args...)
	if err != nil {
		return fmt.Errorf("org export: %w", err)
	}
	return scanExport(rows, row, "org export")
}

// scanExport calls row for each (type, value, query id, first seen, last seen, times seen, false positive) row and
// closes rows.
func scanExport(rows driver.Rows, row func(query.ExportRow) error, what string) error {
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			typ, value, queryID string
			first, last         time.Time
			times               uint64
			fp                  uint8
		)
		if err := rows.Scan(&typ, &value, &queryID, &first, &last, &times, &fp); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		if err := row(query.ExportRow{
			Type: domain.ObservableType(typ), Value: value, QueryID: queryID, FirstSeen: first, LastSeen: last,
			TimesSeen: int(times), FalsePositive: fp == 1,
		}); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
