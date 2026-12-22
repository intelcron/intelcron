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

// ViewObservables reads Unified views' Observables from the member Queries' rows in query_observable_state (ADR-0013);
// implements query.ViewObservableStore. A view's Observables are grouped per (type, value) at read time over its
// members' sort-key ranges.
type ViewObservables struct{ conn driver.Conn }

var _ query.ViewObservableStore = ViewObservables{}

// NewViewObservables returns a ViewObservables on the same connection as s.
func NewViewObservables(conn driver.Conn) ViewObservables { return ViewObservables{conn: conn} }

// memberRows: the members' rows of these Observable types (first and last seen as fs and ls, so the grouped columns can
// keep their names; runs_seen for exports), each with whether the Observable is marked for the Organization and
// whether this member marked it (checked on the stored key_hash, ADR-0012). Arguments: org, org, member ids, org,
// member ids, types, then the search when %s adds it.
const memberRows = `SELECT type, value, first_seen AS fs, last_seen AS ls, runs_seen, query_id,
    key_hash IN (SELECT cityHash64(type, value) FROM false_positives FINAL
        WHERE org_id = toUUID(?) AND query_id = toUUID('` + zeroUUID + `')) AS org_marked,
    (key_hash, query_id) IN (SELECT cityHash64(type, value), query_id FROM false_positives FINAL
        WHERE org_id = toUUID(?) AND query_id IN (?)) AS q_marked
FROM query_observable_state FINAL
WHERE org_id = toUUID(?) AND query_id IN (?) AND type IN (?)%s`

func memberRowsOf(orgID string, ids []string, types []domain.ObservableType, search string) (string, []any) {
	names := typeNames(types)
	args := []any{orgID, orgID, ids, orgID, ids, names}
	extra := ""
	if search != "" {
		extra = " AND positionCaseInsensitiveUTF8(value, ?) > 0"
		args = append(args, search)
	}
	return fmt.Sprintf(memberRows, extra), args
}

// viewRows: one row per distinct Observable of the view. A False positive is marked for the Organization, or by every
// member that found it (docs/PRODUCT.md: False positive).
func viewRows(orgID string, members []domain.ViewMember, types []domain.ObservableType, search string) (string, []any) {
	return viewRowsWith(orgID, members, types, search, "")
}

// viewRowsWith is viewRows with extra grouped columns (", …").
func viewRowsWith(
	orgID string,
	members []domain.ViewMember,
	types []domain.ObservableType,
	search, extra string,
) (string, []any) {
	sub, args := memberRowsOf(orgID, memberIDs(members), types, search)
	return `SELECT type, value, min(fs) AS first_seen, max(ls) AS last_seen, groupArray(query_id) AS qs,
       argMin(query_id, fs) AS first_by, toUInt8(max(org_marked) OR min(q_marked)) AS fp` + extra + `
FROM (` + sub + `)
GROUP BY type, value`, args
}

// connectorsOf maps a row's member ids (qs) to their Connectors. Arguments: member ids, their Connectors.
const connectorsOf = `arrayMap(q -> transform(q, arrayMap(x -> toUUID(x), ?), ?, ''), qs)`

func memberIDs(members []domain.ViewMember) []string {
	out := make([]string, len(members))
	for i, m := range members {
		out[i] = m.QueryID
	}
	return out
}

func memberConnectors(members []domain.ViewMember) []string {
	out := make([]string, len(members))
	for i, m := range members {
		out[i] = m.Connector
	}
	return out
}

// viewSortColumns maps the API's sort fields to columns of viewRows (only these strings reach the SQL).
var viewSortColumns = map[string]string{
	"observable": "value", "type": "type", "queries": "length(qs)", "firstSeen": "first_seen", "lastSeen": "last_seen",
}

