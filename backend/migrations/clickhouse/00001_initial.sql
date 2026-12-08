-- IntelCron's ClickHouse schema (ADR-0005, ADR-0012, ADR-0013): raw Results, all Observable data and the current
-- False positive marks. Squashed from the prototype's migrations on 2026-12-08, before the first deployment.
--
-- A Go template (ADR-0017, internal/platform/migrate): .DB is the database (INTELCRON_CLICKHOUSE_DATABASE); on a
-- cluster (INTELCRON_CLICKHOUSE_CLUSTER) .OnCluster adds ON CLUSTER and engine gives the Replicated variant.

-- +goose NO TRANSACTION
-- +goose Up

-- Raw Results: every Result of a Run as raw JSON, written per fetched page (docs/design/run-pipeline.md).
CREATE TABLE IF NOT EXISTS {{.DB}}.raw_results{{.OnCluster}}
(
    org_id     UUID,
    query_id   UUID,
    run_id     UUID,
    page       UInt32,
    idx        UInt32,
    connector  LowCardinality(String),
    schema     LowCardinality(String),
    fetched_at DateTime64(3, 'UTC'),
    raw        String CODEC(ZSTD(3))
)
ENGINE = {{engine "MergeTree"}}
PARTITION BY toYYYYMM(fetched_at)
ORDER BY (org_id, query_id, run_id, page, idx);

-- Observable sightings: one row per unique Observable per complete Run, append only, the source of truth
-- (docs/design/run-pipeline.md §4–5). Written once per Run by extract. Ordered for reads per Query (filter on org_id,
-- query_id first); monthly partitions for retention/GDPR.
CREATE TABLE IF NOT EXISTS {{.DB}}.observable_sightings{{.OnCluster}}
(
    org_id    UUID,
    query_id  UUID,
    run_id    UUID,
    type      LowCardinality(String),
    value     String,
    seen_at   DateTime64(3, 'UTC'),
    extractor LowCardinality(String),
    -- Where on the platform the Observable was seen (urlscan: the scan id); empty when the platform has no page.
    ref       String DEFAULT ''
)
ENGINE = {{engine "MergeTree"}}
PARTITION BY toYYYYMM(seen_at)
ORDER BY (org_id, query_id, type, value, seen_at);

-- ADR-0013: one finished row per Observable, written by the extract step for the Observables of each complete Run,
-- read with FINAL (the newest version per key). key_hash lets reads join on one number instead of (type, value).
--
-- Per Query: no lock needed, as a Query's Runs are extracted one at a time and in order. The version is the Run's
-- fetch time, so a retried Run writes identical rows.
CREATE TABLE IF NOT EXISTS {{.DB}}.query_observable_state{{.OnCluster}}
(
    org_id     UUID,
    query_id   UUID,
    type       LowCardinality(String),
    value      String,
    first_seen DateTime64(3, 'UTC'),
    last_seen  DateTime64(3, 'UTC'),
    first_run  UUID,
    last_run   UUID,
    runs_seen  UInt32,
    version    DateTime64(3, 'UTC'),
    key_hash   UInt64 MATERIALIZED cityHash64(type, value),
    -- The ref of the last sighting (observable_sightings.ref).
    last_ref   String DEFAULT ''
)
ENGINE = {{engine "ReplacingMergeTree(version)"}}
ORDER BY (org_id, query_id, type, value);

-- Per Organization (the Observables overview): written under a PostgreSQL advisory lock per Organization, with
-- PostgreSQL's clock_timestamp() as version.
CREATE TABLE IF NOT EXISTS {{.DB}}.org_observable_state{{.OnCluster}}
(
    org_id     UUID,
    type       LowCardinality(String),
    value      String,
    first_seen DateTime64(3, 'UTC'),
    last_seen  DateTime64(3, 'UTC'),
    queries    Array(UUID),
    n_queries  UInt16,
    version    DateTime64(6, 'UTC'),
    key_hash   UInt64 MATERIALIZED cityHash64(type, value)
)
ENGINE = {{engine "ReplacingMergeTree(version)"}}
ORDER BY (org_id, type, value);

-- Current False positive marks (ADR-0012), without personal data: who and the note stay in PostgreSQL
-- (false_positive_changes). Insert-only: every mark, change and unmark is a new row with the change's time as
-- version; reads use FINAL, which keeps the newest version per mark and leaves removed ones out. Sorted like
-- org_observable_state, so the marks of an Observable are a primary-key lookup.
CREATE TABLE IF NOT EXISTS {{.DB}}.false_positives{{.OnCluster}}
(
    org_id   UUID,
    type     LowCardinality(String),
    value    String,
    -- The Query of a Query mark; the zero UUID for a mark for the whole Organization.
    query_id UUID,
    reason   LowCardinality(String),
    removed  UInt8,
    version  DateTime64(6, 'UTC')
)
ENGINE = {{engine "ReplacingMergeTree(version, removed)"}}
ORDER BY (org_id, type, value, query_id);

-- +goose Down
DROP TABLE IF EXISTS {{.DB}}.false_positives{{.OnCluster}} SYNC;
DROP TABLE IF EXISTS {{.DB}}.org_observable_state{{.OnCluster}} SYNC;
DROP TABLE IF EXISTS {{.DB}}.query_observable_state{{.OnCluster}} SYNC;
DROP TABLE IF EXISTS {{.DB}}.observable_sightings{{.OnCluster}} SYNC;
DROP TABLE IF EXISTS {{.DB}}.raw_results{{.OnCluster}} SYNC;
