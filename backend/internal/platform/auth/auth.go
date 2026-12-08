// Package auth carries who is signed in through a request's context (ADR-0010). It is a small shared
// kernel: identity's ports put the Principal in the context; every context's app layer reads it to
// check permissions. It holds no rules about who may do what.
package auth

import (
	"context"
	"errors"
	"net/netip"
	"slices"
)

// Role is a User's role (docs/PRODUCT.md, Users & roles).
type Role string

// The roles (docs/PRODUCT.md: Users & roles).
const (
	RoleAdmin   Role = "admin"
	RoleAnalyst Role = "analyst"
	RoleViewer  Role = "viewer"
)

// Principal is the signed-in user of a request.
type Principal struct {
	UserID string
	OrgID  string
	Role   Role
}

// Request is per-request data identity's ports need (client address for rate limiting, the session
// cookie for signing out).
type Request struct {
	ClientIP     netip.Addr
	SessionToken string
	// SessionErr is why the session cookie could not be checked (a database failure), so an operation that
	// needs a session fails with it (a 500) instead of answering "not signed in".
	SessionErr error
}

var (
	// ErrUnauthenticated means no valid session: the API answers 401.
	ErrUnauthenticated = errors.New("not signed in")
	// ErrForbidden means signed in, but not allowed: the API answers 403.
	ErrForbidden = errors.New("not allowed")
)

type principalKey struct{}
type requestKey struct{}

// WithPrincipal returns ctx with the signed-in user.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the signed-in user, if any.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// Require returns the signed-in user, or ErrUnauthenticated.
func Require(ctx context.Context) (Principal, error) {
	if p, ok := PrincipalFrom(ctx); ok {
		return p, nil
	}
	return Principal{}, ErrUnauthenticated
}

// RequireRole returns the signed-in user if they have one of roles, ErrForbidden if they do not, or
// ErrUnauthenticated.
func RequireRole(ctx context.Context, roles ...Role) (Principal, error) {
	p, err := Require(ctx)
	if err != nil {
		return p, err
	}
	if slices.Contains(roles, p.Role) {
		return p, nil
	}
	return p, ErrForbidden
}

// WithRequest returns ctx with request data.
func WithRequest(ctx context.Context, r Request) context.Context {
	return context.WithValue(ctx, requestKey{}, r)
}

// RequestFrom returns the request data (zero value when absent).
func RequestFrom(ctx context.Context) Request {
	r, _ := ctx.Value(requestKey{}).(Request)
	return r
}
