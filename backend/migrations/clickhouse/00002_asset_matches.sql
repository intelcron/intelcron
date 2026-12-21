-- Asset matches (ADR-0021): which Assets each Observable of an Organization matches. Written by the extract step (the
-- Observables new to the Organization) and by the rematch_assets job (only the differences after an Asset change);
-- read with FINAL, which keeps the newest version per match and leaves removed ones out. Holds only ids and
-- Observable values: Asset values, organization names and Labels stay in PostgreSQL. Sorted like
-- org_observable_state, so the matches of an Observable are a primary-key lookup.
--
-- A Go template (ADR-0017, internal/platform/migrate), as 00001_initial.sql.

-- +goose NO TRANSACTION
-- +goose Up
CREATE TABLE IF NOT EXISTS {{.DB}}.asset_matches{{.OnCluster}}
(
    org_id   UUID,
    type     LowCardinality(String),
    value    String,
    asset_id UUID,
    removed  UInt8,
    version  DateTime64(6, 'UTC')
)
ENGINE = {{engine "ReplacingMergeTree(version, removed)"}}
ORDER BY (org_id, type, value, asset_id);

-- +goose Down
DROP TABLE IF EXISTS {{.DB}}.asset_matches{{.OnCluster}} SYNC;
