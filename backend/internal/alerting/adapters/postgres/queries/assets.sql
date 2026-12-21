-- name: ListAssets :many
-- One page of the Organization's Assets; empty filter arrays mean "any" (filters as in the UI URL, ADR-0009). The
-- search finds values containing the text and, for an IP, the IP and range Assets that cover it.
SELECT id, type, value, organization, description, labels, silenced, created_by, created_at, updated_by, updated_at
FROM assets
WHERE org_id = @org_id
  AND (cardinality(@types::text[]) = 0 OR type = ANY (@types::text[]))
  AND (cardinality(@organizations::text[]) = 0 OR organization = ANY (@organizations::text[]))
  AND (cardinality(@labels::text[]) = 0 OR labels && @labels::text[])
  AND (sqlc.narg(silenced)::boolean IS NULL OR silenced = sqlc.narg(silenced)::boolean)
  AND (@search::text = '' OR value ILIKE '%' || @search::text || '%'
       OR (sqlc.narg(search_ip)::inet IS NOT NULL AND range_start <= sqlc.narg(search_ip)::inet
           AND range_end >= sqlc.narg(search_ip)::inet))
ORDER BY
  CASE WHEN @sort::text = 'organization.asc' THEN lower(organization) END ASC,
  CASE WHEN @sort::text = 'organization.desc' THEN lower(organization) END DESC,
  CASE WHEN @sort::text = 'updatedAt.desc' THEN updated_at END DESC,
  CASE WHEN @sort::text = 'updatedAt.asc' THEN updated_at END ASC,
  CASE WHEN @sort::text = 'value.desc' THEN type END DESC,
  CASE WHEN @sort::text = 'value.desc' THEN range_start END DESC,
  CASE WHEN @sort::text = 'value.desc' THEN value END DESC,
  type, range_start, value, id
LIMIT @lim OFFSET @off;

-- name: CountAssets :one
SELECT count(*)::int
FROM assets
WHERE org_id = @org_id
  AND (cardinality(@types::text[]) = 0 OR type = ANY (@types::text[]))
  AND (cardinality(@organizations::text[]) = 0 OR organization = ANY (@organizations::text[]))
  AND (cardinality(@labels::text[]) = 0 OR labels && @labels::text[])
  AND (sqlc.narg(silenced)::boolean IS NULL OR silenced = sqlc.narg(silenced)::boolean)
  AND (@search::text = '' OR value ILIKE '%' || @search::text || '%'
       OR (sqlc.narg(search_ip)::inet IS NOT NULL AND range_start <= sqlc.narg(search_ip)::inet
           AND range_end >= sqlc.narg(search_ip)::inet));

-- name: AssetFacetCounts :many
-- Values in use across the Organization with how many Assets have each, for the filter options and suggestions.
SELECT 'type'::text AS facet, a.type AS value, count(*)::int AS n FROM assets a WHERE a.org_id = $1 GROUP BY a.type
UNION ALL
SELECT 'organization', a.organization, count(*)::int FROM assets a WHERE a.org_id = $1 GROUP BY a.organization
UNION ALL
SELECT 'silenced', a.silenced::text, count(*)::int FROM assets a WHERE a.org_id = $1 GROUP BY a.silenced
UNION ALL
SELECT 'label', l.label, count(*)::int FROM assets a CROSS JOIN LATERAL unnest(a.labels) AS l (label) WHERE a.org_id = $1 GROUP BY l.label;

-- name: AssetByID :one
SELECT id, type, value, organization, description, labels, silenced, created_by, created_at, updated_by, updated_at
FROM assets WHERE org_id = $1 AND id = $2;

-- name: AssetsByIDs :many
-- The Assets an Observable matches, for its side panel: IPs first, then ranges and domains, each by address or value.
SELECT id, type, value, organization, description, labels, silenced, created_by, created_at, updated_by, updated_at
FROM assets WHERE org_id = @org_id AND id = ANY (@ids::uuid[])
ORDER BY CASE type WHEN 'ip' THEN 0 WHEN 'ip-range' THEN 1 ELSE 2 END, range_start, value;

-- name: CreateAsset :one
INSERT INTO assets (org_id, type, value, range_start, range_end, organization, description, labels, silenced,
                    created_by, updated_by)
