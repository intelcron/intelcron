-- name: CreateQuery :one
INSERT INTO queries (org_id, author_id, name, connector, query_string, schedule_kind, schedule, tracked_types, labels, folder_id, status, max_results, confidence, tlp, description)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
RETURNING id, created_at, updated_at;

-- name: UpdateQuery :one
-- Changes a Query only if it still has the expected version (its updated_at); no row otherwise.
UPDATE queries
SET name = @name, query_string = @query_string, schedule_kind = @schedule_kind, schedule = @schedule,
    tracked_types = @tracked_types, labels = @labels, folder_id = @folder_id, status = @status,
    max_results = @max_results, next_run_at = @next_run_at, confidence = @confidence, tlp = @tlp,
    description = @description, updated_at = clock_timestamp()
WHERE org_id = @org_id AND id = @id AND updated_at = @version AND NOT is_deleted
RETURNING updated_at;

-- name: QueryByID :one
SELECT id, org_id, author_id, name, connector, query_string, schedule_kind, schedule, tracked_types, labels, folder_id, status, max_results, next_run_at, created_at, updated_at, confidence, tlp, description
FROM queries
WHERE org_id = $1 AND id = $2 AND NOT is_deleted;

-- name: ListQueries :many
-- One page of the Organization's Queries; empty filter arrays mean "any" (filters as in the UI URL, ADR-0009).
SELECT id, org_id, author_id, name, connector, query_string, schedule_kind, schedule, tracked_types, labels, folder_id, status, max_results, next_run_at, created_at, updated_at, confidence, tlp, description
FROM queries
WHERE org_id = @org_id AND NOT is_deleted
  AND (cardinality(@connectors::text[]) = 0 OR connector = ANY (@connectors::text[]))
  AND (cardinality(@authors::uuid[]) = 0 OR author_id = ANY (@authors::uuid[]))
  AND (cardinality(@labels::text[]) = 0 OR labels && @labels::text[])
  AND (cardinality(@statuses::text[]) = 0 OR status = ANY (@statuses::text[]))
  AND (cardinality(@folders::uuid[]) = 0 OR folder_id = ANY (@folders::uuid[]))
  AND (@search::text = '' OR name ILIKE '%' || @search::text || '%' OR query_string ILIKE '%' || @search::text || '%')
ORDER BY
  CASE WHEN @sort::text = 'name.asc' THEN lower(name) END ASC,
  CASE WHEN @sort::text = 'name.desc' THEN lower(name) END DESC,
  CASE WHEN @sort::text = 'createdAt.asc' THEN created_at END ASC,
  created_at DESC, id
LIMIT @lim OFFSET @off;

-- name: CountQueries :one
SELECT count(*)::int
FROM queries
WHERE org_id = @org_id AND NOT is_deleted
  AND (cardinality(@connectors::text[]) = 0 OR connector = ANY (@connectors::text[]))
  AND (cardinality(@authors::uuid[]) = 0 OR author_id = ANY (@authors::uuid[]))
  AND (cardinality(@labels::text[]) = 0 OR labels && @labels::text[])
  AND (cardinality(@statuses::text[]) = 0 OR status = ANY (@statuses::text[]))
  AND (cardinality(@folders::uuid[]) = 0 OR folder_id = ANY (@folders::uuid[]))
  AND (@search::text = '' OR name ILIKE '%' || @search::text || '%' OR query_string ILIKE '%' || @search::text || '%');

-- name: QueryFacetCounts :many
-- Values in use across the Organization with how many Queries have each, for the filter options.
SELECT 'connector'::text AS facet, q.connector AS value, count(*)::int AS n FROM queries q WHERE q.org_id = $1 AND NOT q.is_deleted GROUP BY q.connector
UNION ALL
SELECT 'status', q.status, count(*)::int FROM queries q WHERE q.org_id = $1 AND NOT q.is_deleted GROUP BY q.status
UNION ALL
SELECT 'author', q.author_id::text, count(*)::int FROM queries q WHERE q.org_id = $1 AND NOT q.is_deleted GROUP BY q.author_id
UNION ALL
SELECT 'label', l.label, count(*)::int FROM queries q CROSS JOIN LATERAL unnest(q.labels) AS l (label) WHERE q.org_id = $1 AND NOT q.is_deleted GROUP BY l.label;

