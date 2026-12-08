-- name: ConnectorSettings :many
SELECT connector, enabled FROM connector_settings WHERE org_id = $1;

-- name: SetConnectorEnabled :exec
INSERT INTO connector_settings (org_id, connector, enabled, updated_by)
VALUES ($1, $2, $3, $4)
ON CONFLICT (org_id, connector) DO UPDATE
SET enabled = EXCLUDED.enabled, updated_by = EXCLUDED.updated_by, updated_at = now();

-- name: APIKeySummaries :many
-- The Organization keys and this user's personal keys, without the ciphertext.
SELECT connector, user_id, last4, set_at
FROM connector_api_keys
WHERE org_id = $1 AND (user_id IS NULL OR user_id = @user_id::uuid);

-- name: UpsertAPIKey :exec
INSERT INTO connector_api_keys (org_id, connector, user_id, ciphertext, key_id, last4, set_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (org_id, connector, user_id) DO UPDATE
SET ciphertext = EXCLUDED.ciphertext, key_id = EXCLUDED.key_id, last4 = EXCLUDED.last4,
    set_by = EXCLUDED.set_by, set_at = now();

-- name: DeleteOrgAPIKey :exec
DELETE FROM connector_api_keys WHERE org_id = $1 AND connector = $2 AND user_id IS NULL;

-- name: DeletePersonalAPIKey :exec
DELETE FROM connector_api_keys WHERE org_id = $1 AND connector = $2 AND user_id = $3;

-- name: EncryptedAPIKeys :many
-- The personal key of the user (if any) and the Organization key, for one Connector.
SELECT user_id, ciphertext, key_id
FROM connector_api_keys
WHERE org_id = $1 AND connector = $2 AND (user_id IS NULL OR user_id = @user_id::uuid);

-- name: AcquireConnectorSlot :one
-- Takes the next time slot for a platform call; the caller waits until slot (shared by all processes).
UPDATE connector_limits
SET next_slot = GREATEST(next_slot, paused_until, now())
              + make_interval(secs => (interval_ms + penalty_ms) / 1000.0)
WHERE connector = $1
RETURNING GREATEST(next_slot - make_interval(secs => (interval_ms + penalty_ms) / 1000.0), now())::timestamptz AS slot;

-- name: ReportConnectorThrottled :exec
-- After a 429 or timeout: pause every caller for pause_secs and double the penalty (max 30 s).
UPDATE connector_limits
SET paused_until = GREATEST(paused_until, now() + make_interval(secs => @pause_secs::float8)),
    penalty_ms   = LEAST(penalty_ms * 2 + 250, 30000)
WHERE connector = @connector;

-- name: ReportConnectorSuccess :exec
UPDATE connector_limits SET penalty_ms = penalty_ms / 2 WHERE connector = $1 AND penalty_ms > 0;

-- name: ClaimTestSearchRequest :execrows
-- 1 row: a new request; 0 rows: this Idempotency-Key was used in the last 24 hours.
INSERT INTO test_search_requests (org_id, user_id, idempotency_key) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: PruneTestSearchRequests :exec
DELETE FROM test_search_requests WHERE created_at < now() - interval '24 hours';

-- name: MarkConnectorUsed :exec
-- Never moves back: a slow fetch that started earlier keeps the later time.
INSERT INTO connector_usage (org_id, connector, last_used_at) VALUES ($1, $2, $3)
ON CONFLICT (org_id, connector) DO UPDATE SET last_used_at = greatest(connector_usage.last_used_at, EXCLUDED.last_used_at);

-- name: ConnectorLastUsed :many
SELECT connector, last_used_at FROM connector_usage WHERE org_id = $1;
