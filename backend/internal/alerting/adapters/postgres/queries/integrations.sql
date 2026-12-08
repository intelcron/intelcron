-- name: ListIntegrations :many
SELECT kind, server_url, ciphertext, key_id, last4 FROM channel_integrations WHERE org_id = $1;

-- name: UpsertIntegration :exec
INSERT INTO channel_integrations (org_id, kind, server_url, ciphertext, key_id, last4, set_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (org_id, kind) DO UPDATE
SET server_url = EXCLUDED.server_url, ciphertext = EXCLUDED.ciphertext, key_id = EXCLUDED.key_id,
    last4 = EXCLUDED.last4, set_by = EXCLUDED.set_by, set_at = now();

-- name: DeleteIntegration :exec
DELETE FROM channel_integrations WHERE org_id = $1 AND kind = $2;
