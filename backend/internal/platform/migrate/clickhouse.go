package migrate

import (
	"bytes"
	"fmt"
	"io/fs"
	"strings"
	"testing/fstest"
	"text/template"

	"github.com/pressly/goose/v3/database"

	platformdb "github.com/intelcron/intelcron/internal/platform/database"
	"github.com/intelcron/intelcron/migrations"
)

// templateData fills in a ClickHouse migration (ADR-0017):
//
//	CREATE TABLE IF NOT EXISTS {{.DB}}.raw_results{{.OnCluster}} (…) ENGINE = {{engine "MergeTree"}}
//
// gives `intelcron`.raw_results … MergeTree on a single server, and `intelcron`.raw_results ON CLUSTER `dwh` …
// ReplicatedMergeTree on a cluster. Replicated engines take no arguments: the server's default replica path and name
// apply (/clickhouse/tables/{uuid}/{shard}, {replica}).
type templateData struct {
	// DB is the quoted database name.
	DB string
	// OnCluster is " ON CLUSTER `name`", or empty on a single server.
	OnCluster string
}

// newTemplateData returns the template data for s.
func newTemplateData(s platformdb.ClickHouse) templateData {
	d := templateData{DB: quote(s.Database)}
	if s.Cluster != "" {
		d.OnCluster = " ON CLUSTER " + quote(s.Cluster)
	}
	return d
}

// engine returns the table engine for s: on a cluster its Replicated variant.
func engine(s platformdb.ClickHouse, name string) string {
	if s.Cluster != "" {
		return "Replicated" + name
	}
	return name
}

// quote returns name as a ClickHouse identifier in backticks (config allows no quotes in it; escaped all the same).
func quote(name string) string {
	return "`" + strings.NewReplacer(`\`, `\\`, "`", "\\`").Replace(name) + "`"
}

// renderClickHouse returns the ClickHouse migrations filled in for s, under clickhouse/ as in migrations.ClickHouse.
func renderClickHouse(s platformdb.ClickHouse) (fs.FS, error) {
	data := newTemplateData(s)
	funcs := template.FuncMap{"engine": func(name string) string { return engine(s, name) }}
	out := fstest.MapFS{}
	err := fs.WalkDir(migrations.ClickHouse, ".", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		src, err := fs.ReadFile(migrations.ClickHouse, path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		t, err := template.New(path).Funcs(funcs).Option("missingkey=error").Parse(string(src))
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		var b bytes.Buffer
		if err := t.Execute(&b, data); err != nil {
			return fmt.Errorf("fill in %s: %w", path, err)
		}
		out[path] = &fstest.MapFile{Data: b.Bytes(), Mode: 0o444}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("clickhouse migrations: %w", err)
	}
	return out, nil
}

// gooseStore returns goose's version table for s: {{.DB}}.goose_db_version, on a cluster created ON CLUSTER as a
// ReplicatedMergeTree, so every replica knows which migrations ran.
func gooseStore(s platformdb.ClickHouse) (database.Store, error) {
	data := newTemplateData(s)
	store, err := database.NewStoreFromQuerier(
		data.DB+".goose_db_version",
		versionTable{onCluster: data.OnCluster, engine: engine(s, "MergeTree")},
	)
	if err != nil {
		return nil, fmt.Errorf("goose version table: %w", err)
	}
	return store, nil
}

// versionTable is goose's ClickHouse version table, as goose's own ClickHouse dialect has it, plus the cluster.
type versionTable struct {
	onCluster, engine string
}

func (v versionTable) CreateTable(table string) string {
	return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s%s (
    version_id Int64,
    is_applied UInt8,
    date Date DEFAULT now(),
    tstamp DateTime DEFAULT now()
)
ENGINE = %s
ORDER BY (version_id)`, table, v.onCluster, v.engine)
}

func (versionTable) InsertVersion(table string) string {
	return "INSERT INTO " + table + " (version_id, is_applied) VALUES ($1, $2)"
}

// DeleteVersion is a mutation; on a Replicated table it reaches every replica without ON CLUSTER.
func (versionTable) DeleteVersion(table string) string {
	return "ALTER TABLE " + table + " DELETE WHERE version_id = $1 SETTINGS mutations_sync = 2"
}

func (versionTable) GetMigrationByVersion(table string) string {
	return "SELECT tstamp, is_applied FROM " + table + " WHERE version_id = $1 ORDER BY tstamp DESC LIMIT 1"
}

func (versionTable) ListMigrations(table string) string {
	return "SELECT version_id, is_applied FROM " + table + " ORDER BY version_id DESC"
}

func (versionTable) GetLatestVersion(table string) string {
	return "SELECT max(version_id) FROM " + table
}
