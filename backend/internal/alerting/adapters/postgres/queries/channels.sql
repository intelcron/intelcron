-- name: ListChannels :many
SELECT c.id, c.name, c.kind, c.target, c.created_at, c.updated_at,
       (SELECT count(*) FROM alert_rules r WHERE r.channel_id = c.id)::int AS rules,
       coalesce(d.status, '')::text AS last_status, d.updated_at AS last_at, coalesce(d.last_error, '')::text AS last_error
FROM channels c
LEFT JOIN LATERAL (
    SELECT status, updated_at, last_error FROM alert_deliveries
    WHERE channel_id = c.id ORDER BY updated_at DESC LIMIT 1
) d ON true
WHERE c.org_id = $1 ORDER BY lower(c.name), c.id;

-- name: ChannelByID :one
SELECT id, name, kind, target, created_at, updated_at FROM channels WHERE org_id = $1 AND id = $2;

-- name: CreateChannel :one
INSERT INTO channels (org_id, name, kind, target, created_by) VALUES ($1, $2, $3, $4, $5)
RETURNING id, name, kind, target, created_at, updated_at;

-- name: UpdateChannel :one
UPDATE channels SET name = $3, kind = $4, target = $5, updated_at = now()
WHERE org_id = $1 AND id = $2
RETURNING id, name, kind, target, created_at, updated_at;

-- name: DeleteChannel :execrows
DELETE FROM channels WHERE org_id = $1 AND id = $2;
