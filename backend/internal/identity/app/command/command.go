// Package command holds the identity context's state-changing use cases (ADR-0007, ADR-0010): signing in
// and out with a password or single sign-on, setting a password with a one-time link, managing users
// (invite, change role or active flag, new setup links) and creating the first Admin.
package command

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/intelcron/intelcron/internal/identity/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// Store is the persistence the commands need (implemented by adapters/postgres).
type Store interface {
	UserByEmail(ctx context.Context, email string) (domain.User, error) // domain.ErrNotFound
	// RecordSignInAttempt records a sign-in attempt as a failure before the password is checked, so attempts
	// made at the same time count against each other. It returns the attempt's id and the failures since
	// since for this email and client address, not counting this attempt.
	RecordSignInAttempt(
		ctx context.Context,
		email string,
		ip netip.Addr,
		since time.Time,
	) (int64, domain.SignInFailures, error)
	// DeleteSignInAttempt removes an attempt that did not get to check a password (rate limited).
	DeleteSignInAttempt(ctx context.Context, id int64) error
	// ClearSignInFailures removes the email's failures (and so the attempt) after a correct password.
	ClearSignInFailures(ctx context.Context, email string) error
	CreateSession(ctx context.Context, tokenHash []byte, userID, orgID string, expiresAt time.Time) error
	DeleteSession(ctx context.Context, tokenHash []byte) error
	// PasswordSetupTokenUsable reports whether a token is known, unused and not expired, without using it.
	PasswordSetupTokenUsable(ctx context.Context, tokenHash []byte) (bool, error)
	// CompletePasswordSetup consumes a valid token, sets the password hash and ends the user's sessions,
	// in one transaction. It returns domain.ErrTokenInvalid for unknown, used or expired tokens.
	CompletePasswordSetup(ctx context.Context, tokenHash []byte, passwordHash string) error
	// CreateAdmin creates the Organization if there is none (named orgName), an Admin and a setup token,
	// in one transaction. It returns domain.ErrEmailTaken when the email exists.
	CreateAdmin(
		ctx context.Context,
		orgName, email, displayName string,
		tokenHash []byte,
		tokenExpiresAt time.Time,
	) error
}

// PasswordHasher hashes and verifies passwords (Argon2id, adapters/password).
type PasswordHasher interface {
	Hash(ctx context.Context, password string) (string, error)
	Verify(ctx context.Context, password, hash string) (bool, error)
}

// Clock returns the current time (tests use a fixed one).
type Clock func() time.Time

// SignedIn is the outcome of a successful sign-in.
type SignedIn struct {
	SessionToken string
	ExpiresAt    time.Time
	User         domain.User
}

// SignIn checks credentials, applies the rate limits and starts a session (ADR-0010).
type SignIn struct {
	Store  Store
	Hasher PasswordHasher
	Now    Clock
	// DummyHash is verified when the user does not exist, so both cases take about as long.
	DummyHash string
	// AdminsOnly allows password sign-in for Admins only (INTELCRON_LOCAL_SIGNIN=admins; others use SSO).
	AdminsOnly bool
}

// RefusedSignInError is a refused password sign-in of a user who exists: UserID is for the log line (ADR-0016),
// never for the answer, which must not tell whether an email has an account. Err is
// domain.ErrInvalidCredentials or domain.ErrPasswordSignInAdmin.
type RefusedSignInError struct {
	UserID string
	Err    error
}

func (e RefusedSignInError) Error() string { return e.Err.Error() }

// Unwrap returns Err, so errors.Is matches the domain error.
func (e RefusedSignInError) Unwrap() error { return e.Err }

