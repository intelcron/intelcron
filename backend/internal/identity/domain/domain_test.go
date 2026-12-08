package domain

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCheckPassword(t *testing.T) {
	for pw, ok := range map[string]bool{
		strings.Repeat("a", 14):  false,
		strings.Repeat("a", 15):  true,
		"correct horse battery":  true, // spaces allowed, no composition rules
		strings.Repeat("é", 15):  true, // characters, not bytes
		strings.Repeat("a", 128): true,
		strings.Repeat("a", 129): false,
	} {
		err := CheckPassword(pw)
		if (err == nil) != ok {
			t.Errorf("CheckPassword(%d chars) = %v, want ok=%v", len([]rune(pw)), err, ok)
		}
		var invalid InvalidFieldError
		if err != nil && (!errors.As(err, &invalid) || invalid.Field != "/password") {
			t.Errorf("CheckPassword error = %#v, want an InvalidFieldError on /password", err)
		}
	}
}

func TestEmail(t *testing.T) {
	if got := NormalizeEmail("  Jane.Doe@Example.ORG "); got != "jane.doe@example.org" {
		t.Errorf("NormalizeEmail = %q", got)
	}
	for email, ok := range map[string]bool{
		"a@b":              true,
		"jane@example.org": true,
		"@b":               false,
		"a@":               false,
		"nope":             false,
		"a b@c":            false,
	} {
		if (CheckEmail(email) == nil) != ok {
			t.Errorf("CheckEmail(%q) accepted = %v, want %v", email, !ok, ok)
		}
	}
}

func TestSignInAllowed(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	if ok, _ := SignInAllowed(SignInFailures{ByEmail: 4, ByIP: 49}, now); !ok {
		t.Error("under both limits must be allowed")
	}
	ok, wait := SignInAllowed(SignInFailures{ByEmail: 5, OldestByEmail: now.Add(-10 * time.Minute)}, now)
	if ok || wait != 5*time.Minute {
		t.Errorf("email limit: ok=%v wait=%v, want blocked for 5m", ok, wait)
	}
	ok, wait = SignInAllowed(SignInFailures{ByIP: 50, OldestByIP: now.Add(-14 * time.Minute)}, now)
	if ok || wait != time.Minute {
		t.Errorf("ip limit: ok=%v wait=%v, want blocked for 1m", ok, wait)
	}
}

func TestSessionValid(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	fresh := SessionState{LastSeenAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour), UserActive: true}
	if !SessionValid(fresh, now) {
		t.Error("fresh session must be valid")
	}
	for name, s := range map[string]SessionState{
		"idle":     {LastSeenAt: now.Add(-8 * time.Hour), ExpiresAt: now.Add(time.Hour), UserActive: true},
		"expired":  {LastSeenAt: now, ExpiresAt: now, UserActive: true},
		"inactive": {LastSeenAt: now, ExpiresAt: now.Add(time.Hour), UserActive: false},
	} {
		if SessionValid(s, now) {
			t.Errorf("%s session must be invalid", name)
		}
	}
}

func TestNewToken(t *testing.T) {
	a, ha := NewToken()
	b, _ := NewToken()
	if a == b {
		t.Errorf("two tokens are equal: %q", a)
	}
	if len(a) != 43 {
		t.Errorf("token length = %d, want 43", len(a))
	}
	if !bytes.Equal(ha, HashToken(a)) || len(ha) != 32 {
		t.Errorf("hash = %x, want the 32-byte HashToken(token)", ha)
	}
}
