package clickhouse

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
)

// OrgObservables reads the Organization's unique Observables from org_observable_state and per-Query sightings from
// query_observable_state (one finished row per Observable, ADR-0013); implements query.OrgObservableStore.
type OrgObservables struct{ conn driver.Conn }

var _ query.OrgObservableStore = OrgObservables{}

// NewOrgObservables returns an OrgObservables on the same connection as s.
func NewOrgObservables(conn driver.Conn) OrgObservables { return OrgObservables{conn: conn} }

// orgSortColumns maps the API's sort fields to columns of the merged org Observables (only these reach the SQL).
var orgSortColumns = map[string]string{
	"observable": "value", "type": "type", "queries": "n_queries", "firstSeen": "first_seen", "lastSeen": "last_seen",
}

// orgRows: the Organization's Observables, one row each (FINAL keeps the newest version), filtered on the sort-key
// prefix (org_id, type).
const orgRows = `SELECT type, value, first_seen, last_seen, queries AS qs, n_queries, key_hash
FROM org_observable_state FINAL
WHERE org_id = toUUID(?)%s`

func mergedOrg(orgID string, types []domain.ObservableType, search string) (string, []any) {
	args := []any{orgID}
	extra := ""
	if len(types) > 0 {
		names := typeNames(types)
		extra += " AND type IN (?)"
		args = append(args, names)
	}
	if search != "" {
		extra += " AND positionCaseInsensitiveUTF8(value, ?) > 0"
		args = append(args, search)
	}
	return fmt.Sprintf(orgRows, extra), args
}

// orgFalsePositives: the Organization's False positive Observables (docs/PRODUCT.md: False positive): marked for the
// Organization, or by every Query that found them (deleted ones are not in queries; with none left, only an
// Organization mark counts, as in the side panel). Only marked Observables are looked up in org_observable_state (on
// its sort key), so the set stays as small as the marks (ADR-0012). Arguments: the org id three times.
const orgFalsePositives = `SELECT type, value FROM (
    SELECT type, value, queries AS qs FROM org_observable_state FINAL
    WHERE org_id = toUUID(?)
      AND (type, value) IN (SELECT type, value FROM false_positives FINAL WHERE org_id = toUUID(?))
) AS i
INNER JOIN (
    SELECT type, value, groupArray(query_id) AS marked FROM false_positives FINAL WHERE org_id = toUUID(?)
    GROUP BY type, value
) AS m USING (type, value)
WHERE has(m.marked, toUUID('` + zeroUUID + `')) OR (length(i.qs) > 0 AND hasAll(m.marked, i.qs))`

// withFP adds an fp column (1 = False positive) to the org Observables: one lookup of the stored key_hash in the small
// set of False positive hashes per row, so values are not read for every row (ADR-0013).
func withFP(sub string, subArgs []any, orgID string) (string, []any) {
	return "SELECT type, value, first_seen, last_seen, qs, n_queries, " +
			"toUInt8(key_hash IN (SELECT cityHash64(type, value) FROM (" + orgFalsePositives + "))) AS fp " +
			"FROM (" + sub + ")",
		append(
			[]any{orgID, orgID, orgID},
			subArgs...)
}

// OrgFalsePositives implements query.OrgObservableStore: how many Observables of the Organization are False positives.
func (s OrgObservables) OrgFalsePositives(ctx context.Context, orgID string) (int, error) {
	var n uint64
	if err := s.conn.QueryRow(ctx, "SELECT count() FROM ("+orgFalsePositives+")", orgID, orgID, orgID).
		Scan(&n); err != nil {
		return 0, fmt.Errorf("org false positives: %w", err)
	}
	return int(n), nil
}

// fpCond is the WHERE condition for the overview's False positive filter (empty: none).
func fpCond(mode domain.FPFilter) string {
	switch mode {
	case domain.FPHide:
		return "fp = 0"
	case domain.FPOnly:
		return "fp = 1"
	default: // FPInclude: no condition
		return ""
	}
}

