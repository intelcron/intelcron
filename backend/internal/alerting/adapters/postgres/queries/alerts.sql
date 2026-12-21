-- name: InsertObservableAlerts :many
-- New hit and Asset hit Alerts, one per Observable (an Asset hit with the Asset it matched in details); those the
-- rule already has are skipped.
INSERT INTO alerts (org_id, query_id, rule_id, run_id, rule_type, observable_type, observable_value, details)
SELECT sqlc.arg(org_id)::uuid, sqlc.arg(query_id)::uuid, sqlc.arg(rule_id)::uuid, sqlc.arg(run_id)::uuid,
       sqlc.arg(rule_type)::text, o ->> 'type', o ->> 'value', coalesce(o -> 'details', '{}'::jsonb)
FROM jsonb_array_elements(sqlc.arg(observables)::jsonb) AS o
ON CONFLICT (rule_id, observable_type, observable_value) WHERE observable_type IS NOT NULL DO NOTHING
RETURNING id, observable_type, observable_value, fired_at;

-- name: InsertRunAlert :many
-- A Volume change or Anomaly Alert, once per rule and Run (none when it already exists).
INSERT INTO alerts (org_id, query_id, rule_id, run_id, rule_type, details)
VALUES (sqlc.arg(org_id), sqlc.arg(query_id), sqlc.arg(rule_id), sqlc.arg(run_id), sqlc.arg(rule_type), sqlc.arg(details))
ON CONFLICT (rule_id, run_id) WHERE observable_type IS NULL DO NOTHING
RETURNING id, fired_at;

-- name: ListQueryAlerts :many
-- A Query's Alerts, newest first, with the delivery its rule sent for the Run.
SELECT a.id, a.rule_id, a.run_id, a.rule_type, a.observable_type, a.observable_value, a.details, a.status,
       a.acknowledged_by, a.acknowledged_at, a.fired_at,
       coalesce(d.status, '')::text AS delivery_status, coalesce(d.last_error, '')::text AS delivery_error
FROM alerts a
LEFT JOIN alert_deliveries d ON d.rule_id = a.rule_id AND d.run_id = a.run_id
WHERE a.org_id = sqlc.arg(org_id) AND a.query_id = sqlc.arg(query_id)
  AND (sqlc.narg(status)::text IS NULL OR a.status = sqlc.narg(status)::text)
ORDER BY a.fired_at DESC, a.id DESC
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: CountQueryAlerts :one
-- How many of a Query's Alerts match the status filter, and how many are open.
SELECT count(*) FILTER (WHERE sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)::text)::int AS total,
       count(*) FILTER (WHERE status = 'open')::int AS open
FROM alerts
WHERE org_id = sqlc.arg(org_id) AND query_id = sqlc.arg(query_id);

-- name: AcknowledgeAlerts :execrows
UPDATE alerts SET status = 'acknowledged', acknowledged_by = sqlc.arg(by), acknowledged_at = now()
WHERE org_id = sqlc.arg(org_id) AND query_id = sqlc.arg(query_id) AND status = 'open' AND id = ANY(sqlc.arg(ids)::uuid[]);

-- name: AcknowledgeAllAlerts :execrows
UPDATE alerts SET status = 'acknowledged', acknowledged_by = sqlc.arg(by), acknowledged_at = now()
WHERE org_id = sqlc.arg(org_id) AND query_id = sqlc.arg(query_id) AND status = 'open';
