package command_test

import (
	"context"
	"errors"
	"testing"

	"github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

type store struct{ reached bool }

func (s *store) CreateQuery(_ context.Context, q domain.Query) (domain.Query, error) {
	s.reached = true
	q.ID = "q1"
	return q, nil
}

func (s *store) FolderExists(context.Context, string, string) (bool, error) { return true, nil }

func (s *store) CreateFolder(_ context.Context, f domain.Folder, _ string) (domain.Folder, error) {
	s.reached = true
	return f, nil
}

// TestPermissions: Analysts and Admins create Queries and Folders; Viewers only read (docs/permissions.md).
func TestPermissions(t *testing.T) {
	valid := domain.Query{
		Name:        "S7 (NL)",
		Connector:   "shodan",
		QueryString: "port:102",
		Schedule:    domain.Schedule{Kind: domain.SchedulePreset, Value: "daily"},
	}
	useCases := map[string]func(context.Context, *store) error{
		"create Query": func(ctx context.Context, s *store) error {
			_, err := command.CreateQuery{Store: s}.Handle(ctx, valid)
			return err
		},
		"create Folder": func(ctx context.Context, s *store) error {
			_, err := command.CreateFolder{Store: s}.Handle(ctx, "OT", "")
			return err
		},
	}
	for name, run := range useCases {
		for role, want := range map[auth.Role]error{
			auth.RoleAdmin:   nil,
			auth.RoleAnalyst: nil,
			auth.RoleViewer:  auth.ErrForbidden,
		} {
			s := &store{}
			err := run(auth.WithPrincipal(context.Background(), auth.Principal{UserID: "u", OrgID: "o", Role: role}), s)
			if !errors.Is(err, want) || s.reached != (want == nil) {
				t.Errorf("%s as %s: %v (reached %v)", name, role, err, s.reached)
			}
		}
		if err := run(context.Background(), &store{}); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("%s anonymous: %v", name, err)
		}
	}
}

func TestCreateQuerySetsAuthorAndOrganization(t *testing.T) {
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{UserID: "ana", OrgID: "org", Role: auth.RoleAnalyst})
	q, err := command.CreateQuery{Store: &store{}}.Handle(ctx, domain.Query{
		OrgID: "other-org", AuthorID: "someone-else", Name: "x", Connector: "shodan", QueryString: "port:22",
		Schedule: domain.Schedule{Kind: domain.SchedulePreset, Value: "hourly"},
	})
	if err != nil || q.OrgID != "org" || q.AuthorID != "ana" {
		t.Errorf("Organization and author come from the session: %+v %v", q, err)
	}
}