// ListOrgObservables implements query.OrgObservableStore: one sorted page and the number of matching Observables.
func (s OrgObservables) ListOrgObservables(
	ctx context.Context,
	orgID string,
	f domain.OrgObservableFilter,
) ([]query.OrgObservableRow, int, error) {
	col, ok := orgSortColumns[f.SortField]
	if !ok {
		return nil, 0, fmt.Errorf("org observables: unknown sort field %q", f.SortField)
	}
	dir := "ASC"
	if f.Descending {
		dir = "DESC"
	}
	sub, where, args := orgFiltered(orgID, f)

	var total uint64
	if !f.SkipTotal {
		if err := s.conn.QueryRow(ctx, "SELECT count() FROM ("+sub+")"+where, args...).Scan(&total); err != nil {
			return nil, 0, fmt.Errorf("org observables: %w", err)
		}
		if total == 0 {
			return nil, 0, nil
		}
	}
	list := "SELECT type, value, toUInt64(n_queries), first_seen, last_seen, fp FROM (" + sub + ")" + where +
		" ORDER BY " + col + " " + dir + ", type, value LIMIT ? OFFSET ?"
	rows, err := s.conn.Query(ctx, list, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("org observables: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []query.OrgObservableRow
	for rows.Next() {
		var (
			typ, value  string
			n           uint64
			first, last time.Time
			fp          uint8
		)
		if err := rows.Scan(&typ, &value, &n, &first, &last, &fp); err != nil {
			return nil, 0, fmt.Errorf("org observables: %w", err)
		}
		out = append(
			out,
			query.OrgObservableRow{
				Type:          domain.ObservableType(typ),
				Value:         value,
				Queries:       int(n),
				FirstSeen:     first,
				LastSeen:      last,
				FalsePositive: fp == 1,
			},
		)
	}
	return out, int(total), rows.Err()
}

// orgFiltered returns the org Observables subquery (with the fp column) and the WHERE part for the overview's
// filters, with their arguments in order.
func orgFiltered(orgID string, f domain.OrgObservableFilter) (sub, where string, args []any) {
	sub, args = mergedOrg(orgID, f.Types, f.Search)
	sub, args = withFP(sub, args, orgID)
	var conds []string
	if cond := fpCond(f.FP); cond != "" {
		conds = append(conds, cond)
	}
	if cond, a := lastSeenCond(f.LastSeen, f.Now); cond != "" {
		conds, args = append(conds, cond), append(args, a...)
	}
	if len(f.Found) > 0 {
		var found []string
		for _, b := range f.Found {
			switch b {
			case domain.Found1:
				found = append(found, "n_queries = 1")
			case domain.Found2to3:
				found = append(found, "n_queries BETWEEN 2 AND 3")
			case domain.Found4OrMore:
				found = append(found, "n_queries >= 4")
			}
		}
		conds = append(conds, "("+strings.Join(found, " OR ")+")")
	}
	for _, ids := range f.QueriesAny {
		// One hash set of the ids per query, not a scan of them per row.
		conds, args = append(conds, "arrayExists(q -> q IN (?), qs)"), append(args, ids)
	}
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	return sub, where, args
}

// OrgObservableFacets implements query.OrgObservableStore. One scan groups the Observables by type, Last observed
// bucket and their set of Queries (few distinct sets); Found in, Connector and Label counts follow from the sets in Go,
// so each Observable counts once per Connector or Label however many of its Queries share it. Hiding False positives
// subtracts the facets of the (small) False positive set, read by sort key, instead of checking every row.
func (s OrgObservables) OrgObservableFacets(
	ctx context.Context,
	orgID string,
	now time.Time,
	connectors, labels map[string][]string,
	fp domain.FPFilter,
) (query.OrgObservableFacets, error) {
	out := query.OrgObservableFacets{
		Types: map[domain.ObservableType]int{}, Found: map[string]int{}, LastSeen: map[string]int{},
		Connectors: map[string]int{}, Labels: map[string]int{},
	}
	groupsOf := map[string][]string{} // Query id → its groups: "c:<Connector>", "l:<Label>"
	for _, src := range []struct {
		prefix string
		ids    map[string][]string
	}{{"c:", connectors}, {"l:", labels}} {
		for name, ids := range src.ids {
			for _, id := range ids {
				groupsOf[id] = append(groupsOf[id], src.prefix+name)
			}
		}
	}
	counts := map[string]int{}
	add := func(onlyFP bool, sign int) error {
		return s.facetRows(ctx, orgID, now, onlyFP, func(typ, bucket string, queries []string, n int) {
			n *= sign
			out.Types[domain.ObservableType(typ)] += n
			if b := foundBucket(len(queries)); b != "" {
				out.Found[b] += n
			}
			out.LastSeen[bucket] += n
			seen := map[string]bool{}
			for _, q := range queries {
				for _, g := range groupsOf[q] {
					if !seen[g] {
						seen[g] = true
						counts[g] += n
					}
				}
			}
		})
	}
	var err error
	switch fp {
	case domain.FPInclude:
		err = add(false, 1)
	case domain.FPOnly:
		err = add(true, 1)
	default: // hide: all Observables minus the False positives
		if err = add(false, 1); err == nil {
			err = add(true, -1)
		}
	}
	if err != nil {
		return query.OrgObservableFacets{}, err
	}
	for _, src := range []struct {
		prefix string
		ids    map[string][]string
		facet  map[string]int
	}{{"c:", connectors, out.Connectors}, {"l:", labels, out.Labels}} {
		for name, ids := range src.ids {
			if len(ids) > 0 {
				src.facet[name] = counts[src.prefix+name]
			}
		}
	}
	for _, m := range []map[string]int{out.Found, out.LastSeen} {
		for k, n := range m {
			if n == 0 {
				delete(m, k)
			}
		}
	}
	for k, n := range out.Types {
		if n == 0 {
			delete(out.Types, k)
		}
	}
	return out, nil
}

func foundBucket(queries int) string {
	switch {
	case queries == 0:
		return "" // found only by deleted Queries: in no Found in bucket
	case queries == 1:
		return domain.Found1
	case queries <= 3:
		return domain.Found2to3
	}
	return domain.Found4OrMore
}

// facetRows streams the Observable counts per (type, Last observed bucket, set of Queries): of all Observables, or of
// the False positives only (looked up by sort key).
func (s OrgObservables) facetRows(
	ctx context.Context,
	orgID string,
	now time.Time,
	onlyFP bool,
	row func(typ, bucket string, queries []string, n int),
) error {
	day, week, month := domain.LastSeenBounds(now)
	args := []any{day, week, month, orgID}
	extra := ""
	if onlyFP {
		extra = " AND (type, value) IN (" + orgFalsePositives + ")"
		args = append(args, orgID, orgID, orgID)
	}
	rows, err := s.conn.Query(
		ctx,
		`SELECT type, `+lastSeenBucket+` AS sb,
       arrayMap(x -> toString(x), queries) AS qs, count()
FROM org_observable_state FINAL
WHERE org_id = toUUID(?)`+extra+`
GROUP BY type, sb, queries`,
		args...)
	if err != nil {
		return fmt.Errorf("org observable facets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			typ, bucket string
			queries     []string
			n           uint64
		)
		if err := rows.Scan(&typ, &bucket, &queries, &n); err != nil {
			return fmt.Errorf("org observable facets: %w", err)
		}
		row(typ, bucket, queries, int(n))
	}
	return rows.Err()
}

// OrgObservable implements query.OrgObservableStore: a lookup on the full sort key (org_id, type, value).
func (s OrgObservables) OrgObservable(
	ctx context.Context,
	orgID string,
	t domain.ObservableType,
	value string,
) (query.OrgObservableRow, []string, bool, error) {
	var (
		first, last time.Time
		ids         []string
	)
	err := s.conn.QueryRow(ctx, `SELECT first_seen, last_seen, arrayMap(x -> toString(x), queries)
FROM org_observable_state FINAL WHERE org_id = toUUID(?) AND type = ? AND value = ?`, orgID, string(t), value).
		Scan(&first, &last, &ids)
	if errors.Is(err, sql.ErrNoRows) {
		return query.OrgObservableRow{}, nil, false, nil
	}
	if err != nil {
		return query.OrgObservableRow{}, nil, false, fmt.Errorf("org observable: %w", err)
	}
	// An Observable found only by deleted Queries has no Queries left, and stays (docs/PRODUCT.md: Query).
	return query.OrgObservableRow{
		Type:      t,
		Value:     value,
		Queries:   len(ids),
		FirstSeen: first,
		LastSeen:  last,
	}, ids, true, nil
}

// QuerySightings implements query.OrgObservableStore: per Query from query_observable_state, on its sort key
// (org_id, query_id, type, value).
func (s OrgObservables) QuerySightings(
	ctx context.Context,
	orgID string,
	queryIDs []string,
	t domain.ObservableType,
	value string,
) ([]query.QuerySighting, error) {
	if len(queryIDs) == 0 {
		return nil, nil
	}
	rows, err := s.conn.Query(ctx, `SELECT toString(query_id), first_seen, last_seen, toUInt64(runs_seen), last_ref
FROM query_observable_state FINAL
WHERE org_id = toUUID(?) AND query_id IN (?) AND type = ? AND value = ?`, orgID, queryIDs, string(t), value)
	if err != nil {
		return nil, fmt.Errorf("query sightings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []query.QuerySighting
	for rows.Next() {
		var (
			id, ref     string
			first, last time.Time
			seen        uint64
		)
		if err := rows.Scan(&id, &first, &last, &seen, &ref); err != nil {
			return nil, fmt.Errorf("query sightings: %w", err)
		}
		out = append(out, query.QuerySighting{
			QueryID:   id,
			FirstSeen: first,
			LastSeen:  last,
			TimesSeen: int(seen),
			LastRef:   ref,
		})
	}
	return out, rows.Err()
}
