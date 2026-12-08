// Package domain holds the identity context's rules (standard library only): users and roles, password
// and email rules, session lifetimes, sign-in rate limits and one-time tokens (ADR-0010, docs/PRODUCT.md).
package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Role is a User's role. There is no separate Owner role (docs/PRODUCT.md).
type Role string

// The roles (docs/PRODUCT.md: Users & roles).
const (
	Admin   Role = "admin"
	Analyst Role = "analyst"
	Viewer  Role = "viewer"
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool { return r == Admin || r == Analyst || r == Viewer }

// User is a person in an Organization.
type User struct {
	ID          string
	OrgID       string
	Email       string
	DisplayName string
	Role        Role
	// PasswordHash is empty until the user sets a password (or for SSO-only users). Lists leave it empty
	// and only fill PasswordSet.
	PasswordHash string
	PasswordSet  bool
	// OIDCSubject is the identity provider's `sub` for a user linked to SSO; empty otherwise.
	OIDCSubject string
	Active      bool
	CreatedAt   time.Time
}

// Password rules (docs/PRODUCT.md, User): 15–128 characters, no composition rules.
const (
	MinPasswordLength = 15
	MaxPasswordLength = 128
)

// Session lifetimes (ADR-0010).
const (
	SessionIdleTimeout = 8 * time.Hour
	SessionMaxAge      = 7 * 24 * time.Hour
)

// Errors returned by the identity use cases.
var (
	ErrNotFound           = errors.New("not found")
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrTokenInvalid       = errors.New("this link is invalid, already used or expired")
	ErrEmailTaken         = errors.New("a user with this email already exists")
)

// RateLimitedError means too many failed sign-ins; RetryAfter says when to try again.
type RateLimitedError struct{ RetryAfter time.Duration }

func (e RateLimitedError) Error() string {
	return fmt.Sprintf("too many failed sign-in attempts; try again in %s", e.RetryAfter.Round(time.Second))
}

// CheckPassword applies the password rules; a password they do not accept is an InvalidFieldError on
// "/password".
func CheckPassword(password string) error {
	n := utf8.RuneCountInString(password)
	var reason string
	switch {
	case n < MinPasswordLength:
		reason = fmt.Sprintf("Use at least %d characters.", MinPasswordLength)
	case n > MaxPasswordLength:
		reason = fmt.Sprintf("Use at most %d characters.", MaxPasswordLength)
	default:
		return nil
	}
	return InvalidFieldError{Field: "/password", Reason: reason}
}

// NormalizeEmail returns the canonical form used to identify users (case-insensitive, trimmed).
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// CheckEmail does a basic shape check on a normalized email address (delivery proves the rest).
func CheckEmail(email string) error {
	at := strings.LastIndex(email, "@")
	hasLocalAndDomain := at >= 1 && at < len(email)-1
	tooLong := len(email) > 320 // RFC 5321 limits
	hasSpace := strings.ContainsAny(email, " \t\r\n")
	if !hasLocalAndDomain || tooLong || hasSpace {
		return fmt.Errorf("%q is not a valid email address", email)
	}
	return nil
}
