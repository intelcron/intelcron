-- Locks for the intel context.

-- name: LockOrgObservableState :one
-- Takes the Organization's Observable state lock until the transaction ends (ADR-0013) and reads the clock under it: the
-- version of the rows written while holding it.
SELECT pg_advisory_xact_lock(hashtextextended('org_observable_state:' || @org_id::text, 0))::text AS locked,
       clock_timestamp()::timestamptz AS version;