// Handle signs in. Errors: domain.ErrInvalidCredentials, domain.RateLimitedError,
// domain.ErrPasswordSignInAdmin (right password, but this role must use SSO) or an infrastructure error; the
// first and last come as a RefusedSignInError when the email belongs to a user.
// A session the request already had ends: every sign-in gets a new session token (ADR-0010).
func (c SignIn) Handle(ctx context.Context, email, password string) (SignedIn, error) {
	now := c.Now()
	email = domain.NormalizeEmail(email)
	ip := auth.RequestFrom(ctx).ClientIP
	if !ip.IsValid() {
		ip = netip.IPv6Unspecified()
	}

	attempt, failures, err := c.Store.RecordSignInAttempt(ctx, email, ip, now.Add(-domain.SignInWindow))
	if err != nil {
		return SignedIn{}, err
	}
	if ok, wait := domain.SignInAllowed(failures, now); !ok {
		// Refused attempts do not count, so the limit ends SignInWindow after the failures that caused it.
		if err := c.Store.DeleteSignInAttempt(ctx, attempt); err != nil {
			return SignedIn{}, err
		}
		return SignedIn{}, domain.RateLimitedError{RetryAfter: wait}
	}

	user, err := c.Store.UserByEmail(ctx, email)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		user = domain.User{}
	case err != nil:
		return SignedIn{}, err
	}
	hash := user.PasswordHash
	if hash == "" || !user.Active {
		hash = c.DummyHash
	}
	ok, err := c.Hasher.Verify(ctx, password, hash)
	if err != nil {
		return SignedIn{}, err
	}
	if !ok || user.ID == "" || user.PasswordHash == "" || !user.Active {
		// The attempt stays recorded as a failure.
		if user.ID == "" {
			return SignedIn{}, domain.ErrInvalidCredentials
		}
		return SignedIn{}, RefusedSignInError{UserID: user.ID, Err: domain.ErrInvalidCredentials}
	}

	if err := c.Store.ClearSignInFailures(ctx, email); err != nil {
		return SignedIn{}, err
	}
	// Checked after the password, so it only tells someone who knows the password that SSO is required.
	if !domain.PasswordSignInAllowed(user.Role, c.AdminsOnly) {
		return SignedIn{}, RefusedSignInError{UserID: user.ID, Err: domain.ErrPasswordSignInAdmin}
	}
	return startSession(ctx, c.Store, user, now)
}

// startSession ends the request's current session, if any, and starts a new one for user.
func startSession(ctx context.Context, store Store, user domain.User, now time.Time) (SignedIn, error) {
	if old := auth.RequestFrom(ctx).SessionToken; old != "" {
		if err := store.DeleteSession(ctx, domain.HashToken(old)); err != nil {
			return SignedIn{}, err
		}
	}
	token, tokenHash := domain.NewToken()
	expires := now.Add(domain.SessionMaxAge)
	if err := store.CreateSession(ctx, tokenHash, user.ID, user.OrgID, expires); err != nil {
		return SignedIn{}, err
	}
	return SignedIn{SessionToken: token, ExpiresAt: expires, User: user}, nil
}

// SignOut ends the session of the request, if any.
type SignOut struct{ Store Store }

// Handle signs out; it is not an error when there is no session.
func (c SignOut) Handle(ctx context.Context) error {
	token := auth.RequestFrom(ctx).SessionToken
	if token == "" {
		return nil
	}
	return c.Store.DeleteSession(ctx, domain.HashToken(token))
}

// CompletePasswordSetup sets a password with a one-time setup token.
type CompletePasswordSetup struct {
	Store  Store
	Hasher PasswordHasher
}

// Handle checks the password rules and the token, hashes the password, then uses up the token. Errors:
// domain.PasswordError, domain.ErrTokenInvalid. The token is checked before hashing, so requests without a
// valid link cost no Argon2id work (each hash takes ~19 MiB and one of a few shared slots).
func (c CompletePasswordSetup) Handle(ctx context.Context, token, password string) error {
	if err := domain.CheckPassword(password); err != nil {
		return err
	}
	if strings.TrimSpace(token) == "" {
		return domain.ErrTokenInvalid
	}
	tokenHash := domain.HashToken(token)
	usable, err := c.Store.PasswordSetupTokenUsable(ctx, tokenHash)
	if err != nil {
		return err
	}
	if !usable {
		return domain.ErrTokenInvalid
	}
	hash, err := c.Hasher.Hash(ctx, password)
	if err != nil {
		return err
	}
	// The token may have been used meanwhile: this uses it up only if it is still valid (else ErrTokenInvalid).
	return c.Store.CompletePasswordSetup(ctx, tokenHash, hash)
}

// CreateAdmin creates an Admin (and the Organization on a fresh install) and returns a one-time setup
// token for their password. Used by `intelcron create-admin`, not by the API.
type CreateAdmin struct {
	Store Store
	Now   Clock
}

// Handle validates the input and creates the Admin. orgName is required only on a fresh install.
func (c CreateAdmin) Handle(
	ctx context.Context,
	orgName, email, displayName string,
) (token string, expires time.Time, err error) {
	email = domain.NormalizeEmail(email)
	if err := domain.CheckEmail(email); err != nil {
		return "", time.Time{}, err
	}
	name, err := domain.CheckDisplayName(displayName, email)
	if err != nil {
		return "", time.Time{}, err
	}
	token, hash := domain.NewToken()
	expires = c.Now().Add(domain.InviteLinkLifetime) // an invitation, like any other (docs/PRODUCT.md, User)
	if err := c.Store.CreateAdmin(ctx, strings.TrimSpace(orgName), email, name, hash, expires); err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}