-- name: QueryTree :many
-- Every Query of the Organization in brief, for the Folder tree, the Observables export and Asset matching (only
-- Tracked Observable types count, ADR-0021); deleted Queries left out.
SELECT id, name, connector, status, folder_id, labels, author_id, confidence, tlp, tracked_types FROM queries WHERE org_id = $1 AND NOT is_deleted ORDER BY lower(name), id;

-- name: DeletedQueries :many
-- The Organization's deleted Queries in brief: the Observables overview's side panel still lists them (faded).
SELECT id, name, connector FROM queries WHERE org_id = $1 AND is_deleted ORDER BY lower(name), id;

-- name: DeleteQuery :one
-- Soft delete: paused, no next Run, marked deleted; no row when there is no such (undeleted) Query.
UPDATE queries
SET is_deleted = true, deleted_at = clock_timestamp(), deleted_by = @deleted_by, status = 'paused', next_run_at = NULL,
    updated_at = clock_timestamp()
WHERE org_id = @org_id AND id = @id AND NOT is_deleted
RETURNING id;

-- name: QueryIsDeleted :one
SELECT is_deleted FROM queries WHERE id = $1;

-- name: CreateFolder :one
INSERT INTO folders (org_id, parent_id, name, created_by) VALUES ($1, $2, $3, $4) RETURNING id, created_at;

-- name: FolderExists :one
SELECT EXISTS (SELECT 1 FROM folders WHERE org_id = $1 AND id = $2);

-- name: ListFolders :many
SELECT id, parent_id, name, created_at FROM folders WHERE org_id = $1 ORDER BY lower(name), id;

-- name: DueQueries :many
-- Active Queries without a next Run time yet, or whose next Run is due (oldest first).
SELECT id, org_id, connector, schedule_kind, schedule, next_run_at
FROM queries
WHERE status = 'active' AND NOT is_deleted AND (next_run_at IS NULL OR next_run_at <= @now::timestamptz)
ORDER BY next_run_at NULLS FIRST, id
LIMIT @lim;

-- name: LockDueQuery :one
-- Locks one Query for scheduling if it is still active with the expected next Run time; another scheduler
-- holding it means no row (SKIP LOCKED).
SELECT id, org_id FROM queries
WHERE id = @id AND status = 'active' AND NOT is_deleted AND next_run_at IS NOT DISTINCT FROM sqlc.narg('expected')::timestamptz
FOR UPDATE SKIP LOCKED;

-- name: LastRunTimes :many
-- When each of these Queries' last Run ended, succeeded or failed (skipped Runs do not count); Queries without one
-- are left out. Uses the runs_last_ended index.
SELECT query_id, max(finished_at)::timestamptz AS last_run_at
FROM runs
WHERE query_id = ANY (@query_ids::uuid[]) AND status IN ('succeeded', 'failed')
GROUP BY query_id;

-- name: HasActiveRun :one
SELECT EXISTS (SELECT 1 FROM runs WHERE query_id = $1 AND status IN ('queued', 'fetching', 'extracting'));

-- name: InsertRun :one
-- A queued Run for a Schedule time; no row when that Schedule time already has a Run.
INSERT INTO runs (org_id, query_id, scheduled_for) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING
RETURNING id;

-- name: SetNextRun :exec
UPDATE queries SET next_run_at = sqlc.narg('next')::timestamptz WHERE id = @id;

-- name: StartFetch :one
-- Moves a queued (or interrupted) Run to fetching; no row when it is already past fetching.
UPDATE runs SET status = 'fetching', started_at = coalesce(started_at, now()), updated_at = now()
WHERE id = $1 AND status IN ('queued', 'fetching')
RETURNING id;

-- name: RunForFetch :one
SELECT r.id, r.org_id, r.query_id, r.pages_done, r.results, coalesce(r.cursor, '')::text AS cursor, q.author_id, q.connector, q.query_string, q.status AS query_status, q.max_results
FROM runs r JOIN queries q ON q.id = r.query_id
WHERE r.id = $1;

