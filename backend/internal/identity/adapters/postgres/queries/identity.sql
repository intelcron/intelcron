-- name: FirstOrganization :one
-- One Organization per instance (docs/PRODUCT.md); several need the Organization from the request instead.
SELECT id, name FROM organizations ORDER BY created_at LIMIT 1;

-- name: CreateOrganization :one
INSERT INTO organizations (name) VALUES ($1) RETURNING id;

-- name: CreateUser :one
INSERT INTO users (org_id, email, display_name, role)
VALUES ($1, $2, $3, $4)
RETURNING id, created_at;

-- name: UserByEmail :one
-- Not scoped to an Organization: there is one per instance (docs/PRODUCT.md). Emails are unique per
-- Organization only, so several Organizations need the Organization here.
SELECT *
FROM users
WHERE email = $1;

-- name: UserByID :one
SELECT *
FROM users
WHERE id = $1;

-- name: SetPassword :exec
UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, org_id, expires_at) VALUES ($1, $2, $3, $4);

-- name: SessionPrincipal :one
SELECT s.user_id, s.org_id, s.last_seen_at, s.expires_at, u.role, u.active
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1;

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = now() WHERE token_hash = $1;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = $1;

-- name: CreatePasswordSetupToken :exec
INSERT INTO password_setup_tokens (token_hash, user_id, purpose, expires_at) VALUES ($1, $2, $3, $4);

-- name: DeleteUnusedPasswordSetupTokens :exec
-- A new link (or deactivation) cancels the user's earlier links that were not used yet.
DELETE FROM password_setup_tokens WHERE user_id = $1 AND used_at IS NULL;

-- name: PasswordSetupTokenUsable :one
-- Whether a token is known, unused and not expired, without using it up.
SELECT EXISTS (
    SELECT 1 FROM password_setup_tokens WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()
)::bool;

-- name: UsePasswordSetupToken :one
-- Atomically consumes a valid token; returns no row when it is unknown, used or expired.
UPDATE password_setup_tokens
SET used_at = now()
WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()
RETURNING user_id;

-- name: RecordSignInAttempt :one
-- A sign-in attempt is recorded as a failure before the password is checked (and removed when it succeeds or
-- is refused by the rate limit), so parallel attempts count against each other.
INSERT INTO sign_in_failures (email, client_ip) VALUES ($1, $2) RETURNING id;

-- name: DeleteSignInAttempt :exec
DELETE FROM sign_in_failures WHERE id = $1;

-- name: RecentSignInFailures :one
-- Failures in the window for this email and for this client address, apart from the attempt @own, and the
-- oldest of each (for Retry-After).
SELECT
    count(*) FILTER (WHERE email = @email)::int                     AS by_email,
    count(*) FILTER (WHERE client_ip = @client_ip)::int             AS by_ip,
    coalesce(min(failed_at) FILTER (WHERE email = @email), now())::timestamptz AS oldest_by_email,
    coalesce(min(failed_at) FILTER (WHERE client_ip = @client_ip), now())::timestamptz AS oldest_by_ip
FROM sign_in_failures
WHERE failed_at > @since AND (email = @email OR client_ip = @client_ip) AND id <> @own;

-- name: DeleteSignInFailures :exec
DELETE FROM sign_in_failures WHERE email = $1;

-- name: PruneSignInFailures :exec
DELETE FROM sign_in_failures WHERE failed_at < $1;

-- name: ListUsers :many
SELECT *
FROM users
WHERE org_id = $1
ORDER BY lower(display_name), id
LIMIT $2 OFFSET $3;

-- name: CountUsers :one
SELECT count(*)::int FROM users WHERE org_id = $1;

-- name: LockActiveAdmins :one
-- Locks the Organization's active Admins (in id order, so concurrent changes cannot deadlock) and counts
-- them: the "at least one active Admin" rule holds even when two Admins change roles at the same time.
SELECT count(*)::int
FROM (SELECT id FROM users WHERE org_id = $1 AND role = 'admin' AND active ORDER BY id FOR UPDATE) admins;

-- name: UserInOrgForUpdate :one
SELECT *
FROM users
WHERE org_id = $1 AND id = $2
FOR UPDATE;

-- name: UpdateUserRoleActive :exec
UPDATE users SET role = $3, active = $4, updated_at = now() WHERE org_id = $1 AND id = $2;

-- name: CreateOIDCSignIn :exec
INSERT INTO oidc_sign_ins (state_hash, browser_hash, nonce, code_verifier, return_url, expires_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: PruneOIDCSignIns :exec
DELETE FROM oidc_sign_ins WHERE expires_at < now();

-- name: TakeOIDCSignIn :one
-- Uses up a sign-in in progress; returns no row when it is unknown, already used or expired.
DELETE FROM oidc_sign_ins
WHERE state_hash = $1 AND expires_at > now()
RETURNING browser_hash, nonce, code_verifier, return_url, expires_at;

-- name: UserByOIDCSubjectForUpdate :one
SELECT *
FROM users
WHERE org_id = $1 AND oidc_subject = $2
FOR UPDATE;

-- name: UserByEmailInOrgForUpdate :one
SELECT *
FROM users
WHERE org_id = $1 AND email = $2
FOR UPDATE;

-- name: LinkOIDCSubject :exec
UPDATE users SET oidc_subject = $3, updated_at = now() WHERE org_id = $1 AND id = $2;

-- name: UserNamesByIDs :many
-- Display names of some users of an Organization (other contexts show authors).
SELECT id, display_name FROM users WHERE org_id = $1 AND id = ANY (@ids::uuid[]);
