package domain

import (
	"errors"
	"testing"
)

func TestMatchSSOUser(t *testing.T) {
	claims := SSOClaims{Subject: "sub-1", Email: "Bob@Example.org", EmailVerified: true}
	active := &User{Active: true}
	cases := map[string]struct {
		bySub, byEmail *User
		c              SSOClaims
		want           SSOMatch
		wantErr        error
	}{
		"linked user":            {active, nil, claims, SSOUseExisting, nil},
		"linked but deactivated": {&User{}, nil, claims, 0, ErrUserDeactivated},
		"new person":             {nil, nil, claims, SSOCreate, nil},
		"new person, unverified": {
			nil,
			nil,
			SSOClaims{Subject: "s", Email: "new@example.org"},
			0,
			ErrSSOEmailUnverified,
		},
		"no email":                     {nil, nil, SSOClaims{Subject: "s"}, 0, ErrSSONoEmail},
		"invited user, verified email": {nil, active, claims, SSOLinkExisting, nil},
		"existing user, unverified": {
			nil,
			active,
			SSOClaims{Subject: "s", Email: "bob@example.org"},
			0,
			ErrSSOEmailUnverified,
		},
		"existing user, other identity": {
			nil,
			&User{Active: true, OIDCSubject: "other"},
			claims,
			0,
			ErrSSOOtherIdentity,
		},
		"existing user, deactivated": {nil, &User{}, claims, 0, ErrUserDeactivated},
	}
	for name, c := range cases {
		got, err := MatchSSOUser(c.bySub, c.byEmail, c.c)
		if !errors.Is(err, c.wantErr) || (err == nil && got != c.want) {
			t.Errorf("%s: %v %v, want %v %v", name, got, err, c.want, c.wantErr)
		}
	}
}

func TestSSOUserIsActive(t *testing.T) {
	if (User{Active: true, OIDCSubject: "s"}).Status() != StatusActive {
		t.Error("an SSO user without a password is active")
	}
}

func TestSafeReturnPath(t *testing.T) {
	for in, want := range map[string]string{
		"/queries?tab=runs": "/queries?tab=runs",
		"":                  "/",
		"https://evil.test": "/",
		"//evil.test":       "/",
		"/\\evil.test":      "/",
		"/a\r\nSet-Cookie:": "/",
		"queries":           "/",
	} {
		if got := SafeReturnPath(in); got != want {
			t.Errorf("SafeReturnPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSSODisplayName(t *testing.T) {
	if n := SSODisplayName(SSOClaims{Email: "A@B.org"}); n != "a@b.org" {
		t.Errorf("without a name: %q, want the email a@b.org", n)
	}
	if n := SSODisplayName(SSOClaims{Email: "a@b.org", Name: " Ada "}); n != "Ada" {
		t.Errorf("with a name: %q, want Ada", n)
	}
}

func TestPasswordSignInAllowed(t *testing.T) {
	for _, c := range []struct {
		role       Role
		adminsOnly bool
		want       bool
	}{
		{Viewer, false, true},
		{Analyst, true, false},
		{Admin, true, true},
	} {
		if got := PasswordSignInAllowed(c.role, c.adminsOnly); got != c.want {
			t.Errorf("PasswordSignInAllowed(%s, adminsOnly=%v) = %v, want %v", c.role, c.adminsOnly, got, c.want)
		}
	}
}
