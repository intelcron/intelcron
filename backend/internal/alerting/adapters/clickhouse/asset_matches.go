// Package clickhouse is the alerting context's ClickHouse adapter: the Organization's Asset matches (asset_matches,
// ADR-0021), which hold only ids and Observable values.
package clickhouse

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/app/query"
	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// AssetMatches reads and writes asset_matches: insert-only, every change is a new row with the change's version;
// reads use FINAL, which keeps the newest version per match and leaves removed ones out. Implements
// command.AssetMatchStore and query.AssetMatchCounter.
type AssetMatches struct{ conn driver.Conn }

var (
	_ command.AssetMatchStore = AssetMatches{}
	_ query.AssetMatchCounter = AssetMatches{}
	_ query.MatchedAssetIDs   = AssetMatches{}
)

// NewAssetMatches returns AssetMatches on conn.
func NewAssetMatches(conn driver.Conn) AssetMatches { return AssetMatches{conn: conn} }

// WriteMatches implements command.AssetMatchStore: one insert for all changes. Writing the same change again is
// harmless: ReplacingMergeTree keeps the newest version per match.
func (s AssetMatches) WriteMatches(
	ctx context.Context,
	orgID string,
	version time.Time,
	add, remove []domain.AssetMatch,
) error {
	if len(add)+len(remove) == 0 {
		return nil
	}
	batch, err := s.conn.PrepareBatch(
		ctx,
		`INSERT INTO asset_matches (org_id, type, value, asset_id, removed, version)`,
	)
	if err != nil {
		return fmt.Errorf("asset matches: %w", err)
	}
	defer func() { _ = batch.Abort() }()
	v := version.UTC()
	for removed, ms := range [][]domain.AssetMatch{add, remove} {
		for _, m := range ms {
			if err := batch.Append(orgID, m.Type, m.Value, m.AssetID, uint8(removed), v); err != nil {
				return fmt.Errorf("asset matches: %w", err)
			}
		}
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("asset matches: %w", err)
	}
	return nil
}

// StoredMatches implements command.AssetMatchStore.
func (s AssetMatches) StoredMatches(ctx context.Context, orgID string) ([]domain.AssetMatch, error) {
	rows, err := s.conn.Query(ctx, `SELECT type, value, toString(asset_id)
FROM asset_matches FINAL
WHERE org_id = toUUID(?) AND removed = 0`, orgID)
	if err != nil {
		return nil, fmt.Errorf("asset matches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []domain.AssetMatch
	for rows.Next() {
		var m domain.AssetMatch
		if err := rows.Scan(&m.Type, &m.Value, &m.AssetID); err != nil {
			return nil, fmt.Errorf("asset matches: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("asset matches: %w", err)
	}
	return out, nil
}

// CountMatches implements query.AssetMatchCounter: how many Observables match each of these Assets (none: no entry).
//
// Only Observables whose type a Query that found them tracks count (ADR-0021): the page's matches are looked up in
// org_observable_state on key_hash (PREWHERE, as the Observables overview does), keeping those where a Query in
// queries has a "<query id>:<type>" key.
func (s AssetMatches) CountMatches(
	ctx context.Context,
	orgID string,
	assetIDs []string,
	tracked map[string][]string,
) (map[string]int, error) {
	out := map[string]int{}
	keys := trackedKeys(tracked)
	if len(assetIDs) == 0 || len(keys) == 0 {
		return out, nil
	}
	rows, err := s.conn.Query(ctx, `SELECT toString(asset_id), count()
FROM asset_matches FINAL
WHERE org_id = toUUID(?) AND asset_id IN (?) AND removed = 0
  AND cityHash64(type, value) IN (
    SELECT key_hash FROM org_observable_state FINAL
    PREWHERE key_hash IN (SELECT cityHash64(type, value) FROM asset_matches FINAL
        WHERE org_id = toUUID(?) AND asset_id IN (?) AND removed = 0)
    WHERE org_id = toUUID(?) AND arrayExists(q -> has(?, concat(toString(q), ':', type)), queries))
GROUP BY asset_id`, orgID, assetIDs, orgID, assetIDs, orgID, keys)
	if err != nil {
		return nil, fmt.Errorf("count asset matches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id string
			n  uint64
		)
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("count asset matches: %w", err)
		}
		out[id] = int(n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count asset matches: %w", err)
	}
	return out, nil
}

// AssetsMatching implements query.MatchedAssetIDs: a lookup on the sort key (org_id, type, value).
func (s AssetMatches) AssetsMatching(ctx context.Context, orgID, typ, value string) ([]string, error) {
	rows, err := s.conn.Query(ctx, `SELECT toString(asset_id) FROM asset_matches FINAL
WHERE org_id = toUUID(?) AND type = ? AND value = ? AND removed = 0`, orgID, typ, value)
	if err != nil {
		return nil, fmt.Errorf("assets matching: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("assets matching: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// trackedKeys are "<query id>:<type>" for each Tracked Observable type of each Query, sorted (intel's
// domain.TrackedKeys, the same keys in the same SQL).
func trackedKeys(tracked map[string][]string) []string {
	out := []string{}
	for id, types := range tracked {
		for _, t := range types {
			out = append(out, id+":"+t)
		}
	}
	slices.Sort(out)
	return out
}
