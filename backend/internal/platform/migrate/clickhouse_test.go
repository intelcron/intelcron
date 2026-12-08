package migrate

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/intelcron/intelcron/internal/platform/database"
)

// TestRenderClickHouse fills in the migrations for a single server and for a cluster (ADR-0017).
func TestRenderClickHouse(t *testing.T) {
	single := render(t, database.ClickHouse{Database: "app_intelcron"})
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS `app_intelcron`.raw_results\n",
		"ENGINE = MergeTree\n",
		"ENGINE = ReplacingMergeTree(version, removed)\n",
		"DROP TABLE IF EXISTS `app_intelcron`.raw_results SYNC;",
	} {
		if !strings.Contains(single, want) {
			t.Errorf("single server: no %q", want)
		}
	}
	for _, unwanted := range []string{"ON CLUSTER", "Replicated", "{{"} {
		if strings.Contains(single, unwanted) {
			t.Errorf("single server: has %q", unwanted)
		}
	}

	cluster := render(t, database.ClickHouse{Database: "app_intelcron", Cluster: "dwh-cluster"})
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS `app_intelcron`.false_positives ON CLUSTER `dwh-cluster`\n",
		"ENGINE = ReplicatedMergeTree\n",
		"ENGINE = ReplicatedReplacingMergeTree(version)\n",
		"ENGINE = ReplicatedReplacingMergeTree(version, removed)\n",
		"DROP TABLE IF EXISTS `app_intelcron`.raw_results ON CLUSTER `dwh-cluster` SYNC;",
	} {
		if !strings.Contains(cluster, want) {
			t.Errorf("cluster: no %q", want)
		}
	}
	// Every table and every engine follows the settings: none is left unqualified or unreplicated.
	if n, m := strings.Count(cluster, "CREATE TABLE"), strings.Count(cluster, "ON CLUSTER `dwh-cluster`\n"); n != m {
		t.Errorf("cluster: %d CREATE TABLE statements, %d ON CLUSTER", n, m)
	}
	if n, m := strings.Count(cluster, "ENGINE = "), strings.Count(cluster, "ENGINE = Replicated"); n != m {
		t.Errorf("cluster: %d engines, %d Replicated", n, m)
	}
}

// TestVersionTable checks goose's version table: qualified, and on a cluster replicated.
func TestVersionTable(t *testing.T) {
	q := versionTable{onCluster: " ON CLUSTER `dwh`", engine: "ReplicatedMergeTree"}
	got := q.CreateTable("`app_intelcron`.goose_db_version")
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS `app_intelcron`.goose_db_version ON CLUSTER `dwh` (",
		"ENGINE = ReplicatedMergeTree\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("CreateTable = %q, want %q in it", got, want)
		}
	}
}

func TestQuote(t *testing.T) {
	if got, want := quote("a`b\\c"), "`a\\`b\\\\c`"; got != want {
		t.Errorf("quote = %s, want %s", got, want)
	}
}

// render returns every rendered ClickHouse migration for s, joined, without comments.
func render(t *testing.T, s database.ClickHouse) string {
	t.Helper()
	files, err := renderClickHouse(s)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	err = fs.WalkDir(files, ".", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, path)
		for line := range strings.Lines(string(data)) {
			if !strings.HasPrefix(strings.TrimSpace(line), "--") || strings.Contains(line, "+goose") {
				b.WriteString(line)
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}
