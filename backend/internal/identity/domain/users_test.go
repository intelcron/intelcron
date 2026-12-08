package domain

import (
	"errors"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestUserStatus(t *testing.T) {
	cases := map[string]struct {
		u    User
		want UserStatus
	}{
		"invited":            {User{Active: true}, StatusInvited},
		"active (hash)":      {User{Active: true, PasswordHash: "$argon2id$"}, StatusActive},
		"active (list)":      {User{Active: true, PasswordSet: true}, StatusActive},
		"deactivated":        {User{Active: false, PasswordSet: true}, StatusDeactivated},
		"deactivated invite": {User{Active: false}, StatusDeactivated},
	}
	for name, c := range cases {
		if got := c.u.Status(); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

func TestSetupLinkFor(t *testing.T) {
	if p, d, err := SetupLinkFor(User{Active: true}); p != PurposeInvite || d != InviteLinkLifetime || err != nil {
		t.Errorf("invited user: %s %s %v", p, d, err)
	}
	if p, d, err := SetupLinkFor(User{Active: true, PasswordSet: true}); p != PurposeReset || d != ResetLinkLifetime ||
		err != nil {
		t.Errorf("active user: %s %s %v", p, d, err)
	}
	if _, _, err := SetupLinkFor(User{PasswordSet: true}); !errors.Is(err, ErrUserDeactivated) {
		t.Errorf("deactivated user: %v", err)
	}
}

func TestUserChangeKeepsAnActiveAdmin(t *testing.T) {
	admin := User{Role: Admin, Active: true}
	analyst := User{Role: Analyst, Active: true}
	cases := map[string]struct {
		u       User
		change  UserChange
		admins  int
		wantErr error
	}{
		"demote the last Admin":            {admin, UserChange{Role: ptr(Analyst)}, 1, ErrLastAdmin},
		"deactivate the last Admin":        {admin, UserChange{Active: ptr(false)}, 1, ErrLastAdmin},
		"demote one of two Admins":         {admin, UserChange{Role: ptr(Viewer)}, 2, nil},
		"last Admin stays Admin":           {admin, UserChange{Role: ptr(Admin), Active: ptr(true)}, 1, nil},
		"promote an Analyst":               {analyst, UserChange{Role: ptr(Admin)}, 1, nil},
		"deactivate an Analyst":            {analyst, UserChange{Active: ptr(false)}, 1, nil},
		"deactivated Admin, no Admin left": {User{Role: Admin}, UserChange{Role: ptr(Viewer)}, 0, nil},
	}
	for name, c := range cases {
		_, err := c.change.Apply(c.u, c.admins)
		if !errors.Is(err, c.wantErr) {
			t.Errorf("%s: %v, want %v", name, err, c.wantErr)
		}
	}
	var invalid InvalidFieldError
	if _, err := (UserChange{Role: ptr(Role("owner"))}).Apply(analyst, 1); !errors.As(err, &invalid) ||
		invalid.Field != "/role" {
		t.Errorf("unknown role: %v", err)
	}
}

func TestEndsSessions(t *testing.T) {
	u := User{Role: Analyst, Active: true}
	if EndsSessions(u, u) {
		t.Error("no change must keep sessions")
	}
	if !EndsSessions(u, User{Role: Viewer, Active: true}) {
		t.Error("role change must end sessions")
	}
	if !EndsSessions(u, User{Role: Analyst}) {
		t.Error("deactivation must end sessions")
	}
	if EndsSessions(User{Role: Analyst}, u) {
		t.Error("reactivation has no sessions to end")
	}
}

func TestCheckDisplayName(t *testing.T) {
	if n, err := CheckDisplayName("  ", "a@example.org"); n != "a@example.org" || err != nil {
		t.Errorf("empty name: %q %v", n, err)
	}
	if n, err := CheckDisplayName(" Ada ", "a@example.org"); n != "Ada" || err != nil {
		t.Errorf("trimmed name: %q %v", n, err)
	}
	long := make([]rune, MaxDisplayNameLength+1)
	for i := range long {
		long[i] = 'x'
	}
	if _, err := CheckDisplayName(string(long), ""); err == nil {
		t.Error("too long name: want error")
	}
}