-- name: CheckpointRun :exec
UPDATE runs SET pages_done = $2, results = $3, cursor = nullif(@cursor::text, ''), updated_at = now() WHERE id = $1 AND status = 'fetching';

-- name: FinishFetch :execrows
UPDATE runs
SET status = 'extracting', fetch_complete = true, pages_done = $2, results = $3, total_available = $4, capped = $5,
    quota_used = $6, updated_at = now()
WHERE id = $1 AND status = 'fetching';

-- name: FailRun :exec
UPDATE runs
SET status = 'failed', finished_at = now(), partial = $2, failed_page = $3, error_reason = $4, quota_used = $5, updated_at = now()
WHERE id = $1 AND status IN ('queued', 'fetching');

-- name: SkipRun :exec
UPDATE runs SET status = 'skipped', finished_at = now(), error_reason = $2, updated_at = now()
WHERE id = $1 AND status IN ('queued', 'fetching');

-- name: RunForExtract :one
-- A fetched Run waiting for extraction; no row otherwise.
SELECT r.org_id, r.query_id, q.connector, coalesce(r.started_at, r.created_at)::timestamptz AS fetched_at, q.is_deleted
FROM runs r JOIN queries q ON q.id = r.query_id
WHERE r.id = $1 AND r.status = 'extracting';

-- name: CompleteRun :execrows
-- new_observables counts the new Observables of the Query's Tracked Observable types at completion; new_by_type keeps all types.
UPDATE runs r
SET status = 'succeeded', finished_at = now(), unique_observables = sqlc.arg(unique_observables), new_by_type = sqlc.arg(new_by_type)::jsonb,
    new_observables = (SELECT coalesce(sum((sqlc.arg(new_by_type)::jsonb ->> t)::int), 0)::int FROM unnest(q.tracked_types) AS t),
    updated_at = now()
FROM queries q
WHERE r.id = sqlc.arg(id) AND q.id = r.query_id AND r.status = 'extracting';

-- name: FailExtract :exec
UPDATE runs SET status = 'failed', finished_at = now(), error_reason = $2, updated_at = now()
WHERE id = $1 AND status = 'extracting';

-- name: ListRuns :many
SELECT id, scheduled_for, status, started_at, finished_at, pages_done, results, total_available, capped, quota_used,
       partial, failed_page, error_reason, unique_observables, new_observables, new_by_type, trigger
FROM runs
WHERE org_id = $1 AND query_id = $2
ORDER BY scheduled_for DESC
LIMIT $3 OFFSET $4;

-- name: CountRuns :one
SELECT count(*)::int FROM runs WHERE org_id = $1 AND query_id = $2;

-- name: RunByIdempotencyKey :one
SELECT id FROM runs WHERE query_id = $1 AND idempotency_key = $2;

-- name: InsertManualRun :one
-- A Run now: queued at once; fails on runs_one_active_per_query when the Query already has an active Run.
INSERT INTO runs (org_id, query_id, scheduled_for, trigger, requested_by, idempotency_key)
VALUES ($1, $2, clock_timestamp(), 'manual', $3, $4)
RETURNING id;

-- name: RunByID :one
SELECT id, scheduled_for, status, started_at, finished_at, pages_done, results, total_available, capped, quota_used,
       partial, failed_page, error_reason, unique_observables, new_observables, new_by_type, trigger
FROM runs
WHERE org_id = $1 AND id = $2;

-- name: ListEvents :many
-- A Query's Events by time, each with the complete Runs in the 7 days before and after it (count and average
-- Results; the average is 0 when there are none).
SELECT e.id, e.name, e.occurred_at, e.category, e.url, e.note, e.created_at, e.updated_at,
       b.runs AS runs_before, b.average AS avg_before, a.runs AS runs_after, a.average AS avg_after
