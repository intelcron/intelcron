-- Asset generations (ADR-0021): every Asset change that can change matches bumps the Organization's generation in
-- the same transaction and queues a rematch_assets job for it; matched_generation is the newest generation whose
-- rescan finished, so the Assets page can say when one is pending.

-- +goose Up
CREATE TABLE asset_generations (
    org_id             uuid        PRIMARY KEY REFERENCES organizations (id),
    generation         bigint      NOT NULL DEFAULT 1,
    matched_generation bigint      NOT NULL DEFAULT 0,
    changed_at         timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE asset_generations;
