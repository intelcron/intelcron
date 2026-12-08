-- name: InsertDelivery :one
INSERT INTO alert_deliveries (org_id, rule_id, run_id, channel_id, alerts, title, heading, meta, tlp, body, table_data, more,
                              link, link_text)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
ON CONFLICT (rule_id, run_id) DO NOTHING
RETURNING id;

-- name: DeliveryByID :one
SELECT id, org_id, rule_id, run_id, channel_id, alerts, title, heading, meta, tlp, body, table_data, more, link, link_text,
       status, attempts,
       coalesce(last_error, '')::text AS last_error
FROM alert_deliveries WHERE id = $1;

-- name: MarkDeliverySent :exec
UPDATE alert_deliveries SET status = 'sent', attempts = attempts + 1, sent_at = now(), updated_at = now()
WHERE id = $1 AND status = 'queued';

-- name: RecordDeliveryAttempt :exec
UPDATE alert_deliveries SET attempts = attempts + 1, last_error = @reason::text, updated_at = now()
WHERE id = $1 AND status = 'queued';

-- name: MarkDeliveryFailed :exec
UPDATE alert_deliveries SET status = 'failed', attempts = attempts + 1, last_error = @reason::text, updated_at = now()
WHERE id = $1 AND status = 'queued';
