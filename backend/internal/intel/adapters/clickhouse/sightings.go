// Package clickhouse is the intel context's ClickHouse adapter: Observable sightings (one insert per Run), the
// Observable state tables with one finished row per Observable (ADR-0013) and the current False positive marks
// (ADR-0012).
package clickhouse

import (
	"context"
	"fmt"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/intelcron/intelcron/internal/intel/app/command"
	"github.com/intelcron/intelcron/internal/intel/domain"
)

// Sightings implements command.Sightings.
type Sightings struct{ conn driver.Conn }

var _ command.Sightings = Sightings{}

// NewSightings returns Sightings on conn.
func NewSightings(conn driver.Conn) Sightings { return Sightings{conn: conn} }

const (
	insertSightings = `INSERT INTO observable_sightings
    (org_id, query_id, run_id, type, value, seen_at, extractor, ref)`

	// runHasSightings filters on the sort-key prefix (org_id, query_id); run_id is checked per row.
	runHasSightings = `SELECT count() FROM (SELECT 1 FROM observable_sightings
WHERE org_id = toUUID(?) AND query_id = toUUID(?) AND run_id = toUUID(?) LIMIT 1)`
)

// RunHasSightings implements command.Sightings.
func (s Sightings) RunHasSightings(ctx context.Context, orgID, queryID, runID string) (bool, error) {
	var n uint64
	if err := s.conn.QueryRow(ctx, runHasSightings, orgID, queryID, runID).Scan(&n); err != nil {
		return false, fmt.Errorf("observable sightings: %w", err)
	}
	return n > 0, nil
}

// InsertRun implements command.Sightings: one batch, so one insert per Run.
func (s Sightings) InsertRun(
	ctx context.Context,
	t command.ExtractTarget,
	extractor string,
	observables []domain.Observable,
	refs map[domain.Observable]string,
) error {
	batch, err := s.conn.PrepareBatch(ctx, insertSightings)
	if err != nil {
		return fmt.Errorf("observable sightings: %w", err)
	}
	defer func() { _ = batch.Abort() }()
	seen := t.FetchedAt.UTC().Truncate(time.Millisecond)
	for _, observable := range observables {
		if err := batch.Append(
			t.OrgID,
			t.QueryID,
			t.RunID,
			string(observable.Type),
			observable.Value,
			seen,
			extractor,
			refs[observable],
		); err != nil {
			return fmt.Errorf("observable sightings: %w", err)
		}
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("observable sightings: %w", err)
	}
	return nil
}

// typeNames returns the types as the strings ClickHouse stores.
func typeNames(types []domain.ObservableType) []string {
	out := make([]string, len(types))
	for i, t := range types {
		out[i] = string(t)
	}
	return out
}

// lastSeenBucket is the SQL for an Observable's Last seen bucket (domain.LastSeenBuckets); arguments: the bounds of
// domain.LastSeenBounds.
const lastSeenBucket = `multiIf(last_seen >= ?, '` + domain.LastSeen24h + `', last_seen >= ?, '` + domain.LastSeen7d +
	`', last_seen >= ?, '` + domain.LastSeen30d + `', '` + domain.LastSeenOlder + `')`
