package migrate_test

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/testcontainers/testcontainers-go"
	tcclickhouse "github.com/testcontainers/testcontainers-go/modules/clickhouse"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/network"
	"golang.org/x/sync/errgroup"

	"github.com/intelcron/intelcron/internal/platform/database"
	"github.com/intelcron/intelcron/internal/platform/migrate"
	"github.com/intelcron/intelcron/migrations"
)

// PostgreSQL is the oldest supported version (ADR-0019), so the tests catch a feature it lacks; ClickHouse is the
// version in compose.dev.yaml.
const (
	postgresImage   = "postgres:15.20"
	clickhouseImage = "clickhouse/clickhouse-server:26.8.46.6"
)

// TestRunOnCleanDatabasesTwice applies all migrations to fresh PostgreSQL and ClickHouse containers, then
// again to prove a second run is harmless. Needs Docker; skipped with -short.
func TestRunOnCleanDatabasesTwice(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	pg, err := tcpostgres.Run(
		ctx,
		postgresImage,
		tcpostgres.WithDatabase("intelcron"),
		tcpostgres.WithUsername("intelcron"),
		tcpostgres.WithPassword("intelcron"),
		tcpostgres.BasicWaitStrategies(),
	)
	testcontainers.CleanupContainer(t, pg)
	if err != nil {
		t.Fatalf("start PostgreSQL: %v", err)
	}
	ch, err := tcclickhouse.Run(
		ctx,
		clickhouseImage,
		tcclickhouse.WithDatabase("intelcron"),
		tcclickhouse.WithUsername("intelcron"),
		tcclickhouse.WithPassword("intelcron"),
	)
	testcontainers.CleanupContainer(t, ch)
	if err != nil {
		t.Fatalf("start ClickHouse: %v", err)
	}

	host, err := pg.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pgPort, err := pg.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatal(err)
	}
	// ClickHouse over its HTTP interface, as behind an HTTPS proxy (INTELCRON_CLICKHOUSE_PROTOCOL=http): goose's DDL
	// works there too. The native protocol is tested by cmd/intelcron's tests.
	chPort, err := ch.MappedPort(ctx, "8123/tcp")
	if err != nil {
		t.Fatal(err)
	}

	pool, err := database.OpenPostgres(ctx, database.Postgres{
		Host: host, Port: int(pgPort.Num()), User: "intelcron", Password: "intelcron", Database: "intelcron",
		SSLMode: "disable",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	chSettings := database.ClickHouse{
		Host: host, Port: int(chPort.Num()), Protocol: database.ProtocolHTTP, User: "intelcron", Password: "intelcron",
		Database: "intelcron",
	}
	chDB := database.OpenClickHouseDB(chSettings)
	defer func() { _ = chDB.Close() }()

	log := slog.New(slog.DiscardHandler)
	for run := 1; run <= 2; run++ {
		if err := migrate.Run(ctx, pool, chDB, chSettings, log); err != nil {
			t.Fatalf("migrate run %d: %v", run, err)
		}
	}

	// PostgreSQL: our table (with a UUIDv7 default), River's tables, goose's version.
	var orgID string
	if err := pool.QueryRow(ctx, "INSERT INTO organizations (name) VALUES ('Acme CTI') RETURNING id::text").
		Scan(&orgID); err != nil {
		t.Fatalf("insert organization: %v", err)
	}
	if orgID[14] != '7' {
		t.Errorf("organization id %s is not a UUIDv7", orgID)
	}
	var riverJob, pgVersion int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM pg_tables WHERE tablename = 'river_job'").
		Scan(&riverJob); err != nil ||
		riverJob != 1 {
		t.Errorf("river_job table: count=%d err=%v", riverJob, err)
	}
	pgFiles, _ := fs.Glob(migrations.Postgres, "postgres/*.sql")
	if err := pool.QueryRow(ctx, "SELECT max(version_id) FROM goose_db_version").
		Scan(&pgVersion); err != nil ||
		pgVersion != len(pgFiles) {
		t.Errorf("postgres goose version = %d (err %v), want %d (one per migration file)", pgVersion, err, len(pgFiles))
	}

	// ClickHouse: raw_results exists with the expected sort key; goose version recorded once.
	var sortingKey string
	if err := chDB.QueryRowContext(ctx, `SELECT sorting_key FROM system.tables
		WHERE database = currentDatabase() AND name = 'raw_results'`).
		Scan(&sortingKey); err != nil {
		t.Fatalf("raw_results table: %v", err)
	}
	if sortingKey != "org_id, query_id, run_id, page, idx" {
		t.Errorf("raw_results sorting key = %q", sortingKey)
	}
	var chApplied int
	if err := chDB.QueryRowContext(ctx, "SELECT count() FROM goose_db_version WHERE version_id = 1 AND is_applied").
		Scan(&chApplied); err != nil ||
		chApplied != 1 {
		t.Errorf("clickhouse goose version 1 applied %d times (err %v), want 1", chApplied, err)
	}

	checkRuns(ctx, t, pool, orgID)
	checkObservableState(ctx, t, chDB)
}

// checkRuns: the Run table's rules hold in the database itself (docs/design/run-pipeline.md §2).
func checkRuns(ctx context.Context, t *testing.T, pool *pgxpool.Pool, orgID string) {
	t.Helper()
	var userID, queryID string
	if err := pool.QueryRow(ctx, `INSERT INTO users (org_id, email, display_name, role)
		VALUES ($1, 'ana@example.org', 'Ana', 'analyst') RETURNING id::text`, orgID).
		Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO queries
		(org_id, author_id, name, connector, query_string, schedule_kind, schedule, tracked_types, status)
		VALUES ($1, $2, 'S7', 'shodan', 'port:102', 'preset', 'hourly', ARRAY['ip','port'], 'active')
		RETURNING id::text`, orgID, userID).
		Scan(&queryID); err != nil {
		t.Fatal(err)
	}
	insert := func(scheduled, status, reason string) error {
		var r *string
		if reason != "" {
			r = &reason
		}
		_, err := pool.Exec(
			ctx,
			`INSERT INTO runs (org_id, query_id, scheduled_for, status, error_reason) VALUES ($1, $2, $3, $4, $5)`,
			orgID,
			queryID,
			scheduled,
			status,
			r,
		)
		return err
	}
	if err := insert("2026-11-27T10:00:00Z", "queued", ""); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if err := insert("2026-11-27T11:00:00Z", "queued", ""); err == nil {
		t.Error("a second active Run for the same Query must be refused")
	}
	if err := insert("2026-11-27T10:00:00Z", "succeeded", ""); err == nil {
		t.Error("a second Run for the same Schedule time must be refused")
	}
	if err := insert("2026-11-27T09:00:00Z", "failed", ""); err == nil {
		t.Error("a failed Run needs an error reason")
	}
	if err := insert("2026-11-27T09:00:00Z", "failed", "page 4: timeout after 5 attempts"); err != nil {
		t.Errorf("failed Run with a reason: %v", err)
	}
	var runID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM runs WHERE query_id = $1 AND status = 'queued'`, queryID).
		Scan(&runID); err != nil ||
		runID[14] != '7' {
		t.Errorf("Run id %q is not a UUIDv7 (%v)", runID, err)
	}
}

