// Package migrate applies all database migrations (ADR-0008): PostgreSQL (goose), River's own tables
// (rivermigrate) and ClickHouse (goose; its files are templates for the database and an optional cluster, ADR-0017).
// The whole run holds a PostgreSQL advisory lock, so pods that start at the same time migrate once. Running it again
// is harmless.
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/intelcron/intelcron/internal/platform/database"
	"github.com/intelcron/intelcron/internal/platform/logging"
	"github.com/intelcron/intelcron/migrations"
)

// lockID is the advisory lock key for migrations: "intelcro" (the first 8 bytes of "intelcron") as an int64.
const lockID int64 = 0x696e74656c63726f

// Run applies all pending migrations; clickhouseDB is a handle for ch (database.OpenClickHouseDB).
func Run(
	ctx context.Context,
	pool *pgxpool.Pool,
	clickhouseDB *sql.DB,
	ch database.ClickHouse,
	log *slog.Logger,
) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	defer conn.Release()

	log.InfoContext(ctx, "waiting for the migration lock")
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockID); err != nil {
		return fmt.Errorf("take migration lock: %w", err)
	}
	defer func() {
		if _, err := conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", lockID); err != nil {
			log.LogAttrs(ctx, slog.LevelError, "release migration lock", slog.Any(logging.KeyError, err))
		}
	}()

	pgDB := stdlib.OpenDBFromPool(pool)
	defer func() { _ = pgDB.Close() }()
	if err := gooseUp(ctx, goose.DialectPostgres, pgDB, migrations.Postgres, "postgres", log); err != nil {
		return err
	}

	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return fmt.Errorf("river migrations: %w", err)
	}
	res, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return fmt.Errorf("river migrations: %w", err)
	}
	for _, v := range res.Versions {
		log.LogAttrs(ctx, slog.LevelInfo, "migration applied",
			slog.String("database", "postgres"), slog.String("source", "river"), slog.Int("version", v.Version))
	}

	return ClickHouse(ctx, clickhouseDB, ch, log)
}

// ClickHouse applies the pending ClickHouse migrations to db, a handle for s, without the PostgreSQL lock (Run takes
// it): the migration files are templates filled in for s's database and cluster (ADR-0017).
func ClickHouse(ctx context.Context, db *sql.DB, s database.ClickHouse, log *slog.Logger) error {
	files, err := renderClickHouse(s)
	if err != nil {
		return err
	}
	store, err := gooseStore(s)
	if err != nil {
		return fmt.Errorf("clickhouse migrations: %w", err)
	}
	ctx, err = database.WithQuorum(ctx, db, s)
	if err != nil {
		return fmt.Errorf("clickhouse migrations: %w", err)
	}
	return gooseUp(ctx, goose.DialectCustom, db, files, "clickhouse", log, goose.WithStore(store))
}

func gooseUp(
	ctx context.Context,
	dialect goose.Dialect,
	db *sql.DB,
	files fs.FS,
	dir string,
	log *slog.Logger,
	opts ...goose.ProviderOption,
) error {
	sub, err := fs.Sub(files, dir)
	if err != nil {
		return fmt.Errorf("open %s migrations: %w", dir, err)
	}
	provider, err := goose.NewProvider(dialect, db, sub, opts...)
	if err != nil {
		return fmt.Errorf("%s migrations: %w", dir, err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("%s migrations: %w", dir, err)
	}
	for _, r := range results {
		log.LogAttrs(ctx, slog.LevelInfo, "migration applied",
			slog.String("database", dir),
			slog.Int64("version", r.Source.Version),
			slog.String("file", r.Source.Path),
			slog.Int64(logging.KeyDurationMS, r.Duration.Milliseconds()),
		)
	}
	if len(results) == 0 {
		log.LogAttrs(ctx, slog.LevelInfo, "migrations up to date", slog.String("database", dir))
	}
	return nil
}
