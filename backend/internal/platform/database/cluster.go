package database

import (
	"context"
	"database/sql"
	"fmt"
	"sync"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// ADR-0017: on a ClickHouse cluster (one shard, several replicas) an insert returns only once every replica has the
// data, so the next read sees it whichever replica answers; IntelCron reads back what it just wrote (extract reads
// the pages fetch stored, and the state rows of the previous Run). A replica that is down makes inserts fail after
// quorumTimeout, and the job is retried.

// quorumTimeout is how long an insert waits for the replicas (insert_quorum_timeout).
const quorumTimeout = 60_000 // milliseconds

// clusterQuery counts the cluster's shards and replicas.
const clusterQuery = "SELECT uniqExact(shard_num), count() FROM system.clusters WHERE cluster = ?"

// ClusterError reports a ClickHouse cluster that IntelCron cannot use.
type ClusterError struct {
	Cluster string
	Shards  uint64
}

func (e ClusterError) Error() string {
	if e.Shards == 0 {
		return fmt.Sprintf("ClickHouse cluster %q not found (INTELCRON_CLICKHOUSE_CLUSTER)", e.Cluster)
	}
	return fmt.Sprintf("ClickHouse cluster %q has %d shards; IntelCron needs one shard (ADR-0017)", e.Cluster, e.Shards)
}

// quorumSettings returns the settings that make an insert wait for the cluster's replicas, read with row (the result
// of clusterQuery).
func quorumSettings(cluster string, row interface{ Scan(dest ...any) error }) (clickhouse.Settings, error) {
	var shards, replicas uint64
	if err := row.Scan(&shards, &replicas); err != nil {
		return nil, fmt.Errorf("read ClickHouse cluster %q: %w", cluster, err)
	}
	if shards != 1 {
		return nil, ClusterError{Cluster: cluster, Shards: shards}
	}
	return clickhouse.Settings{"insert_quorum": replicas, "insert_quorum_timeout": quorumTimeout}, nil
}

// WithQuorum returns ctx with the insert quorum of s's cluster, for statements on a database/sql handle (migrations);
// ctx itself on a single server.
func WithQuorum(ctx context.Context, db *sql.DB, s ClickHouse) (context.Context, error) {
	if s.Cluster == "" {
		return ctx, nil
	}
	settings, err := quorumSettings(s.Cluster, db.QueryRowContext(ctx, clusterQuery, s.Cluster))
	if err != nil {
		return nil, err
	}
	return clickhouse.Context(ctx, clickhouse.WithSettings(settings)), nil
}

// quorumConn is a connection to a cluster whose inserts (PrepareBatch, Exec) wait for every replica. It reads the
// cluster's replicas on first use, not on open, so a process still starts while ClickHouse is down.
type quorumConn struct {
	driver.Conn

	cluster  string
	mu       sync.Mutex
	settings clickhouse.Settings
}

// quorum returns ctx with the insert quorum. It keeps the ClickHouse options already in ctx (such as external
// tables) but replaces their settings; IntelCron's adapters set none.
func (c *quorumConn) quorum(ctx context.Context) (context.Context, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.settings == nil {
		settings, err := quorumSettings(c.cluster, c.QueryRow(ctx, clusterQuery, c.cluster))
		if err != nil {
			return nil, err
		}
		c.settings = settings
	}
	return clickhouse.Context(ctx, clickhouse.WithSettings(c.settings)), nil
}

// PrepareBatch implements driver.Conn, with the insert quorum.
func (c *quorumConn) PrepareBatch(
	ctx context.Context,
	query string,
	opts ...driver.PrepareBatchOption,
) (driver.Batch, error) {
	ctx, err := c.quorum(ctx)
	if err != nil {
		return nil, err
	}
	batch, err := c.Conn.PrepareBatch(ctx, query, opts...)
	if err != nil {
		return nil, fmt.Errorf("prepare batch: %w", err)
	}
	return batch, nil
}

// Exec implements driver.Conn, with the insert quorum (for INSERT … SELECT).
func (c *quorumConn) Exec(ctx context.Context, query string, args ...any) error {
	ctx, err := c.quorum(ctx)
	if err != nil {
		return err
	}
	if err := c.Conn.Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("exec: %w", err)
	}
	return nil
}
