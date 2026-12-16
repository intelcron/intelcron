package database

import (
	"context"
	"testing"
)

func TestWithQuorum(t *testing.T) {
	ctx := context.Background()
	if got := WithQuorum(ctx, ClickHouse{}); got != ctx {
		t.Error("single server: want ctx unchanged")
	}
	if got := WithQuorum(ctx, ClickHouse{Cluster: "dwh"}); got == ctx {
		t.Error("cluster: want ctx with the insert quorum")
	}
	if quorumSettings["insert_quorum"] != "auto" || quorumSettings["insert_quorum_timeout"] != quorumTimeout {
		t.Errorf("settings = %v, want a majority quorum ('auto') with a 60 s timeout", quorumSettings)
	}
}
