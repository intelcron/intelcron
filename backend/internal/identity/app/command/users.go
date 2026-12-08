package command

import (
	"context"
	"time"

	"github.com/intelcron/intelcron/internal/identity/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// UsersStore is the persistence user management needs (implemented by adapters/postgres).
type UsersStore interface {
	// InviteUser creates the user and their invitation link in one transaction (domain.ErrEmailTaken).
	InviteUser(ctx context.Context, u domain.User, link SetupLink) (domain.User, error)
	// ChangeUser runs change in one transaction with the Organization's active Admins and the user locked,
	// stores the result, ends the user's sessions when domain.EndsSessions says so and cancels their
	// unused links when they are deactivated (domain.ErrNotFound).
	ChangeUser(
		ctx context.Context,
		orgID, userID string,
		change func(u domain.User, activeAdmins int) (domain.User, error),
	) (domain.User, error)
	// CreateSetupLink loads the user, asks decide which link they need, cancels their unused links and
	// stores the new one, in one transaction (domain.ErrNotFound).
	CreateSetupLink(
		ctx context.Context,
		orgID, userID string,
		tokenHash []byte,
		decide func(u domain.User) (domain.SetupPurpose, time.Time, error),
	) (domain.User, error)
}

// SetupLink is a one-time password setup link as stored: only the token's hash.
type SetupLink struct {
	TokenHash []byte
	Purpose   domain.SetupPurpose
	ExpiresAt time.Time
}

// IssuedLink is a new one-time link for a user. Token is a secret: it goes to the Admin (or by email)
// once and is never logged.
type IssuedLink struct {
	User      domain.User
	Token     string
	Purpose   domain.SetupPurpose
	ExpiresAt time.Time
}

// InviteUser adds a user to the Admin's Organization with a role and an invitation link (ADR-0010).
type InviteUser struct {
	Store UsersStore
	Now   Clock
}

// Handle requires an Admin. Errors: domain.InvalidFieldError, domain.ErrEmailTaken, auth errors.
func (c InviteUser) Handle(ctx context.Context, email, displayName string, role domain.Role) (IssuedLink, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return IssuedLink{}, err
	}
	email = domain.NormalizeEmail(email)
	if err := domain.CheckEmail(email); err != nil {
		return IssuedLink{}, domain.InvalidFieldError{Field: "/email", Reason: "Enter a valid email address."}
	}
	if !role.Valid() {
		return IssuedLink{}, domain.InvalidFieldError{Field: "/role", Reason: "Choose Admin, Analyst or Viewer."}
	}
	name, err := domain.CheckDisplayName(displayName, email)
	if err != nil {
		return IssuedLink{}, err
	}
	token, hash := domain.NewToken()
	link := SetupLink{TokenHash: hash, Purpose: domain.PurposeInvite, ExpiresAt: c.Now().Add(domain.InviteLinkLifetime)}
	u, err := c.Store.InviteUser(
		ctx,
		domain.User{OrgID: p.OrgID, Email: email, DisplayName: name, Role: role, Active: true},
		link,
	)
	if err != nil {
		return IssuedLink{}, err
	}
	return IssuedLink{User: u, Token: token, Purpose: link.Purpose, ExpiresAt: link.ExpiresAt}, nil
}

// ChangeUser changes a user's role and/or active flag; at least one active Admin always remains.
type ChangeUser struct{ Store UsersStore }

// Handle requires an Admin. Errors: domain.ErrNotFound, domain.InvalidFieldError, domain.ErrLastAdmin,
// auth errors.
func (c ChangeUser) Handle(ctx context.Context, userID string, change domain.UserChange) (domain.User, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return domain.User{}, err
	}
	return c.Store.ChangeUser(ctx, p.OrgID, userID, change.Apply)
}

// CreateSetupLink makes a new one-time link for a user: an invitation again while they never set a
// password, else a password reset. It cancels their earlier unused links.
type CreateSetupLink struct {
	Store UsersStore
	Now   Clock
}

// Handle requires an Admin. Errors: domain.ErrNotFound, domain.ErrUserDeactivated, auth errors.
func (c CreateSetupLink) Handle(ctx context.Context, userID string) (IssuedLink, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return IssuedLink{}, err
	}
	token, hash := domain.NewToken()
	var issued IssuedLink
	u, err := c.Store.CreateSetupLink(
		ctx,
		p.OrgID,
		userID,
		hash,
		func(u domain.User) (domain.SetupPurpose, time.Time, error) {
			purpose, lifetime, err := domain.SetupLinkFor(u)
			issued.Purpose, issued.ExpiresAt = purpose, c.Now().Add(lifetime)
			return purpose, issued.ExpiresAt, err
		},
	)
	if err != nil {
		return IssuedLink{}, err
	}
	issued.User, issued.Token = u, token
	return issued, nil
}