VALUES (@org_id, @type, @value, sqlc.narg(range_start), sqlc.narg(range_end), @organization, @description,
        @labels, @silenced, @user_id, @user_id)
RETURNING id, type, value, organization, description, labels, silenced, created_by, created_at, updated_by, updated_at;

-- name: DeleteAssets :execrows
DELETE FROM assets WHERE org_id = @org_id AND id = ANY (@ids::uuid[]);

-- name: SilenceAssets :execrows
UPDATE assets SET silenced = @silenced, updated_by = @user_id, updated_at = now()
WHERE org_id = @org_id AND id = ANY (@ids::uuid[]) AND silenced <> @silenced;

-- name: UpsertAssets :many
-- An upload batch (docs/PRODUCT.md: Asset): adds new Assets and updates those whose type and value exist; a row whose
-- organization, description, Labels and silenced are already as given is left alone. The batch is one JSON array of
-- rows (sqlc cannot unnest several arrays). Returns one row per added or changed Asset.
INSERT INTO assets AS a (org_id, type, value, range_start, range_end, organization, description, labels, silenced,
                         created_by, updated_by)
SELECT @org_id, u.type, u.value, u.range_start, u.range_end, u.organization, u.description, u.labels, u.silenced,
       @user_id, @user_id
FROM jsonb_to_recordset(@rows::jsonb)
         AS u (type text, value text, range_start inet, range_end inet, organization text, description text,
               labels text[], silenced boolean)
ON CONFLICT (org_id, type, value) DO UPDATE
    SET organization = excluded.organization, description = excluded.description, labels = excluded.labels,
        silenced = excluded.silenced, updated_by = excluded.updated_by, updated_at = now()
    WHERE (a.organization, a.description, a.labels, a.silenced)
              IS DISTINCT FROM (excluded.organization, excluded.description, excluded.labels, excluded.silenced)
RETURNING (xmax = 0)::boolean AS created;

-- name: UpdateAsset :one
-- Changes an Asset and says whether its type or value changed: then value_since moves on to now() (the transaction's
-- start; a new value counts as a new Asset for Alerts), and its matches can change (ADR-0021).
UPDATE assets SET type = @type, value = @value, range_start = sqlc.narg(range_start), range_end = sqlc.narg(range_end),
    organization = @organization, description = @description, labels = @labels, silenced = @silenced,
    value_since = CASE WHEN type = @type AND value = @value THEN value_since ELSE now() END,
    updated_by = @user_id, updated_at = now()
WHERE org_id = @org_id AND id = @id
RETURNING id, type, value, organization, description, labels, silenced, created_by, created_at, updated_by, updated_at,
    (value_since = now())::boolean AS value_changed;

-- name: BumpAssetGeneration :one
-- A change that can change matches (ADR-0021): the Organization's next Asset generation, in the change's transaction.
INSERT INTO asset_generations (org_id) VALUES (@org_id)
ON CONFLICT (org_id) DO UPDATE SET generation = asset_generations.generation + 1, changed_at = now()
RETURNING generation;

-- name: AssetGeneration :one
-- The Organization's Asset generation and the newest one whose rescan finished; no row: no Asset change yet.
SELECT generation, matched_generation FROM asset_generations WHERE org_id = $1;

-- name: MatchableAssets :many
-- Every Asset of the Organization, as the matcher needs it.
SELECT id, type, value, range_start, range_end FROM assets WHERE org_id = $1;

-- name: CountOrgAssets :one
SELECT count(*)::int FROM assets WHERE org_id = $1;

-- name: AlertableAssets :many
-- The Assets that may cause Asset hit Alerts for a Run that started at @before: not silenced, and with their current
-- value set before it (docs/PRODUCT.md: Asset).
SELECT id, type, value, range_start, range_end, organization FROM assets
WHERE org_id = @org_id AND NOT silenced AND value_since < @before;

-- name: SetMatchedGeneration :exec
-- A rescan of this generation finished; never lowers it (a newer rescan may have finished first).
UPDATE asset_generations SET matched_generation = GREATEST(matched_generation, @generation::bigint)
WHERE org_id = @org_id;
