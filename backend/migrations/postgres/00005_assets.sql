-- Assets: what the Organization owns, for matching Observables against (docs/PRODUCT.md: Asset; ADR-0021).

-- +goose Up
CREATE TABLE assets (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id       uuid        NOT NULL REFERENCES organizations (id),
    type         text        NOT NULL CHECK (type IN ('ip', 'ip-range', 'domain')),
    -- Canonical: the IP, "start-end" for a range, the lower-case domain without a trailing dot.
    value        text        NOT NULL CHECK (length(value) BETWEEN 1 AND 300),
    -- The addresses an IP or IP range covers (both the IP itself for an IP); NULL for a domain. One family,
    -- start <= end (checked in the app).
    range_start  inet,
    range_end    inet,
    organization text        NOT NULL CHECK (length(btrim(organization)) BETWEEN 1 AND 200),
    description  text        NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
    labels       text[]      NOT NULL DEFAULT '{}',
    silenced     boolean     NOT NULL DEFAULT false,
    -- When the current value was set: an Asset hit Alert only for Runs that started after it.
    value_since  timestamptz NOT NULL DEFAULT now(),
    created_by   uuid        NOT NULL REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_by   uuid        NOT NULL REFERENCES users (id),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CHECK ((type = 'domain') = (range_start IS NULL)),
    CHECK ((range_start IS NULL) = (range_end IS NULL))
);
CREATE UNIQUE INDEX assets_org_type_value_key ON assets (org_id, type, value);
CREATE INDEX assets_org_range_idx ON assets (org_id, range_start, range_end) WHERE range_start IS NOT NULL;
CREATE INDEX assets_labels_idx ON assets USING gin (labels);

-- +goose Down
DROP TABLE assets;
