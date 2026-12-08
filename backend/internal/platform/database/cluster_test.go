package database

import (
	"errors"
	"testing"
)

// row stands in for a ClickHouse row of clusterQuery.
type row struct {
	shards, replicas uint64
	err              error
}

func (r row) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*dest[0].(*uint64), *dest[1].(*uint64) = r.shards, r.replicas
	return nil
}

func TestQuorumSettings(t *testing.T) {
	settings, err := quorumSettings("dwh", row{shards: 1, replicas: 3})
	if err != nil {
		t.Fatal(err)
	}
	if settings["insert_quorum"] != uint64(3) || settings["insert_quorum_timeout"] != quorumTimeout {
		t.Errorf("settings = %v, want a quorum of all 3 replicas", settings)
	}

	for _, c := range []struct {
		name   string
		shards uint64
		want   string
	}{
		{"unknown cluster", 0, `ClickHouse cluster "dwh" not found (INTELCRON_CLICKHOUSE_CLUSTER)`},
		{"two shards", 2, `ClickHouse cluster "dwh" has 2 shards; IntelCron needs one shard (ADR-0017)`},
	} {
		_, err := quorumSettings("dwh", row{shards: c.shards, replicas: 4})
		var ce ClusterError
		if !errors.As(err, &ce) || err.Error() != c.want {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}

	if _, err := quorumSettings("dwh", row{err: errors.New("connection refused")}); err == nil {
		t.Error("a failed read: want error")
	}
}
