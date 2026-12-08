package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// UserStatus is derived from a User: Invited until they set a password, then Active, or Deactivated.
type UserStatus string

// The UserStatus values.
const (
	StatusInvited     UserStatus = "invited"
	StatusActive      UserStatus = "active"
	StatusDeactivated UserStatus = "deactivated"
)

// Status derives the user's status. A deactivated user stays deactivated whether or not they have a password.
func (u User) Status() UserStatus {
	switch {
	case !u.Active:
		return StatusDeactivated
	case u.PasswordSet || u.PasswordHash != "" || u.OIDCSubject != "":
		return StatusActive
	default:
		return StatusInvited
	}
}

// SetupPurpose says why a one-time password setup link was made.
type SetupPurpose string

const (
	// PurposeInvite lets a new user set their first password (also the link create-admin prints).
	PurposeInvite SetupPurpose = "invite"
	// PurposeReset lets a user who already had a password choose a new one; an Admin starts it.
	PurposeReset SetupPurpose = "reset"
)

// Link lifetimes (docs/PRODUCT.md, User): invitations 7 days, password resets 24 hours.
const (
	InviteLinkLifetime = 7 * 24 * time.Hour
	ResetLinkLifetime  = 24 * time.Hour
)

// SetupLinkFor returns the kind of link a user needs now and how long it stays valid: an invitation while
// they have never set a password, else a reset. Deactivated users get no link (ErrUserDeactivated).
func SetupLinkFor(u User) (SetupPurpose, time.Duration, error) {
	switch u.Status() {
	case StatusDeactivated:
		return "", 0, ErrUserDeactivated
	case StatusInvited:
		return PurposeInvite, InviteLinkLifetime, nil
	default:
		return PurposeReset, ResetLinkLifetime, nil
	}
}

// MaxDisplayNameLength bounds a display name (in characters).
const MaxDisplayNameLength = 200

// Errors of user management.
var (
	ErrLastAdmin       = errors.New("at least one active Admin must remain")
	ErrUserDeactivated = errors.New("this user is deactivated; reactivate them first")
)

// InvalidFieldError says which input field is not accepted (Field is a JSON Pointer, e.g. "/role").
type InvalidFieldError struct{ Field, Reason string }

func (e InvalidFieldError) Error() string { return e.Reason }

// CheckDisplayName trims a display name and checks its length; an empty name falls back to the email.
func CheckDisplayName(name, email string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return email, nil
	}
	if utf8.RuneCountInString(name) > MaxDisplayNameLength {
		return "", InvalidFieldError{
			Field:  "/displayName",
			Reason: fmt.Sprintf("Use at most %d characters.", MaxDisplayNameLength),
		}
	}
	return name, nil
}

// UserChange is an Admin's change to a user: a new role and/or active flag (nil = unchanged).
type UserChange struct {
	Role   *Role
	Active *bool
}

// Apply returns the user after the change, checking that at least one active Admin remains
// (activeAdmins counts the Organization's active Admins before the change, including u).
func (c UserChange) Apply(u User, activeAdmins int) (User, error) {
	next := u
	if c.Role != nil {
		if !c.Role.Valid() {
			return u, InvalidFieldError{Field: "/role", Reason: fmt.Sprintf("%q is not a role.", *c.Role)}
		}
		next.Role = *c.Role
	}
	if c.Active != nil {
		next.Active = *c.Active
	}
	wasAdmin := u.Active && u.Role == Admin
	staysAdmin := next.Active && next.Role == Admin
	if wasAdmin && !staysAdmin && activeAdmins <= 1 {
		return u, ErrLastAdmin
	}
	return next, nil
}

// EndsSessions reports whether a change from u to next must end the user's sessions (ADR-0010: a role
// change or deactivation).
func EndsSessions(u, next User) bool {
	return u.Role != next.Role || (u.Active && !next.Active)
}