FROM events e
CROSS JOIN LATERAL (
    SELECT count(*)::int AS runs, coalesce(avg(r.results), 0)::float8 AS average FROM runs r
    WHERE r.query_id = e.query_id AND r.status = 'succeeded'
      AND r.started_at >= e.occurred_at - interval '7 days' AND r.started_at < e.occurred_at
) b
CROSS JOIN LATERAL (
    SELECT count(*)::int AS runs, coalesce(avg(r.results), 0)::float8 AS average FROM runs r
    WHERE r.query_id = e.query_id AND r.status = 'succeeded'
      AND r.started_at >= e.occurred_at AND r.started_at < e.occurred_at + interval '7 days'
) a
WHERE e.org_id = $1 AND e.query_id = $2
ORDER BY e.occurred_at, e.created_at, e.id;

-- name: CreateEvent :one
INSERT INTO events (org_id, query_id, name, occurred_at, category, url, note, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id;

-- name: EventByID :one
SELECT id, name, occurred_at, category, url, note FROM events WHERE org_id = $1 AND query_id = $2 AND id = $3;

-- name: UpdateEvent :execrows
UPDATE events SET name = $4, occurred_at = $5, category = $6, url = $7, note = $8, updated_at = now()
WHERE org_id = $1 AND query_id = $2 AND id = $3;

-- name: DeleteEvent :execrows
DELETE FROM events WHERE org_id = $1 AND query_id = $2 AND id = $3;

-- name: UsableQueries :many
-- Which of these Queries exist in the Organization and are not deleted (members of a new Unified view).
SELECT id FROM queries WHERE org_id = @org_id AND id = ANY (@ids::uuid[]) AND NOT is_deleted;

-- name: CreateUnifiedView :one
INSERT INTO unified_views (org_id, name, folder_id, author_id, description)
VALUES (@org_id, @name, sqlc.narg(folder_id), @author_id, @description)
RETURNING id, created_at, updated_at;

-- name: AddViewMembers :exec
INSERT INTO unified_view_members (view_id, query_id, added_by)
SELECT @view_id, q, @added_by FROM unnest(@query_ids::uuid[]) AS q;

-- name: UnifiedViewByID :one
SELECT id, org_id, name, folder_id, author_id, created_at, updated_at, description
FROM unified_views
WHERE org_id = $1 AND id = $2;

-- name: ViewMembers :many
-- The member Queries of these views in brief, by name (deleted Queries are no members).
SELECT m.view_id, q.id, q.name, q.connector, q.status, q.tracked_types, m.added_at
FROM unified_view_members m
JOIN queries q ON q.id = m.query_id
WHERE m.view_id = ANY (@view_ids::uuid[]) AND NOT q.is_deleted
ORDER BY lower(q.name), q.id;

-- name: ListUnifiedViews :many
-- One page of the Organization's Unified views, newest first; empty filter arrays mean "any". A Connector filter
-- matches views with a member on it; the search matches view and member names.
SELECT v.id, v.org_id, v.name, v.folder_id, v.author_id, v.created_at, v.updated_at, v.description
FROM unified_views v
WHERE v.org_id = @org_id
  AND (cardinality(@authors::uuid[]) = 0 OR v.author_id = ANY (@authors::uuid[]))
  AND (cardinality(@connectors::text[]) = 0 OR EXISTS (
      SELECT 1 FROM unified_view_members m JOIN queries q ON q.id = m.query_id
      WHERE m.view_id = v.id AND NOT q.is_deleted AND q.connector = ANY (@connectors::text[])))
  AND (@search::text = '' OR v.name ILIKE '%' || @search::text || '%' OR EXISTS (
      SELECT 1 FROM unified_view_members m JOIN queries q ON q.id = m.query_id
      WHERE m.view_id = v.id AND NOT q.is_deleted AND q.name ILIKE '%' || @search::text || '%'))
ORDER BY v.created_at DESC, v.id
LIMIT @lim OFFSET @off;

-- name: CountUnifiedViews :one
SELECT count(*)::int
FROM unified_views v
WHERE v.org_id = @org_id
  AND (cardinality(@authors::uuid[]) = 0 OR v.author_id = ANY (@authors::uuid[]))
  AND (cardinality(@connectors::text[]) = 0 OR EXISTS (
      SELECT 1 FROM unified_view_members m JOIN queries q ON q.id = m.query_id
      WHERE m.view_id = v.id AND NOT q.is_deleted AND q.connector = ANY (@connectors::text[])))
  AND (@search::text = '' OR v.name ILIKE '%' || @search::text || '%' OR EXISTS (
      SELECT 1 FROM unified_view_members m JOIN queries q ON q.id = m.query_id
      WHERE m.view_id = v.id AND NOT q.is_deleted AND q.name ILIKE '%' || @search::text || '%'));

-- name: UnifiedViewFacets :many
-- Filter options with how many Unified views have each: Connectors of their members, and authors.
SELECT 'connector'::text AS facet, q.connector AS value, count(DISTINCT v.id)::int AS n
FROM unified_views v
JOIN unified_view_members m ON m.view_id = v.id
JOIN queries q ON q.id = m.query_id
WHERE v.org_id = $1 AND NOT q.is_deleted
GROUP BY q.connector
UNION ALL
SELECT 'author', v.author_id::text, count(*)::int FROM unified_views v WHERE v.org_id = $1 GROUP BY v.author_id;

-- name: ViewTree :many
-- Every Unified view in brief, for the sidebar tree.
SELECT id, name, folder_id FROM unified_views WHERE org_id = $1 ORDER BY lower(name), id;

-- name: RemoveQueryFromViews :exec
-- A deleted Query leaves its Unified views (docs/PRODUCT.md: Unified view); those views count as changed.
WITH removed AS (DELETE FROM unified_view_members WHERE query_id = $1 RETURNING view_id)
UPDATE unified_views SET updated_at = clock_timestamp() WHERE id IN (SELECT view_id FROM removed);

-- name: UpdateUnifiedView :one
-- Renames or moves a view only if it still has the expected version (its updated_at); no row otherwise.
UPDATE unified_views SET name = @name, description = @description, folder_id = sqlc.narg(folder_id), updated_at = clock_timestamp()
WHERE org_id = @org_id AND id = @id AND updated_at = @version
RETURNING updated_at;

-- name: LockUnifiedView :one
-- Locks a view for a member change (so two changes cannot pass the 2–50 limits together); no row when there is none.
SELECT id FROM unified_views WHERE org_id = $1 AND id = $2 FOR UPDATE;

-- name: CountViewMembers :one
SELECT count(*)::int FROM unified_view_members m JOIN queries q ON q.id = m.query_id
WHERE m.view_id = $1 AND NOT q.is_deleted;

-- name: AddNewViewMembers :execrows
-- Adds Queries that are not members yet (members keep their join time).
INSERT INTO unified_view_members (view_id, query_id, added_by)
SELECT @view_id, q, @added_by FROM unnest(@query_ids::uuid[]) AS q
ON CONFLICT (view_id, query_id) DO NOTHING;

-- name: RemoveViewMember :execrows
DELETE FROM unified_view_members WHERE view_id = $1 AND query_id = $2;

-- name: TouchUnifiedView :exec
-- A member change is a new version of the view.
UPDATE unified_views SET updated_at = clock_timestamp() WHERE id = $1;

-- name: DeleteUnifiedView :execrows
-- Members go with it (ON DELETE CASCADE); the Queries stay.
DELETE FROM unified_views WHERE org_id = $1 AND id = $2;

-- name: RunForEvaluation :one
SELECT r.id, r.org_id, r.query_id, r.status, r.results, coalesce(r.finished_at, now())::timestamptz AS finished_at,
       coalesce(r.started_at, r.created_at)::timestamptz AS started_at, q.name, q.tlp, q.confidence, q.connector, q.tracked_types
FROM runs r JOIN queries q ON q.id = r.query_id
WHERE r.id = $1;

-- name: PreviousResults :many
-- The Result counts of the Query's complete Runs that finished before this one, newest first.
SELECT results FROM runs
WHERE query_id = sqlc.arg(query_id) AND status = 'succeeded' AND id <> sqlc.arg(run_id) AND finished_at < sqlc.arg(before)
ORDER BY finished_at DESC
LIMIT sqlc.arg(max_runs);

-- name: CountCompleteRuns :one
SELECT count(*)::int FROM runs WHERE query_id = $1 AND status = 'succeeded';
