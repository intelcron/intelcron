package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/identity/app/query"
	"github.com/intelcron/intelcron/internal/identity/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// store answers every call with a user of the caller's Organization; reached reports whether a use case
// got past its permission check.
type store struct{ reached bool }

func (s *store) InviteUser(_ context.Context, u domain.User, _ command.SetupLink) (domain.User, error) {
	s.reached = true
	return u, nil
}

func (s *store) ChangeUser(
	_ context.Context,
	_, _ string,
	change func(domain.User, int) (domain.User, error),
) (domain.User, error) {
	s.reached = true
	return change(domain.User{Role: domain.Viewer, Active: true}, 1)
}

func (s *store) CreateSetupLink(
	_ context.Context,
	_, _ string,
	_ []byte,
	decide func(domain.User) (domain.SetupPurpose, time.Time, error),
) (domain.User, error) {
	s.reached = true
	_, _, err := decide(domain.User{Active: true})
	return domain.User{}, err
}

func (s *store) ListUsers(context.Context, string, int, int) ([]domain.User, int, error) {
	s.reached = true
	return nil, 0, nil
}

// TestUserManagementPermissions: only Admins manage users (ADR-0010, docs/permissions.md).
func TestUserManagementPermissions(t *testing.T) {
	analyst := domain.Analyst
	useCases := map[string]func(context.Context, *store) error{
		"list users": func(ctx context.Context, s *store) error {
			_, err := query.ListUsers{Store: s}.Handle(ctx, nil, nil)
			return err
		},
		"invite user": func(ctx context.Context, s *store) error {
			_, err := command.InviteUser{Store: s, Now: time.Now}.Handle(ctx, "new@example.org", "", domain.Viewer)
			return err
		},
		"change user": func(ctx context.Context, s *store) error {
			_, err := command.ChangeUser{Store: s}.Handle(ctx, "id", domain.UserChange{Role: &analyst})
			return err
		},
		"create setup link": func(ctx context.Context, s *store) error {
			_, err := command.CreateSetupLink{Store: s, Now: time.Now}.Handle(ctx, "id")
			return err
		},
	}
	roles := map[string]struct {
		ctx     context.Context
		wantErr error
	}{
		"anonymous": {t.Context(), auth.ErrUnauthenticated},
		"viewer": {
			auth.WithPrincipal(t.Context(), auth.Principal{Role: auth.RoleViewer}),
			auth.ErrForbidden,
		},
		"analyst": {
			auth.WithPrincipal(t.Context(), auth.Principal{Role: auth.RoleAnalyst}),
			auth.ErrForbidden,
		},
		"admin": {auth.WithPrincipal(t.Context(), auth.Principal{Role: auth.RoleAdmin}), nil},
	}
	for ucName, run := range useCases {
		for roleName, r := range roles {
			s := &store{}
			err := run(r.ctx, s)
			if !errors.Is(err, r.wantErr) {
				t.Errorf("%s as %s: %v, want %v", ucName, roleName, err, r.wantErr)
			}
			if s.reached != (r.wantErr == nil) {
				t.Errorf("%s as %s: store reached = %v", ucName, roleName, s.reached)
			}
		}
	}
}
