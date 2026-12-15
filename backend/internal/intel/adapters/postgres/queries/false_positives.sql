-- False positive marks (ADR-0012): the history of every change, with who and the note. The current marks are the
-- latest change per (Organization, Observable, Query) that is not an unmark; ClickHouse keeps a copy without personal data.

-- name: CurrentMarks :many
-- The current marks on Observables with these types and values (for any Query or the whole Organization), with who and
-- the note. Callers keep the exact (type, value) pairs they asked for.
SELECT query_id, observable_type, observable_value, reason, note, changed_by, changed_at FROM (
    SELECT DISTINCT ON (observable_type, observable_value, query_id)
           query_id, observable_type, observable_value, action, reason, note, changed_by, changed_at
    FROM false_positive_changes
    WHERE org_id = @org_id AND observable_type = ANY (@observable_types::text[]) AND observable_value = ANY (@observable_values::text[])
    ORDER BY observable_type, observable_value, query_id, changed_at DESC
) latest
WHERE action <> 'unmark';

-- name: InsertChange :one
-- One change to a mark; its time is the mark's version in ClickHouse.
INSERT INTO false_positive_changes (org_id, query_id, observable_type, observable_value, action, reason, note, changed_by)
VALUES (@org_id, sqlc.narg(query_id), @observable_type, @observable_value, @action, sqlc.narg(reason), sqlc.narg(note), @changed_by)
RETURNING changed_at;

-- name: ChangesAfter :many
-- All changes in id order, for copying the marks to ClickHouse in pages (each change carries its own version, so
-- the order does not matter).
SELECT id, org_id, query_id, observable_type, observable_value, action, reason, changed_at
FROM false_positive_changes
WHERE id > @after
ORDER BY id
LIMIT @page_size;
