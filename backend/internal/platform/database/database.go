// Package database opens the PostgreSQL pool and the ClickHouse connection (ADR-0005, ADR-0008) from their
// settings (INTELCRON_POSTGRES_* and INTELCRON_CLICKHOUSE_*, read by platform/config). Connections are lazy: a
// process starts even when a database is down, and /readyz reports it.
package database

import (
	"context"
	"crypto/tls"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/jackc/pgx/v5/pgxpool"
)

// connectTimeout bounds connecting to either database.
const connectTimeout = 5 * time.Second

// Postgres is how to reach PostgreSQL (INTELCRON_POSTGRES_*). Password is a secret: never log it.
type Postgres struct {
	Host     string
	Port     int
	User     string
	Password string
	Database string
	// SSLMode is libpq's sslmode: disable, allow, prefer, require, verify-ca or verify-full.
	SSLMode string
}

// ClickHouse is how to reach ClickHouse (INTELCRON_CLICKHOUSE_*). Password is a secret: never log it.
type ClickHouse struct {
	Host string
	Port int
	// Protocol is "native" (ClickHouse's TCP protocol) or "http" (its HTTP interface, e.g. behind an HTTPS proxy).
	Protocol string
	// Secure connects over TLS and verifies the server's certificate.
	Secure   bool
	User     string
	Password string
	Database string
	// Cluster is the ClickHouse cluster to create the tables on (ON CLUSTER, Replicated engines) and whose replicas
	// every insert waits for (ADR-0017); empty for a single server.
	Cluster string
}

// The ClickHouse protocols.
const (
	ProtocolNative = "native"
	ProtocolHTTP   = "http"
)

// OpenPostgres returns a pgx pool for s. It does not connect until the pool is used.
func OpenPostgres(ctx context.Context, s Postgres) (*pgxpool.Pool, error) {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(s.User, s.Password),
		Host:     net.JoinHostPort(s.Host, strconv.Itoa(s.Port)),
		Path:     "/" + s.Database,
		RawQuery: url.Values{"sslmode": {s.SSLMode}}.Encode(),
	}
	cfg, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		// The error may quote the connection string, which holds the password.
		return nil, fmt.Errorf("postgres settings (INTELCRON_POSTGRES_*) are not valid, e.g. sslmode %q", s.SSLMode)
	}
	cfg.MaxConnLifetime = time.Hour
	cfg.ConnConfig.ConnectTimeout = connectTimeout
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open postgres pool: %w", err)
	}
	return pool, nil
}

// OpenClickHouse returns a ClickHouse connection for s. On a cluster its inserts wait for every replica
// (ADR-0017).
func OpenClickHouse(s ClickHouse) (driver.Conn, error) {
	conn, err := clickhouse.Open(clickhouseOptions(s))
	if err != nil {
		return nil, fmt.Errorf("open clickhouse: %w", err)
	}
	if s.Cluster != "" {
		return &quorumConn{Conn: conn, cluster: s.Cluster}, nil
	}
	return conn, nil
}

// OpenClickHouseDB returns a database/sql handle for s; used by migrations (goose), which add the cluster's quorum
// themselves with [WithQuorum].
func OpenClickHouseDB(s ClickHouse) *sql.DB {
	return clickhouse.OpenDB(clickhouseOptions(s))
}

func clickhouseOptions(s ClickHouse) *clickhouse.Options {
	opts := &clickhouse.Options{
		Addr:        []string{net.JoinHostPort(s.Host, strconv.Itoa(s.Port))},
		Auth:        clickhouse.Auth{Database: s.Database, Username: s.User, Password: s.Password},
		Protocol:    clickhouse.Native,
		DialTimeout: connectTimeout,
	}
	if s.Protocol == ProtocolHTTP {
		opts.Protocol = clickhouse.HTTP
	}
	if s.Secure {
		opts.TLS = &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	}
	return opts
}
