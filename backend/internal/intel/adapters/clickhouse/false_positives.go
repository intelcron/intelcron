package clickhouse

import (
	"context"
	"fmt"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/intelcron/intelcron/internal/intel/app/command"
	"github.com/intelcron/intelcron/internal/intel/domain"
)

// FalsePositives writes the current False positive marks (ADR-0012): every change is a new row in
// false_positives; implements command.MarkIndex.
type FalsePositives struct{ conn driver.Conn }

var _ command.MarkIndex = FalsePositives{}

// NewFalsePositives returns FalsePositives on the same connection as s.
func NewFalsePositives(conn driver.Conn) FalsePositives { return FalsePositives{conn: conn} }

const insertFalsePositives = `INSERT INTO false_positives (org_id, type, value, query_id, reason, removed, version)`

// WriteMarks implements command.MarkIndex: one insert for all changes. Writing the same change again is
// harmless: same key and version, so ReplacingMergeTree keeps one.
func (s FalsePositives) WriteMarks(ctx context.Context, changes []domain.MarkChange) error {
	if len(changes) == 0 {
		return nil
	}
	batch, err := s.conn.PrepareBatch(ctx, insertFalsePositives)
	if err != nil {
		return fmt.Errorf("false positives: %w", err)
	}
	defer func() { _ = batch.Abort() }()
	for _, c := range changes {
		queryID := c.QueryID
		if queryID == "" {
			queryID = zeroUUID
		}
		var removed uint8
		if c.Removed {
			removed = 1
		}
		if err := batch.Append(
			c.OrgID,
			string(c.Observable.Type),
			c.Observable.Value,
			queryID,
			string(c.Reason),
			removed,
			c.Version.UTC(),
		); err != nil {
			return fmt.Errorf("false positives: %w", err)
		}
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("false positives: %w", err)
	}
	return nil
}
