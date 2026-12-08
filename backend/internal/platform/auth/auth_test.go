package auth

import (
	"errors"
	"net/netip"
	"testing"
)

func TestRequireAndRoles(t *testing.T) {
	ctx := t.Context()
	if _, err := Require(ctx); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("Require without principal: %v", err)
	}
	if _, err := RequireRole(ctx, RoleAdmin); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("RequireRole without principal: %v", err)
	}

	ctx = WithPrincipal(ctx, Principal{UserID: "u1", OrgID: "o1", Role: RoleAnalyst})
	if p, err := Require(ctx); err != nil || p.UserID != "u1" {
		t.Errorf("Require: %+v %v", p, err)
	}
	if _, err := RequireRole(ctx, RoleAdmin); !errors.Is(err, ErrForbidden) {
		t.Errorf("analyst as admin: %v", err)
	}
	if _, err := RequireRole(ctx, RoleAdmin, RoleAnalyst); err != nil {
		t.Errorf("analyst allowed: %v", err)
	}
}

func TestRequest(t *testing.T) {
	if r := RequestFrom(t.Context()); r.SessionToken != "" || r.ClientIP.IsValid() {
		t.Errorf("zero request expected: %+v", r)
	}
	ip := netip.MustParseAddr("192.0.2.1")
	r := RequestFrom(WithRequest(t.Context(), Request{ClientIP: ip, SessionToken: "t"}))
	if r.ClientIP != ip || r.SessionToken != "t" {
		t.Errorf("request = %+v", r)
	}
}