// checkObservableState: the materialized views are gone (ADR-0013); the state tables have one row per Observable by
// their sort keys. Their contents are written by the extract step (tested in intel and cmd/intelcron).
func checkObservableState(ctx context.Context, t *testing.T, chDB *sql.DB) {
	t.Helper()
	rows, err := chDB.QueryContext(ctx, `SELECT name, engine, sorting_key FROM system.tables
		WHERE database = currentDatabase() AND name IN (
			'query_observables', 'query_observables_mv', 'org_observables', 'org_observables_mv',
			'query_observable_state', 'org_observable_state')
		ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var name, engine, key string
		if err := rows.Scan(&name, &engine, &key); err != nil {
			t.Fatal(err)
		}
		got = append(got, name+" "+engine+" ("+key+")")
	}
	want := "org_observable_state ReplacingMergeTree (org_id, type, value)|" +
		"query_observable_state ReplacingMergeTree (org_id, query_id, type, value)"
	if strings.Join(got, "|") != want {
		t.Errorf("Observable tables: %q, want %q", strings.Join(got, "|"), want)
	}
}

// TestClickHouseOnCluster applies the ClickHouse migrations twice on a two-replica cluster (ADR-0017): every table,
// goose's version table too, is created ON CLUSTER with a Replicated engine, and an insert through
// database.OpenClickHouse waits for a majority of the replicas (here: both). Needs Docker; skipped with -short.
func TestClickHouseOnCluster(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	nw, err := network.New(ctx)
	if err != nil {
		t.Fatalf("create network: %v", err)
	}
	testcontainers.CleanupNetwork(t, nw)
	nodes := make([]*tcclickhouse.ClickHouseContainer, 2)
	var g errgroup.Group
	for i := range nodes {
		g.Go(func() error {
			name := fmt.Sprintf("ch%d", i+1)
			node, err := tcclickhouse.Run(
				ctx,
				clickhouseImage,
				tcclickhouse.WithDatabase("app_intelcron"),
				tcclickhouse.WithUsername("intelcron"),
				tcclickhouse.WithPassword("intelcron"),
				tcclickhouse.WithConfigFile(fmt.Sprintf("testdata/cluster-%d.xml", i+1)),
				network.WithNetwork([]string{name}, nw),
			)
			nodes[i] = node
			return err
		})
	}
	err = g.Wait()
	for _, node := range nodes {
		testcontainers.CleanupContainer(t, node)
	}
	if err != nil {
		t.Fatalf("start ClickHouse: %v", err)
	}
	ch := nodes[0]
	host, err := ch.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := ch.MappedPort(ctx, "8123/tcp")
	if err != nil {
		t.Fatal(err)
	}
	settings := database.ClickHouse{
		Host: host, Port: int(port.Num()), Protocol: database.ProtocolHTTP, User: "intelcron", Password: "intelcron",
		Database: "app_intelcron", Cluster: "intelcron_test",
	}
	chDB := database.OpenClickHouseDB(settings)
	defer func() { _ = chDB.Close() }()

	log := slog.New(slog.DiscardHandler)
	for run := 1; run <= 2; run++ {
		if err := migrate.ClickHouse(ctx, chDB, settings, log); err != nil {
			t.Fatalf("migrate run %d: %v", run, err)
		}
	}

	rows, err := chDB.QueryContext(ctx, `SELECT name, engine FROM system.tables WHERE database = 'app_intelcron'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	tables := 0
	for rows.Next() {
		var name, engine string
		if err := rows.Scan(&name, &engine); err != nil {
			t.Fatal(err)
		}
		tables++
		if !strings.HasPrefix(engine, "Replicated") {
			t.Errorf("table %s: engine %s, want a Replicated engine", name, engine)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if tables != 6 { // five tables and goose_db_version
		t.Errorf("%d tables, want 6", tables)
	}
	var applied int
	if err := chDB.QueryRowContext(ctx, "SELECT count() FROM goose_db_version WHERE version_id = 1 AND is_applied").
		Scan(&applied); err != nil || applied != 1 {
		t.Errorf("goose version 1 applied %d times (err %v), want 1", applied, err)
	}

	// An insert with the quorum of a majority of (here: both) replicas.
	conn, err := database.OpenClickHouse(settings)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	batch, err := conn.PrepareBatch(
		ctx,
		"INSERT INTO false_positives (org_id, type, value, query_id, reason, removed, version)",
	)
	if err != nil {
		t.Fatalf("prepare insert: %v", err)
	}
	if err := batch.Append(
		"019b0000-0000-7000-8000-000000000001", "ip", "192.0.2.1", "00000000-0000-0000-0000-000000000000", "honeypot",
		uint8(0), time.Now().UTC(),
	); err != nil {
		t.Fatal(err)
	}
	if err := batch.Send(); err != nil {
		t.Fatalf("insert with quorum: %v", err)
	}
	var marks uint64
	if err := conn.QueryRow(ctx, "SELECT count() FROM false_positives FINAL").Scan(&marks); err != nil || marks != 1 {
		t.Errorf("false_positives: %d rows (err %v), want 1", marks, err)
	}

	// The same insert over the native protocol, which sends the quorum 'auto' as a string setting.
	nativePort, err := ch.MappedPort(ctx, "9000/tcp")
	if err != nil {
		t.Fatal(err)
	}
	native := settings
	native.Protocol, native.Port = database.ProtocolNative, int(nativePort.Num())
	nativeConn, err := database.OpenClickHouse(native)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = nativeConn.Close() }()
	if err := nativeConn.Exec(
		ctx,
		`INSERT INTO false_positives (org_id, type, value, query_id, reason, removed, version)
		VALUES ('019b0000-0000-7000-8000-000000000001', 'ip', '192.0.2.2',
			'00000000-0000-0000-0000-000000000000', 'honeypot', 0, now64(3))`,
	); err != nil {
		t.Fatalf("native insert with quorum: %v", err)
	}

	// A cluster with another name is refused by ClickHouse at the first DDL ON CLUSTER (here: goose's version table).
	other := settings
	other.Cluster, other.Database = "no_such_cluster", "other_intelcron"
	if err := migrate.ClickHouse(ctx, chDB, other, log); err == nil {
		t.Error("unknown cluster: want error")
	}
}