// viewConds is the WHERE part over viewRows for the fp, asset, Found by and Connector filters.
func viewConds(orgID string, f domain.ViewObservableFilter, members []domain.ViewMember) (string, []any) {
	var conds []string
	var args []any
	if c := fpCond(f.FP); c != "" {
		conds = append(conds, c)
	}
	if f.AssetMatch {
		conds = append(conds, assetMatched("cityHash64(type, value)"), trackedBy("qs"))
		args = append(args, orgID, keysArg(domain.MemberTrackedKeys(members)))
	}
	if len(f.Found) == 1 {
		if f.Found[0] == domain.FoundSeveral {
			conds = append(conds, "length(qs) > 1")
		} else {
			conds = append(conds, "length(qs) = 1")
		}
	}
	if len(f.Connectors) > 0 {
		conds = append(conds, "hasAny("+connectorsOf+", ?)")
		args = append(args, memberIDs(members), memberConnectors(members), f.Connectors)
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// ListViewObservables implements query.ViewObservableStore: one sorted page and the number of matching Observables.
func (s ViewObservables) ListViewObservables(
	ctx context.Context,
	orgID string,
	members []domain.ViewMember,
	f domain.ViewObservableFilter,
) ([]query.ViewObservableRow, int, error) {
	col, ok := viewSortColumns[f.SortField]
	if !ok {
		return nil, 0, fmt.Errorf("view observables: unknown sort field %q", f.SortField)
	}
	dir := "ASC"
	if f.Descending {
		dir = "DESC"
	}
	sub, args := viewRows(orgID, members, f.Types, f.Search)
	where, whereArgs := viewConds(orgID, f, members)
	args = append(args, whereArgs...)
	var total uint64
	if err := s.conn.QueryRow(ctx, "SELECT count() FROM ("+sub+")"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("view observables: %w", err)
	}
	if total == 0 || f.Limit == 0 { // Limit 0: the count only
		return nil, int(total), nil
	}
	list := "SELECT type, value, first_seen, last_seen, arrayMap(x -> toString(x), qs), toString(first_by), fp " +
		"FROM (" + sub + ")" + where + " ORDER BY " + col + " " + dir + ", type, value LIMIT ? OFFSET ?"
	rows, err := s.conn.Query(ctx, list, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("view observables: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []query.ViewObservableRow
	for rows.Next() {
		var (
			r           query.ViewObservableRow
			typ         string
			first, last time.Time
			fp          uint8
		)
		if err := rows.Scan(&typ, &r.Value, &first, &last, &r.FoundBy, &r.FirstFoundBy, &fp); err != nil {
			return nil, 0, fmt.Errorf("view observables: %w", err)
		}
		r.Type, r.FirstSeen, r.LastSeen, r.FalsePositive = domain.ObservableType(typ), first, last, fp == 1
		out = append(out, r)
	}
	return out, int(total), rows.Err()
}

// ViewObservableFacets implements query.ViewObservableStore: per type and Found by in one pass, per Connector in a
// second, and the False positives among the shown types.
func (s ViewObservables) ViewObservableFacets(
	ctx context.Context,
	orgID string,
	members []domain.ViewMember,
	types []domain.ObservableType,
	fp domain.FPFilter,
) (query.ViewObservableFacets, int, error) {
	out := query.ViewObservableFacets{
		Types:      map[domain.ObservableType]int{},
		Connectors: map[string]int{},
		Found:      map[string]int{},
	}
	sub, args := viewRows(orgID, members, types, "")
	where := ""
	if c := fpCond(fp); c != "" {
		where = " WHERE " + c
	}
	if err := s.typeAndFoundFacets(ctx, sub, where, args, &out); err != nil {
		return query.ViewObservableFacets{}, 0, err
	}
	cargs := append(append([]any{}, args...), memberIDs(members), memberConnectors(members))
	if err := s.connectorFacets(ctx, sub, where, cargs, out.Connectors); err != nil {
		return query.ViewObservableFacets{}, 0, err
	}
	var fps uint64
	if err := s.conn.QueryRow(ctx, "SELECT count() FROM ("+sub+") WHERE fp = 1", args...).Scan(&fps); err != nil {
		return query.ViewObservableFacets{}, 0, fmt.Errorf("view observable facets: %w", err)
	}
	return out, int(fps), nil
}

// typeAndFoundFacets counts the rows of sub (with where) per type and Found by into out.
func (s ViewObservables) typeAndFoundFacets(
	ctx context.Context,
	sub, where string,
	args []any,
	out *query.ViewObservableFacets,
) error {
	rows, err := s.conn.Query(
		ctx,
		`SELECT type, if(length(qs) > 1, '`+domain.FoundSeveral+`', '`+domain.FoundOne+`') AS fb, count()
FROM (`+sub+`)`+where+` GROUP BY type, fb`,
		args...)
	if err != nil {
		return fmt.Errorf("view observable facets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			typ, fb string
			n       uint64
		)
		if err := rows.Scan(&typ, &fb, &n); err != nil {
			return fmt.Errorf("view observable facets: %w", err)
		}
		out.Types[domain.ObservableType(typ)] += int(n)
		out.Found[fb] += int(n)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("view observable facets: %w", err)
	}
	return nil
}

// connectorFacets counts the rows of sub (with where) per Connector that found them into out.
func (s ViewObservables) connectorFacets(ctx context.Context, sub, where string, args []any, out map[string]int) error {
	rows, err := s.conn.Query(ctx, `SELECT c, count() FROM (`+sub+`)
ARRAY JOIN arrayDistinct(`+connectorsOf+`) AS c`+where+` GROUP BY c`, args...)
	if err != nil {
		return fmt.Errorf("view observable connector facets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			c string
			n uint64
		)
		if err := rows.Scan(&c, &n); err != nil {
			return fmt.Errorf("view observable connector facets: %w", err)
		}
		out[c] = int(n)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("view observable connector facets: %w", err)
	}
	return nil
}

// ViewObservableCounts implements query.ViewObservableStore: for all views at once, the members' rows are joined to
// every view they belong to, grouped per (view, type, value) within the view's Tracked Observable types, and counted
// without False positives (the view's own rule).
func (s ViewObservables) ViewObservableCounts(
	ctx context.Context,
	orgID string,
	views []domain.ViewFacts,
) (map[string]query.ViewCounts, error) {
	var qids []string
	viewsOf := map[string][]string{}
	vids := make([]string, len(views))
	vtypes := make([][]string, len(views))
	for i, v := range views {
		vids[i] = v.ID
		for _, t := range v.TrackedTypes() {
			vtypes[i] = append(vtypes[i], string(t))
		}
		if vtypes[i] == nil {
			vtypes[i] = []string{}
		}
		for _, m := range v.Members {
			if _, ok := viewsOf[m.QueryID]; !ok {
				qids = append(qids, m.QueryID)
			}
			viewsOf[m.QueryID] = append(viewsOf[m.QueryID], v.ID)
		}
	}
	of := make([][]string, len(qids))
	for i, q := range qids {
		of[i] = viewsOf[q]
	}
	sub, subArgs := memberRowsOf(orgID, qids, domain.ObservableTypes, "")
	q := `SELECT v, count(), countIf(n > 1) FROM (
    WITH arrayMap(x -> toUUID(x), ?) AS qids, ? AS views_of, ? AS vids, ? AS vtypes
    SELECT v, type, value, uniqExact(query_id) AS n, toUInt8(max(org_marked) OR min(q_marked)) AS fp
    FROM (` + sub + `)
    ARRAY JOIN views_of[transform(query_id, qids, arrayEnumerate(qids), 0)] AS v
    WHERE has(vtypes[transform(v, vids, arrayEnumerate(vids), 0)], type)
    GROUP BY v, type, value
) WHERE fp = 0 GROUP BY v`
	rows, err := s.conn.Query(ctx, q, append([]any{qids, of, vids, vtypes}, subArgs...)...)
	if err != nil {
		return nil, fmt.Errorf("view observable counts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]query.ViewCounts{}
	for rows.Next() {
		var (
			v               string
			distinct, multi uint64
		)
		if err := rows.Scan(&v, &distinct, &multi); err != nil {
			return nil, fmt.Errorf("view observable counts: %w", err)
		}
		out[v] = query.ViewCounts{Distinct: int(distinct), Shared: int(multi)}
	}
	return out, rows.Err()
}

// memberRowsJoined is memberRows plus `pre`: this member saw the Observable before it joined the view (its earlier
// Observables count as already seen, docs/PRODUCT.md: Unified view). Arguments: org, org, member ids, member ids, their
// join times, org, member ids, types.
const memberRowsJoined = `SELECT type, value, first_seen AS fs, last_seen AS ls, query_id,
    key_hash IN (SELECT cityHash64(type, value) FROM false_positives FINAL
        WHERE org_id = toUUID(?) AND query_id = toUUID('` + zeroUUID + `')) AS org_marked,
    (key_hash, query_id) IN (SELECT cityHash64(type, value), query_id FROM false_positives FINAL
        WHERE org_id = toUUID(?) AND query_id IN (?)) AS q_marked,
    fs < transform(query_id, arrayMap(x -> toUUID(x), ?), arrayMap(x -> parseDateTime64BestEffort(x, 3, 'UTC'), ?),
        toDateTime64(0, 3, 'UTC')) AS pre
FROM query_observable_state FINAL
WHERE org_id = toUUID(?) AND query_id IN (?) AND type IN (?)`

// viewRowsJoined: viewRows plus `pre` (some member saw it before joining), for the view's New Observables.
func viewRowsJoined(orgID string, members []domain.ViewMember, types []domain.ObservableType) (string, []any) {
	ids := memberIDs(members)
	joined := make([]string, len(members))
	for i, m := range members {
		joined[i] = m.AddedAt.UTC().Format("2006-01-02 15:04:05.000")
	}
	names := typeNames(types)
	return `SELECT type, value, min(fs) AS first_seen, max(ls) AS last_seen, groupArray(query_id) AS qs,
       toUInt8(max(org_marked) OR min(q_marked)) AS fp, max(pre) AS pre
FROM (` + memberRowsJoined + `)
GROUP BY type, value`, []any{orgID, orgID, ids, ids, joined, orgID, ids, names}
}

// ViewSummary implements query.ViewObservableStore: distinct Observables, those found by more than one member, those
// new since `since`, and per member how many it found and how many only it found (all without False positives).
func (s ViewObservables) ViewSummary(
	ctx context.Context,
	orgID string,
	members []domain.ViewMember,
	types []domain.ObservableType,
	since time.Time,
) (query.ViewTotals, error) {
	out := query.ViewTotals{PerMember: map[string]query.MemberTotals{}}
	sub, args := viewRowsJoined(orgID, members, types)
	var distinct, shared, recent uint64
	if err := s.conn.QueryRow(ctx, `SELECT count(), countIf(length(qs) > 1), countIf(pre = 0 AND first_seen >= ?)
FROM (`+sub+`) WHERE fp = 0`, append([]any{since.UTC()}, args...)...).Scan(&distinct, &shared, &recent); err != nil {
		return query.ViewTotals{}, fmt.Errorf("view summary: %w", err)
	}
	out.Distinct, out.Shared, out.New = int(distinct), int(shared), int(recent)
	rows, err := s.conn.Query(ctx, `SELECT toString(q), count(), countIf(length(qs) = 1)
FROM (`+sub+`) ARRAY JOIN qs AS q WHERE fp = 0 GROUP BY q`, args...)
	if err != nil {
		return query.ViewTotals{}, fmt.Errorf("view summary: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			q             string
			found, unique uint64
		)
		if err := rows.Scan(&q, &found, &unique); err != nil {
			return query.ViewTotals{}, fmt.Errorf("view summary: %w", err)
		}
		out.PerMember[q] = query.MemberTotals{Found: int(found), Unique: int(unique)}
	}
	if err := rows.Err(); err != nil {
		return query.ViewTotals{}, fmt.Errorf("view summary: %w", err)
	}
	return out, nil
}

// ViewTrend implements query.ViewObservableStore: per UTC day in [from, to), the distinct Observables the members saw
// that day (from observable_sightings: complete Runs) and the Observables new in the view, both without False
// positives.
func (s ViewObservables) ViewTrend(
	ctx context.Context,
	orgID string,
	members []domain.ViewMember,
	types []domain.ObservableType,
	from, to time.Time,
) ([]query.ViewDay, error) {
	byDay := map[string]*query.ViewDay{}
	day := func(d time.Time) *query.ViewDay {
		k := d.UTC().Format(time.DateOnly)
		if byDay[k] == nil {
			byDay[k] = &query.ViewDay{Date: k}
		}
		return byDay[k]
	}
	newPerDay, err := s.viewNewPerDay(ctx, orgID, members, types, from, to)
	if err != nil {
		return nil, err
	}
	for d, n := range newPerDay {
		day(d).New = n
	}

	names := typeNames(types)
	fpSub, fpArgs := viewRows(orgID, members, types, "")
	ids := memberIDs(members)
	srows, err := s.conn.Query(ctx, `SELECT toDate(seen_at) AS d, uniqExact(type, value) FROM observable_sightings
WHERE org_id = toUUID(?) AND query_id IN (?) AND type IN (?) AND seen_at >= ? AND seen_at < ?
  AND cityHash64(type, value) NOT IN (SELECT cityHash64(type, value) FROM (`+fpSub+`) WHERE fp = 1)
GROUP BY d`, append([]any{orgID, ids, names, from.UTC(), to.UTC()}, fpArgs...)...)
	if err != nil {
		return nil, fmt.Errorf("view trend: %w", err)
	}
	defer func() { _ = srows.Close() }()
	for srows.Next() {
		var (
			d time.Time
			n uint64
		)
		if err := srows.Scan(&d, &n); err != nil {
			return nil, fmt.Errorf("view trend: %w", err)
		}
		day(d).Distinct = int(n)
	}
	if err := srows.Err(); err != nil {
		return nil, fmt.Errorf("view trend: %w", err)
	}
	out := make([]query.ViewDay, 0, len(byDay))
	for _, d := range byDay {
		out = append(out, *d)
	}
	slices.SortFunc(out, func(a, b query.ViewDay) int { return strings.Compare(a.Date, b.Date) })
	return out, nil
}

// viewNewPerDay counts, per UTC day in [from, to), the Observables new in the view (without False positives).
func (s ViewObservables) viewNewPerDay(
	ctx context.Context,
	orgID string,
	members []domain.ViewMember,
	types []domain.ObservableType,
	from, to time.Time,
) (map[time.Time]int, error) {
	joined, args := viewRowsJoined(orgID, members, types)
	rows, err := s.conn.Query(ctx, `SELECT toDate(first_seen) AS d, count() FROM (`+joined+`)
WHERE fp = 0 AND pre = 0 AND first_seen >= ? AND first_seen < ? GROUP BY d`, append(args, from.UTC(), to.UTC())...)
	if err != nil {
		return nil, fmt.Errorf("view trend: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[time.Time]int{}
	for rows.Next() {
		var (
			d time.Time
			n uint64
		)
		if err := rows.Scan(&d, &n); err != nil {
			return nil, fmt.Errorf("view trend: %w", err)
		}
		out[d] = int(n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("view trend: %w", err)
	}
	return out, nil
}
