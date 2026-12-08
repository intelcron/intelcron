// Package migrations embeds the database migrations (goose, ADR-0008). Never edit an applied migration;
// add a new one.
//
//   - postgres/: transactional; run under an advisory lock by `intelcron migrate`.
//   - clickhouse/: not transactional; every statement safe to repeat (IF NOT EXISTS), later changes one small change
//     per file. Go templates for the database and an optional cluster (ADR-0017): name every table {{.DB}}.name,
//     put {{.OnCluster}} after it in DDL and write engines as {{engine "MergeTree"}}.
package migrations

import "embed"

// Postgres holds postgres/*.sql.
//
//go:embed postgres/*.sql
var Postgres embed.FS

// ClickHouse holds clickhouse/*.sql.
//
//go:embed clickhouse/*.sql
var ClickHouse embed.FS
