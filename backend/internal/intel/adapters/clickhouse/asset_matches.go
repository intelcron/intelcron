package clickhouse

import (
	"context"
	"fmt"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
)

// assetMatched is the condition that an Observable matches an Asset: its hash (a key_hash column, or the expression
// that computes it) is among the hashes of the Organization's current matches. asset_matches belongs to the alerting
// context; the Observable lists read it here, read-only, because a filter must be part of their SQL (ADR-0021).
// ClickHouse builds the set of hashes once per query. Argument: org id.
func assetMatched(hash string) string {
	return hash + ` IN (SELECT cityHash64(type, value) FROM asset_matches FINAL
    WHERE org_id = toUUID(?) AND removed = 0)`
}

// trackedBy is the condition that a Query in the array column (Query ids) tracks the row's type: only Observables of a
// Tracked Observable type of a Query that found them count as matching an Asset (ADR-0021). Argument:
// domain.TrackedKeys.
func trackedBy(queries string) string {
	return "arrayExists(q -> has(?, concat(toString(q), ':', type)), " + queries + ")"
}

// keysArg is trackedBy's argument: never an empty array, which the driver cannot bind (no key matches "").
func keysArg(keys []string) []string {
	if len(keys) == 0 {
		return []string{""}
	}
	return keys
}

// AssetMatches tells which Observables match an Asset, for the Asset badge on a page of an Observable list
// (asset_matches, ADR-0021); implements query.AssetMatchReader.
type AssetMatches struct{ conn driver.Conn }

var _ query.AssetMatchReader = AssetMatches{}

// NewAssetMatches returns an AssetMatches on conn.
func NewAssetMatches(conn driver.Conn) AssetMatches { return AssetMatches{conn: conn} }

// MatchedObservables implements query.AssetMatchReader: a lookup on the sort key for at most one page.
func (s AssetMatches) MatchedObservables(
	ctx context.Context,
	orgID string,
	observables []domain.Observable,
) (map[string]bool, error) {
	out := map[string]bool{}
	if len(observables) == 0 {
		return out, nil
	}
	ctx, err := withObservables(ctx, observables)
	if err != nil {
		return nil, fmt.Errorf("asset matches: %w", err)
	}
	rows, err := s.conn.Query(ctx, `SELECT DISTINCT type, value FROM asset_matches FINAL
WHERE org_id = toUUID(?) AND removed = 0 AND `+inObservables, orgID)
	if err != nil {
		return nil, fmt.Errorf("asset matches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var typ, value string
		if err := rows.Scan(&typ, &value); err != nil {
			return nil, fmt.Errorf("asset matches: %w", err)
		}
		out[domain.Key(domain.ObservableType(typ), value)] = true
	}
	return out, rows.Err()
}

// TrackedMatchedObservables implements query.AssetMatchReader: the page's matched Observables, looked up on the sort
// key, whose type a Query that found them tracks.
func (s AssetMatches) TrackedMatchedObservables(
	ctx context.Context,
	orgID string,
	observables []domain.Observable,
	trackedKeys []string,
) (map[string]bool, error) {
	out := map[string]bool{}
	if len(observables) == 0 || len(trackedKeys) == 0 {
		return out, nil
	}
	ctx, err := withObservables(ctx, observables)
	if err != nil {
		return nil, fmt.Errorf("asset matches: %w", err)
	}
	rows, err := s.conn.Query(ctx, `SELECT DISTINCT type, value FROM asset_matches FINAL
WHERE org_id = toUUID(?) AND removed = 0 AND `+inObservables+`
  AND (type, value) IN (SELECT type, value FROM org_observable_state FINAL
      WHERE org_id = toUUID(?) AND `+inObservables+` AND `+trackedBy("queries")+`)`, orgID, orgID, keysArg(trackedKeys))
	if err != nil {
		return nil, fmt.Errorf("asset matches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var typ, value string
		if err := rows.Scan(&typ, &value); err != nil {
			return nil, fmt.Errorf("asset matches: %w", err)
		}
		out[domain.Key(domain.ObservableType(typ), value)] = true
	}
	return out, rows.Err()
}

// queryMatchKeys: the hashes of a Query's Observables of the given types (its tracked IP, domain and URL types) that
// are not False positives. Arguments: org id, Query id, types, then queryMarked's.
const queryMatchKeys = `SELECT key_hash FROM query_observable_state FINAL
    WHERE org_id = toUUID(?) AND query_id = toUUID(?) AND type IN (?) AND NOT ` + queryMarked

// matchKeys is the subquery of Observable hashes for a scope, with its arguments: only Observables of a Tracked
// Observable type count (ADR-0021), for a view those whose type a member that found them tracks.
func matchKeys(orgID string, scope query.AssetMatchScope) (string, []any) {
	if scope.Members == nil {
		return queryMatchKeys, []any{orgID, scope.QueryID, typeNames(scope.Tracked), orgID, scope.QueryID}
	}
	sub, args := viewRows(orgID, scope.Members, []domain.ObservableType{domain.IP, domain.Domain, domain.URL}, "")
	return "SELECT cityHash64(type, value) FROM (" + sub + ") WHERE fp = 0 AND " + trackedBy("qs"),
		append(args, keysArg(domain.MemberTrackedKeys(scope.Members)))
}

// noTracked: a Query that tracks none of the types that can match an Asset has no matches.
func noTracked(scope query.AssetMatchScope) bool {
	return scope.Members == nil && len(scope.Tracked) == 0
}

// scopeMatches: the current matches whose Observable is in the scope. Arguments: org id, then matchKeys'.
const scopeMatches = `FROM asset_matches FINAL
WHERE org_id = toUUID(?) AND removed = 0 AND cityHash64(type, value) IN (%s)`

// CountAssetMatches implements query.ObservableAssetMatchStore.
func (s AssetMatches) CountAssetMatches(ctx context.Context, orgID string, scope query.AssetMatchScope) (int, error) {
	if noTracked(scope) {
		return 0, nil
	}
	keys, args := matchKeys(orgID, scope)
	var n uint64
	err := s.conn.QueryRow(ctx, "SELECT count() "+fmt.Sprintf(scopeMatches, keys), append([]any{orgID}, args...)...).
		Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count asset matches: %w", err)
	}
	return int(n), nil
}

// AssetMatchRows implements query.ObservableAssetMatchStore: sorted by Observable (type, value), then Asset id.
func (s AssetMatches) AssetMatchRows(
	ctx context.Context,
	orgID string,
	scope query.AssetMatchScope,
	limit, offset int,
	row func(query.AssetMatchRow) error,
) error {
	if noTracked(scope) {
		return nil
	}
	keys, args := matchKeys(orgID, scope)
	sql := "SELECT type, value, toString(asset_id) " + fmt.Sprintf(scopeMatches, keys) +
		" ORDER BY type, value, asset_id LIMIT ? OFFSET ?"
	rows, err := s.conn.Query(ctx, sql, append(append([]any{orgID}, args...), limit, offset)...)
	if err != nil {
		return fmt.Errorf("asset matches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var typ, value, assetID string
		if err := rows.Scan(&typ, &value, &assetID); err != nil {
			return fmt.Errorf("asset matches: %w", err)
		}
		r := query.AssetMatchRow{
			Observable: domain.Observable{Type: domain.ObservableType(typ), Value: value}, AssetID: assetID,
		}
		if err := row(r); err != nil {
			return err
		}
	}
	return rows.Err()
}
