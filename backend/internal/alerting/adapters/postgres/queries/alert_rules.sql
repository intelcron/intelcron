-- name: ListAlertRules :many
SELECT r.id, r.query_id, r.type, r.enabled, r.new_hit_types, r.volume_direction, r.volume_unit, r.volume_threshold,
       r.sensitivity, r.created_at, r.updated_at,
       c.id AS channel_id, c.name AS channel_name, c.kind AS channel_kind, c.target AS channel_target,
       c.created_at AS channel_created_at, c.updated_at AS channel_updated_at
FROM alert_rules r JOIN channels c ON c.id = r.channel_id
WHERE r.org_id = $1 AND r.query_id = $2
ORDER BY r.created_at, r.id;

-- name: AlertRuleByID :one
SELECT r.id, r.query_id, r.type, r.enabled, r.new_hit_types, r.volume_direction, r.volume_unit, r.volume_threshold,
       r.sensitivity, r.created_at, r.updated_at,
       c.id AS channel_id, c.name AS channel_name, c.kind AS channel_kind, c.target AS channel_target,
       c.created_at AS channel_created_at, c.updated_at AS channel_updated_at
FROM alert_rules r JOIN channels c ON c.id = r.channel_id
WHERE r.org_id = $1 AND r.query_id = $2 AND r.id = $3;

-- name: CreateAlertRule :one
INSERT INTO alert_rules (org_id, query_id, type, enabled, channel_id, new_hit_types, volume_direction, volume_unit,
                         volume_threshold, sensitivity, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id;

-- name: UpdateAlertRule :execrows
-- Changes a rule only if it still has the expected version (its updated_at).
UPDATE alert_rules
SET type = @type, enabled = @enabled, channel_id = @channel_id, new_hit_types = @new_hit_types,
    volume_direction = @volume_direction, volume_unit = @volume_unit, volume_threshold = @volume_threshold,
    sensitivity = @sensitivity, updated_at = clock_timestamp()
WHERE org_id = @org_id AND query_id = @query_id AND id = @id AND updated_at = @version;

-- name: DeleteAlertRule :execrows
DELETE FROM alert_rules WHERE org_id = $1 AND query_id = $2 AND id = $3;

-- name: ChannelRuleCount :one
SELECT count(*)::int FROM alert_rules WHERE channel_id = $1;
