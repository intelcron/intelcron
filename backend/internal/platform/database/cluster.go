package database

import (
	"context"
	"fmt"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// ADR-0017 (amended 2026-12-16): on a ClickHouse cluster (one shard, several replicas) an insert returns only once a
// majority of the replicas has the data (insert_quorum 'auto'), so a read that reaches one of them sees it; IntelCron
// reads back what it just wrote (extract reads the pages fetch stored, and the state rows of the previous Run). With
// two replicas the majority is both. The quorum is left to the server, so IntelCron needs no access to
// system.clusters. Too few replicas up makes inserts fail after quorumTimeout, and the job is retried.

// quorumTimeout is how long an insert waits for the replicas (insert_quorum_timeout).
const quorumTimeout = 60_000 // milliseconds

// quorumSettings are the settings that make an insert wait for a majority of the cluster's replicas.
var quorumSettings = clickhouse.Settings{"insert_quorum": "auto", "insert_quorum_timeout": quorumTimeout}

// WithQuorum returns ctx with the insert quorum, for statements on a database/sql handle (migrations) to s's
// cluster; ctx itself on a single server.
func WithQuorum(ctx context.Context, s ClickHouse) context.Context {
	if s.Cluster == "" {
		return ctx
	}
	return clickhouse.Context(ctx, clickhouse.WithSettings(quorumSettings))
}

// quorumConn is a connection to a cluster whose inserts (PrepareBatch, Exec) wait for a majority of the replicas.
type quorumConn struct {
	driver.Conn
}

// quorum returns ctx with the insert quorum. It keeps the ClickHouse options already in ctx (such as external
// tables) but replaces their settings; IntelCron's adapters set none.
func quorum(ctx context.Context) context.Context {
	return clickhouse.Context(ctx, clickhouse.WithSettings(quorumSettings))
}

// PrepareBatch implements driver.Conn, with the insert quorum.
func (c quorumConn) PrepareBatch(
	ctx context.Context,
	query string,
	opts ...driver.PrepareBatchOption,
) (driver.Batch, error) {
	batch, err := c.Conn.PrepareBatch(quorum(ctx), query, opts...)
	if err != nil {
		return nil, fmt.Errorf("prepare batch: %w", err)
	}
	return batch, nil
}

// Exec implements driver.Conn, with the insert quorum (for INSERT … SELECT).
func (c quorumConn) Exec(ctx context.Context, query string, args ...any) error {
	if err := c.Conn.Exec(quorum(ctx), query, args...); err != nil {
		return fmt.Errorf("exec: %w", err)
	}
	return nil
}
