-- IntelCron's PostgreSQL schema (ADR-0005): metadata, Run state, rate limits, the history of False positive marks,
-- Alerts and their deliveries. River's job tables come from River's own migrations (`intelcron migrate`). Every table
-- carries org_id (ADR-0010): one Organization per instance in the MVP, multi-tenant-ready. Squashed from the
-- prototype's migrations on 2026-12-08, before the first deployment.

-- +goose Up

-- uuidv7() is built in from PostgreSQL 18; PostgreSQL 15 to 17 get this stand-in (ADR-0019). It sets the first
-- 48 bits of a random version 4 UUID to the Unix time in milliseconds and the version to 7. Unlike the built-in
-- one it is not ordered within one millisecond, which a primary key does not need.
-- +goose StatementBegin
DO $do$
BEGIN
    IF to_regprocedure('uuidv7()') IS NULL THEN
        CREATE FUNCTION uuidv7() RETURNS uuid LANGUAGE sql VOLATILE PARALLEL SAFE AS $fn$
            SELECT encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid())
                PLACING substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
                FROM 1 FOR 6), 52, 1), 53, 1), 'hex')::uuid
        $fn$;
    END IF;
END
$do$;
-- +goose StatementEnd

-- Organizations: the tenant (docs/PRODUCT.md).
CREATE TABLE organizations (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    name       text        NOT NULL CHECK (length(btrim(name)) > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Identity (ADR-0010): users, server-side sessions, one-time password setup tokens, failed sign-in attempts for rate
-- limiting, and single sign-on in progress. Tokens, OIDC state and browser binding are stored only as SHA-256 hashes.
CREATE TABLE users (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id        uuid        NOT NULL REFERENCES organizations (id),
    email         text        NOT NULL CHECK (email = lower(btrim(email)) AND email LIKE '%_@_%'),
    display_name  text        NOT NULL CHECK (length(btrim(display_name)) > 0),
    role          text        NOT NULL CHECK (role IN ('admin', 'analyst', 'viewer')),
    -- PHC-formatted Argon2id hash; NULL until the user sets a password (or for SSO-only users).
    password_hash text,
    active        boolean     NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    -- The identity provider's subject (`sub`) the user signs in with over SSO.
    oidc_subject  text        CHECK (length(oidc_subject) BETWEEN 1 AND 255),
    UNIQUE (org_id, email)
);
CREATE UNIQUE INDEX users_org_oidc_subject_key ON users (org_id, oidc_subject) WHERE oidc_subject IS NOT NULL;

CREATE TABLE sessions (
    token_hash   bytea       PRIMARY KEY,
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    org_id       uuid        NOT NULL REFERENCES organizations (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    -- Absolute end (7 days after sign-in); the idle limit (8 hours) is checked against last_seen_at.
    expires_at   timestamptz NOT NULL
);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);

-- A one-time password setup link: an invitation (a new user sets their first password) or a password reset started
-- by an Admin.
CREATE TABLE password_setup_tokens (
    token_hash bytea       PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    purpose    text        NOT NULL CHECK (purpose IN ('invite', 'reset'))
);
CREATE INDEX password_setup_tokens_user_id_idx ON password_setup_tokens (user_id);

CREATE TABLE sign_in_failures (
    id        bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email     text        NOT NULL,
    client_ip inet        NOT NULL,
    failed_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sign_in_failures_email_idx ON sign_in_failures (email, failed_at);
CREATE INDEX sign_in_failures_ip_idx ON sign_in_failures (client_ip, failed_at);

-- SSO sign-ins in progress, kept for 10 minutes so any API server can finish them.
CREATE TABLE oidc_sign_ins (
    state_hash    bytea       PRIMARY KEY,
    -- Hash of a random value in a cookie of the browser that started the sign-in (login CSRF protection).
    browser_hash  bytea       NOT NULL,
    nonce         text        NOT NULL,
    -- PKCE code verifier (RFC 7636); useless without the authorization code, deleted when used or expired.
    code_verifier text        NOT NULL,
    return_url    text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL
);
CREATE INDEX oidc_sign_ins_expires_at_idx ON oidc_sign_ins (expires_at);

-- Connectors per Organization (ADR-0010, docs/PRODUCT.md): enabled or not, and API keys entered in the UI. Keys are
-- stored only encrypted (AES-256-GCM with INTELCRON_SECRET_KEY, bound to Organization, Connector and user); key_id
-- says which master key encrypted them, so the master key can be rotated. Keys from environment variables (e.g.
-- SHODAN_API_KEY) are never stored.
CREATE TABLE connector_settings (
    org_id     uuid        NOT NULL REFERENCES organizations (id),
    connector  text        NOT NULL CHECK (connector IN ('shodan', 'censys', 'urlscan', 'virustotal')),
    enabled    boolean     NOT NULL,
    updated_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, connector)
);

CREATE TABLE connector_api_keys (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id     uuid        NOT NULL REFERENCES organizations (id),
    connector  text        NOT NULL CHECK (connector IN ('shodan', 'censys', 'urlscan', 'virustotal')),
    -- NULL: the Organization key; else the user's personal key.
    user_id    uuid        REFERENCES users (id) ON DELETE CASCADE,
    ciphertext bytea       NOT NULL,
    key_id     text        NOT NULL,
    last4      text        NOT NULL CHECK (length(last4) BETWEEN 1 AND 4),
    set_by     uuid        REFERENCES users (id) ON DELETE SET NULL,
    set_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE NULLS NOT DISTINCT (org_id, connector, user_id)
);

-- Rate limit per Connector, shared by every API server and worker (docs/design/run-pipeline.md §3): each platform
-- call takes the next time slot here. A 429 or timeout pauses all callers and adds a penalty that shrinks again on
-- success. Starting intervals: Shodan and Censys 1 s, urlscan 2 s, VirusTotal 15 s (4 per minute, its free plan).
-- Platform-wide, not per Organization: the platforms limit per key/IP.
CREATE TABLE connector_limits (
    connector    text        PRIMARY KEY CHECK (connector IN ('shodan', 'censys', 'urlscan', 'virustotal')),
    interval_ms  int         NOT NULL CHECK (interval_ms > 0),
    next_slot    timestamptz NOT NULL DEFAULT now(),
    paused_until timestamptz NOT NULL DEFAULT now(),
    penalty_ms   int         NOT NULL DEFAULT 0 CHECK (penalty_ms >= 0)
);
INSERT INTO connector_limits (connector, interval_ms) VALUES
    ('shodan', 1000), ('censys', 1000), ('urlscan', 2000), ('virustotal', 15000);

-- An idempotency marker for Test searches (ADR-0009): a repeated Idempotency-Key within 24 hours is refused, so a
-- retried request never spends quota twice. No Results are stored (docs/PRODUCT.md: Test search).
CREATE TABLE test_search_requests (
    org_id          uuid        NOT NULL REFERENCES organizations (id),
    user_id         uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    idempotency_key text        NOT NULL CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, user_id, idempotency_key)
);
CREATE INDEX test_search_requests_created_at_idx ON test_search_requests (created_at);

-- When IntelCron last called a Connector's platform for an Organization: a Run's fetch or a Test search (key checks
-- do not count). Shown as "Last used" on the Connectors page; written by collection, which makes those calls.
CREATE TABLE connector_usage (
    org_id       uuid        NOT NULL REFERENCES organizations (id),
    connector    text        NOT NULL CHECK (connector IN ('shodan', 'censys', 'urlscan', 'virustotal')),
    last_used_at timestamptz NOT NULL,
    PRIMARY KEY (org_id, connector)
);

-- Folders (docs/PRODUCT.md: Folder): Organization-wide and nestable; a Query or Unified view sits in at most one.
CREATE TABLE folders (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id     uuid        NOT NULL REFERENCES organizations (id),
    parent_id  uuid        REFERENCES folders (id) ON DELETE RESTRICT,
    name       text        NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 100),
    created_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
-- Folder names are unique per parent (case-insensitive); top-level Folders share the all-zero parent.
CREATE UNIQUE INDEX folders_name_key
    ON folders (org_id, coalesce(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name));

-- Queries (monitoring context, docs/PRODUCT.md: Query): a saved search on one Connector with its Schedule. Deleting
-- one is a soft delete: it is paused and marked deleted, leaves every list and cannot be opened, while its
-- Observables, Runs, Alert rules, Events and False positive marks stay. It cannot be restored.
CREATE TABLE queries (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id        uuid        NOT NULL REFERENCES organizations (id),
    author_id     uuid        NOT NULL REFERENCES users (id),
    name          text        NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    connector     text        NOT NULL CHECK (connector IN ('shodan', 'censys', 'urlscan', 'virustotal')),
    query_string  text        NOT NULL CHECK (length(btrim(query_string)) BETWEEN 1 AND 2000),
    schedule_kind text        NOT NULL CHECK (schedule_kind IN ('preset', 'cron')),
    schedule      text        NOT NULL,
    tracked_types text[]      NOT NULL CHECK (cardinality(tracked_types) > 0
                                  AND tracked_types <@ ARRAY['ip', 'domain', 'url', 'hash', 'asn', 'port']),
    labels        text[]      NOT NULL DEFAULT '{}',
    folder_id     uuid        REFERENCES folders (id) ON DELETE SET NULL,
    status        text        NOT NULL CHECK (status IN ('active', 'paused')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    -- The next Run time, kept by the scheduler from the Schedule.
    next_run_at   timestamptz,
    -- The most Results one Run fetches (docs/PRODUCT.md: Max results).
    max_results   int         NOT NULL DEFAULT 100 CHECK (max_results BETWEEN 1 AND 10000),
    -- Labels only, no effect on Runs, Observables or Alerts.
    confidence    text        NOT NULL DEFAULT 'medium' CHECK (confidence IN ('low', 'medium', 'high')),
    tlp           text        NOT NULL DEFAULT 'amber'
                              CHECK (tlp IN ('clear', 'green', 'amber', 'amber-strict', 'red')),
    is_deleted    boolean     NOT NULL DEFAULT false,
    deleted_at    timestamptz,
    deleted_by    uuid        REFERENCES users (id),
    -- Plain text of at most 2,000 characters (checked by the API), line breaks kept; empty when there is none.
    description   text        NOT NULL DEFAULT '',
    CONSTRAINT queries_deleted CHECK (is_deleted = (deleted_at IS NOT NULL) AND (NOT is_deleted OR status = 'paused'))
);
CREATE INDEX queries_org_created_idx ON queries (org_id, created_at DESC);
CREATE INDEX queries_folder_idx ON queries (folder_id);
CREATE INDEX queries_labels_idx ON queries USING gin (labels);
-- The scheduler's lookup: active Queries whose next Run is due.
CREATE INDEX queries_due_idx ON queries (next_run_at) WHERE status = 'active';

-- Runs (docs/design/run-pipeline.md §2): one execution of a Query, its state and per-page checkpoints, owned by
-- monitoring (ADR-0007). The scheduler inserts a Run as queued; fetch, extract and complete move it on. Only complete
-- Runs count: a failed Run (partial or not) is never extracted (docs/PRODUCT.md: Run).
CREATE TABLE runs (
    id                 uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id             uuid        NOT NULL REFERENCES organizations (id),
    query_id           uuid        NOT NULL REFERENCES queries (id) ON DELETE RESTRICT,
    -- The Schedule time this Run is for (or the moment of "Run now").
    scheduled_for      timestamptz NOT NULL,
    status             text        NOT NULL DEFAULT 'queued'
                       CHECK (status IN ('queued', 'fetching', 'extracting', 'succeeded', 'failed', 'skipped')),
    started_at         timestamptz,
    finished_at        timestamptz,
    -- Fetch checkpoints: a retried fetch continues after the last stored page.
    pages_done         int         NOT NULL DEFAULT 0 CHECK (pages_done >= 0),
    cursor             text,
    fetch_complete     boolean     NOT NULL DEFAULT false,
    -- A failed Run: partial when earlier pages arrived; the failing page and why.
    partial            boolean     NOT NULL DEFAULT false,
    failed_page        int,
    error_reason       text,
    -- Counts of a complete Run (from extract), and the platform quota it used.
    results            int         NOT NULL DEFAULT 0 CHECK (results >= 0),
    unique_observables int         NOT NULL DEFAULT 0 CHECK (unique_observables >= 0),
    new_observables    int         NOT NULL DEFAULT 0 CHECK (new_observables >= 0),
    new_by_type        jsonb       NOT NULL DEFAULT '{}',
    quota_used         int         NOT NULL DEFAULT 0 CHECK (quota_used >= 0),
    worker_id          text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    -- Max results: the Run stopped there because the platform has more (it still counts as complete); the
    -- platform's total for the query.
    capped             boolean     NOT NULL DEFAULT false,
    total_available    int         CHECK (total_available >= 0),
    -- Run now (ADR-0009): a Run started by a user; a retried request with the same Idempotency-Key finds its Run.
    trigger            text        NOT NULL DEFAULT 'schedule' CHECK (trigger IN ('schedule', 'manual')),
    requested_by       uuid        REFERENCES users (id),
    idempotency_key    text        CHECK (length(idempotency_key) BETWEEN 1 AND 200),
    CHECK (status <> 'failed' OR error_reason IS NOT NULL),
    CHECK (NOT partial OR status = 'failed')
);
-- One Run per Schedule time: a scheduler that runs twice (leader change) cannot double a Run.
CREATE UNIQUE INDEX runs_query_scheduled_key ON runs (query_id, scheduled_for);
-- A Query never runs twice at once.
CREATE UNIQUE INDEX runs_one_active_per_query ON runs (query_id) WHERE status IN ('queued', 'fetching', 'extracting');
CREATE INDEX runs_query_recent_idx ON runs (query_id, scheduled_for DESC);
CREATE INDEX runs_org_status_idx ON runs (org_id, status);
CREATE UNIQUE INDEX runs_query_idempotency_key ON runs (query_id, idempotency_key) WHERE idempotency_key IS NOT NULL;
-- A Query's last Run (the Queries overview's Last Run column): the newest end of its succeeded or failed Runs.
CREATE INDEX runs_last_ended ON runs (query_id, finished_at DESC) WHERE status IN ('succeeded', 'failed');

-- Events (docs/PRODUCT.md: Event): real-world occurrences marked on a Query's trend chart. They belong to one Query
-- and go when it goes.
CREATE TABLE events (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id      uuid        NOT NULL REFERENCES organizations (id),
    query_id    uuid        NOT NULL REFERENCES queries (id) ON DELETE CASCADE,
    name        text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    occurred_at timestamptz NOT NULL,
    category    text        NOT NULL CHECK (category IN ('vulnerability', 'advisory', 'incident', 'other')),
    url         text        CHECK (length(url) <= 2048),
    note        text        CHECK (length(note) <= 2000),
    created_by  uuid        NOT NULL REFERENCES users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX events_query_idx ON events (query_id, occurred_at);

-- False positive marks (ADR-0012): PostgreSQL keeps the history of every change, with who and the note; the current
-- marks live in ClickHouse (false_positives) without personal data.
CREATE TABLE false_positive_changes (
    id               uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id           uuid        NOT NULL REFERENCES organizations (id),
    -- The Query of a Query mark (none: the mark is for the whole Organization).
    query_id         uuid        REFERENCES queries (id) ON DELETE CASCADE,
    observable_type  text        NOT NULL CHECK (observable_type IN ('ip', 'domain', 'url', 'hash', 'asn', 'port')),
    observable_value text        NOT NULL CHECK (length(observable_value) BETWEEN 1 AND 2048),
    action           text        NOT NULL CHECK (action IN ('mark', 'change', 'unmark')),
    -- Reason and note of a mark or change (none on an unmark).
    reason           text        CHECK (reason IN ('honeypot', 'own-infra', 'cdn', 'not-target', 'other')),
    note             text        CHECK (length(note) <= 1000),
    changed_by       uuid        NOT NULL REFERENCES users (id),
    -- clock_timestamp(), not now() (the transaction's start): the version of the mark in ClickHouse, so it follows
    -- the real order of changes.
    changed_at       timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((action = 'unmark') = (reason IS NULL))
);
-- The latest change per mark: (org, Observable, Query) newest first.
CREATE INDEX false_positive_changes_mark
    ON false_positive_changes (org_id, observable_type, observable_value, query_id, changed_at DESC);

-- Unified views (docs/PRODUCT.md: Unified view): a named combination of member Queries, in at most one Folder. A
-- member's added_at marks which of its Observables count as already seen in the view. A deleted Query leaves its
-- views.
CREATE TABLE unified_views (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id      uuid        NOT NULL REFERENCES organizations (id),
    name        text        NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 100),
    folder_id   uuid        REFERENCES folders (id) ON DELETE RESTRICT,
    author_id   uuid        NOT NULL REFERENCES users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    -- As a Query's description.
    description text        NOT NULL DEFAULT ''
);
CREATE INDEX unified_views_org ON unified_views (org_id, created_at DESC);

CREATE TABLE unified_view_members (
    view_id  uuid        NOT NULL REFERENCES unified_views (id) ON DELETE CASCADE,
    query_id uuid        NOT NULL REFERENCES queries (id),
    added_by uuid        NOT NULL REFERENCES users (id),
    added_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (view_id, query_id)
);
-- The views of one Query (deleting a Query takes it out of them).
CREATE INDEX unified_view_members_query ON unified_view_members (query_id);

-- Channels (docs/PRODUCT.md: Channel): the Organization's named notification destinations, managed by Admins; each
-- Alert rule picks one.
CREATE TABLE channels (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id     uuid        NOT NULL REFERENCES organizations (id),
    name       text        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    kind       text        NOT NULL CHECK (kind IN ('email', 'slack', 'mattermost')),
    -- An email address, a Slack channel name (#name) or a Mattermost channel id.
    target     text        NOT NULL CHECK (length(target) BETWEEN 1 AND 320),
    created_by uuid        NOT NULL REFERENCES users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
-- Names are unique per Organization, ignoring case.
CREATE UNIQUE INDEX channels_org_name_key ON channels (org_id, lower(name));

-- How Slack and Mattermost Channels send (ADR-0014): one bot token per Organization and kind, entered by an Admin.
-- Stored only encrypted (AES-256-GCM with INTELCRON_SECRET_KEY, bound to Organization and kind, as API keys in
-- connector_api_keys); key_id says which master key encrypted it. Tokens from environment variables
-- (SLACK_BOT_TOKEN, MATTERMOST_BOT_TOKEN) are never stored. Email uses the instance's SMTP server (INTELCRON_SMTP_*),
-- so it has no row here.
CREATE TABLE channel_integrations (
    org_id     uuid        NOT NULL REFERENCES organizations (id),
    kind       text        NOT NULL CHECK (kind IN ('slack', 'mattermost')),
    -- Mattermost only: the server's address.
    server_url text        CHECK (server_url IS NULL OR length(server_url) BETWEEN 1 AND 2048),
    ciphertext bytea       NOT NULL,
    key_id     text        NOT NULL,
    last4      text        NOT NULL CHECK (length(last4) BETWEEN 1 AND 4),
    set_by     uuid        REFERENCES users (id) ON DELETE SET NULL,
    set_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, kind),
    CHECK ((kind = 'mattermost') = (server_url IS NOT NULL))
);

-- Alert rules (docs/PRODUCT.md: Alert rule): conditions on a Query that trigger Alerts, each sent to one Channel.
CREATE TABLE alert_rules (
    id               uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id           uuid        NOT NULL REFERENCES organizations (id),
    query_id         uuid        NOT NULL REFERENCES queries (id) ON DELETE CASCADE,
    type             text        NOT NULL CHECK (type IN ('new-hit', 'volume-change', 'anomaly', 'asset-hit')),
    enabled          boolean     NOT NULL DEFAULT true,
    channel_id       uuid        NOT NULL REFERENCES channels (id) ON DELETE RESTRICT,
    -- New hit: the Tracked Observable types it fires on; empty = all of the Query's tracked types.
    new_hit_types    text[]      NOT NULL DEFAULT '{}',
    -- Volume change: rise, drop or either, by more than a percentage or a number of Results.
    volume_direction text        CHECK (volume_direction IN ('increase', 'decrease', 'either')),
    volume_unit      text        CHECK (volume_unit IN ('pct', 'count')),
    volume_threshold int         CHECK (volume_threshold >= 1),
    -- Anomaly: how far outside the normal range of the previous 14 Runs.
    sensitivity      text        CHECK (sensitivity IN ('low', 'medium', 'high')),
    created_by       uuid        NOT NULL REFERENCES users (id),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CHECK (type <> 'volume-change'
           OR (volume_direction IS NOT NULL AND volume_unit IS NOT NULL AND volume_threshold IS NOT NULL)),
    CHECK (NOT (volume_unit = 'pct' AND volume_direction = 'decrease' AND volume_threshold > 99)),
    CHECK (type <> 'anomaly' OR sensitivity IS NOT NULL)
);
CREATE INDEX alert_rules_query_idx ON alert_rules (query_id, created_at);
CREATE INDEX alert_rules_channel_idx ON alert_rules (channel_id);

-- Sending Alerts (ADR-0014): one message per Alert rule per Run (unique), queued with a River job in the same
-- transaction as the Alerts it reports. It stores the message as sent, laid out as in docs/alerts/*.md of the code
-- repository, so a retry sends the same message. Delivery is at least once: a crash right after sending may send it
-- again.
CREATE TABLE alert_deliveries (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id     uuid        NOT NULL REFERENCES organizations (id),
    rule_id    uuid        NOT NULL REFERENCES alert_rules (id) ON DELETE CASCADE,
    run_id     uuid        NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    channel_id uuid        NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    -- How many Alerts the message reports.
    alerts     int         NOT NULL CHECK (alerts >= 1),
    title      text        NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    -- The Query's TLP marking, e.g. TLP:AMBER (the email subject); empty for none.
    tlp        text        NOT NULL DEFAULT '',
    body       text        NOT NULL,
    -- How many Observables the table leaves out.
    more       int         NOT NULL DEFAULT 0 CHECK (more >= 0),
    link       text        NOT NULL DEFAULT '',
    link_text  text        NOT NULL DEFAULT '',
    status     text        NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sent', 'failed')),
    attempts   int         NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    -- Why the last attempt failed (safe to show: never a token).
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    sent_at    timestamptz,
    -- The heading (the Query's name) and the meta line under it (TLP marking, Confidence, Connector).
    heading    text        NOT NULL DEFAULT '',
    meta       text        NOT NULL DEFAULT '',
    -- {columns: [...], rows: [[{text, code?, link?}, ...], ...]}; NULL when the message has no table.
    table_data jsonb,
    UNIQUE (rule_id, run_id),
    CHECK (status <> 'failed' OR last_error IS NOT NULL),
    CHECK ((status = 'sent') = (sent_at IS NOT NULL))
);
-- A Channel's latest delivery (Settings → Channels).
CREATE INDEX alert_deliveries_channel ON alert_deliveries (channel_id, updated_at DESC);

-- Alerts (docs/PRODUCT.md: Alert): fired by evaluating a complete Run's Alert rules (docs/design/run-pipeline.md §6).
-- Exactly once: a New hit per rule and Observable, a Volume change or Anomaly per rule and Run. An Alert outlives its
-- rule (rule_id is then NULL; rule_type keeps what it was). Open until the Query's author or an Admin acknowledges it.
CREATE TABLE alerts (
    id               uuid        PRIMARY KEY DEFAULT uuidv7(),
    org_id           uuid        NOT NULL REFERENCES organizations (id),
    query_id         uuid        NOT NULL REFERENCES queries (id),
    rule_id          uuid        REFERENCES alert_rules (id) ON DELETE SET NULL,
    run_id           uuid        NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    rule_type        text        NOT NULL CHECK (rule_type IN ('new-hit', 'volume-change', 'anomaly', 'asset-hit')),
    -- New hit and Asset hit: the Observable; NULL for Volume change and Anomaly.
    observable_type  text        CHECK (observable_type IN ('ip', 'domain', 'url', 'hash', 'asn', 'port')),
    observable_value text        CHECK (length(observable_value) BETWEEN 1 AND 2048),
    -- Volume change and Anomaly: the counts and range it was judged on.
    details          jsonb       NOT NULL DEFAULT '{}',
    status           text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'acknowledged')),
    acknowledged_by  uuid        REFERENCES users (id) ON DELETE SET NULL,
    acknowledged_at  timestamptz,
    fired_at         timestamptz NOT NULL DEFAULT now(),
    CHECK ((observable_type IS NULL) = (observable_value IS NULL)),
    CHECK ((status = 'acknowledged') = (acknowledged_at IS NOT NULL))
);
CREATE UNIQUE INDEX alerts_per_observable
    ON alerts (rule_id, observable_type, observable_value) WHERE observable_type IS NOT NULL;
CREATE UNIQUE INDEX alerts_per_run ON alerts (rule_id, run_id) WHERE observable_type IS NULL;
-- A Query's Alerts, newest first (the Alerts tab, Active alerts).
CREATE INDEX alerts_query ON alerts (query_id, fired_at DESC, id DESC);

-- +goose Down
DROP TABLE alerts;
DROP TABLE alert_deliveries;
DROP TABLE alert_rules;
DROP TABLE channel_integrations;
DROP TABLE channels;
DROP TABLE unified_view_members;
DROP TABLE unified_views;
DROP TABLE false_positive_changes;
DROP TABLE events;
DROP TABLE runs;
DROP TABLE queries;
DROP TABLE folders;
DROP TABLE connector_usage;
DROP TABLE test_search_requests;
DROP TABLE connector_limits;
DROP TABLE connector_api_keys;
DROP TABLE connector_settings;
DROP TABLE oidc_sign_ins;
DROP TABLE sign_in_failures;
DROP TABLE password_setup_tokens;
DROP TABLE sessions;
DROP TABLE users;
DROP TABLE organizations;
-- Drops the stand-in only; the built-in uuidv7() of PostgreSQL 18 lives in pg_catalog.
-- +goose StatementBegin
DO $do$
BEGIN
    IF (SELECT pronamespace <> 'pg_catalog'::regnamespace FROM pg_proc WHERE oid = to_regprocedure('uuidv7()')) THEN
        DROP FUNCTION uuidv7();
    END IF;
END
$do$;
-- +goose StatementEnd
