package command_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/identity/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

var now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func clock() time.Time { return now }

// signInStore is an in-memory command.Store and command.SSOStore.
type signInStore struct {
	users     map[string]domain.User // by email
	failures  []string               // emails of recorded failures (each attempt until cleared or deleted)
	ip        domain.SignInFailures  // failures by client address, returned as they are
	sessions  map[string]bool        // token hashes
	tokens    map[string]bool        // usable password setup token hashes
	setups    int                    // CompletePasswordSetup calls
	attempts  map[string]domain.SSOAttempt
	ssoUser   domain.User
	ssoClaims domain.SSOClaims // the claims SSOUser was last called with
}

func newSignInStore() *signInStore {
	return &signInStore{
		users:    map[string]domain.User{},
		sessions: map[string]bool{},
		tokens:   map[string]bool{},
		attempts: map[string]domain.SSOAttempt{},
	}
}

func (s *signInStore) UserByEmail(_ context.Context, email string) (domain.User, error) {
	u, ok := s.users[email]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (s *signInStore) RecordSignInAttempt(
	_ context.Context,
	email string,
	_ netip.Addr,
	_ time.Time,
) (int64, domain.SignInFailures, error) {
	f := s.ip
	for _, e := range s.failures {
		if e == email {
			f.ByEmail++
			f.OldestByEmail = now.Add(-time.Minute)
		}
	}
	s.failures = append(s.failures, email)
	return int64(len(s.failures) - 1), f, nil
}

func (s *signInStore) DeleteSignInAttempt(_ context.Context, id int64) error {
	s.failures[id] = ""
	return nil
}

func (s *signInStore) ClearSignInFailures(_ context.Context, email string) error {
	for i, e := range s.failures {
		if e == email {
			s.failures[i] = ""
		}
	}
	return nil
}

func (s *signInStore) failuresOf(email string) int {
	n := 0
	for _, e := range s.failures {
		if e == email {
			n++
		}
	}
	return n
}

func (s *signInStore) CreateSession(_ context.Context, tokenHash []byte, _, _ string, _ time.Time) error {
	s.sessions[string(tokenHash)] = true
	return nil
}

func (s *signInStore) DeleteSession(_ context.Context, tokenHash []byte) error {
	delete(s.sessions, string(tokenHash))
	return nil
}

func (s *signInStore) PasswordSetupTokenUsable(_ context.Context, tokenHash []byte) (bool, error) {
	return s.tokens[string(tokenHash)], nil
}

func (s *signInStore) CompletePasswordSetup(_ context.Context, tokenHash []byte, _ string) error {
	s.setups++
	if !s.tokens[string(tokenHash)] {
		return domain.ErrTokenInvalid
	}
	delete(s.tokens, string(tokenHash))
	return nil
}

func (s *signInStore) CreateAdmin(context.Context, string, string, string, []byte, time.Time) error {
	return nil
}

func (s *signInStore) CreateSSOSignIn(_ context.Context, a domain.SSOAttempt) error {
	s.attempts[string(a.StateHash)] = a
	return nil
}

func (s *signInStore) TakeSSOSignIn(_ context.Context, stateHash []byte) (domain.SSOAttempt, error) {
	a, ok := s.attempts[string(stateHash)]
	if !ok {
		return domain.SSOAttempt{}, domain.ErrNotFound
	}
	delete(s.attempts, string(stateHash))
	return a, nil
}

func (s *signInStore) SSOUser(_ context.Context, c domain.SSOClaims) (domain.User, error) {
	s.ssoClaims = c
	return s.ssoUser, nil
}

// hasher accepts the password "right" for every hash and counts its calls.
type hasher struct{ verified, hashed []string }

func (h *hasher) Hash(_ context.Context, password string) (string, error) {
	h.hashed = append(h.hashed, password)
	return "hash:" + password, nil
}

func (h *hasher) Verify(_ context.Context, password, hash string) (bool, error) {
	h.verified = append(h.verified, hash)
	return password == "right", nil
}

const (
	adminEmail  = "admin@example.org"
	viewerEmail = "viewer@example.org"
)

func signIn(s *signInStore, h *hasher, adminsOnly bool) command.SignIn {
	s.users[adminEmail] = domain.User{
		ID: "a", OrgID: "o", Email: adminEmail, Role: domain.Admin, PasswordHash: "h-admin", Active: true,
	}
	s.users[viewerEmail] = domain.User{
		ID: "v", OrgID: "o", Email: viewerEmail, Role: domain.Viewer, PasswordHash: "h-viewer", Active: true,
	}
	s.users["gone@example.org"] = domain.User{
		ID: "g", OrgID: "o", Email: "gone@example.org", Role: domain.Admin, PasswordHash: "h-gone",
	}
	return command.SignIn{Store: s, Hasher: h, Now: clock, DummyHash: "dummy", AdminsOnly: adminsOnly}
}

func TestSignIn(t *testing.T) {
	s, h := newSignInStore(), &hasher{}
	c := signIn(s, h, false)

	res, err := c.Handle(t.Context(), " Admin@Example.org ", "right")
	if err != nil || res.User.ID != "a" || !s.sessions[string(domain.HashToken(res.SessionToken))] {
		t.Fatalf("right password: %+v, %v", res, err)
	}
	if n := s.failuresOf(adminEmail); n != 0 {
		t.Errorf("a successful sign-in leaves %d failures, want 0", n)
	}

	_, err = c.Handle(t.Context(), adminEmail, "wrong")
	var refused command.RefusedSignInError
	if !errors.Is(err, domain.ErrInvalidCredentials) || !errors.As(err, &refused) || refused.UserID != "a" {
		t.Errorf("wrong password: %#v, want ErrInvalidCredentials for user a", err)
	}
	_, err = c.Handle(t.Context(), "nobody@example.org", "wrong")
	if !errors.Is(err, domain.ErrInvalidCredentials) || errors.As(err, &refused) {
		t.Errorf("unknown email: %#v, want ErrInvalidCredentials without a user", err)
	}
	if n := s.failuresOf(adminEmail); n != 1 {
		t.Errorf("a wrong password leaves %d failures, want 1", n)
	}
}

// TestSignInUnknownOrInactiveUsesTheDummyHash: unknown and deactivated users are verified against the dummy
// hash, so they take as long as a real user, and fail even with the right password.
func TestSignInUnknownOrInactiveUsesTheDummyHash(t *testing.T) {
	for _, email := range []string{"nobody@example.org", "gone@example.org"} {
		s, h := newSignInStore(), &hasher{}
		_, err := signIn(s, h, false).Handle(t.Context(), email, "right")
		if !errors.Is(err, domain.ErrInvalidCredentials) {
			t.Errorf("%s: %v, want ErrInvalidCredentials", email, err)
		}
		if len(h.verified) != 1 || h.verified[0] != "dummy" {
			t.Errorf("%s: verified against %v, want the dummy hash", email, h.verified)
		}
	}
}

func TestSignInRateLimit(t *testing.T) {
	s, h := newSignInStore(), &hasher{}
	c := signIn(s, h, false)
	for range domain.MaxSignInFailuresEmail {
		if _, err := c.Handle(t.Context(), adminEmail, "wrong"); !errors.Is(err, domain.ErrInvalidCredentials) {
			t.Fatalf("failure before the limit: %v", err)
		}
	}
	verified := len(h.verified)
	_, err := c.Handle(t.Context(), adminEmail, "right")
	var limited domain.RateLimitedError
	if !errors.As(err, &limited) || limited.RetryAfter <= 0 {
		t.Fatalf("after %d failures: %v, want RateLimitedError", domain.MaxSignInFailuresEmail, err)
	}
	if len(h.verified) != verified {
		t.Error("a rate-limited attempt checked the password")
	}
	if n := s.failuresOf(adminEmail); n != domain.MaxSignInFailuresEmail {
		t.Errorf("a refused attempt was counted: %d failures, want %d", n, domain.MaxSignInFailuresEmail)
	}
}

// TestSignInAdminsOnly: with password sign-in for Admins only, others are told to use SSO only after the
// right password, and get no session.
func TestSignInAdminsOnly(t *testing.T) {
	s, h := newSignInStore(), &hasher{}
	c := signIn(s, h, true)
	if _, err := c.Handle(t.Context(), viewerEmail, "wrong"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("viewer, wrong password: %v, want ErrInvalidCredentials", err)
	}
	if _, err := c.Handle(t.Context(), viewerEmail, "right"); !errors.Is(err, domain.ErrPasswordSignInAdmin) {
		t.Errorf("viewer, right password: %v, want ErrPasswordSignInAdmin", err)
	}
	if len(s.sessions) != 0 {
		t.Errorf("sessions = %d, want none", len(s.sessions))
	}
	if _, err := c.Handle(t.Context(), adminEmail, "right"); err != nil {
		t.Errorf("admin: %v", err)
	}
}

func TestSignInEndsTheRequestsSession(t *testing.T) {
	s, h := newSignInStore(), &hasher{}
	s.sessions[string(domain.HashToken("old"))] = true
	ctx := auth.WithRequest(t.Context(), auth.Request{SessionToken: "old"})
	res, err := signIn(s, h, false).Handle(ctx, adminEmail, "right")
	if err != nil {
		t.Fatal(err)
	}
	if s.sessions[string(domain.HashToken("old"))] || !s.sessions[string(domain.HashToken(res.SessionToken))] {
		t.Errorf("sessions = %v, want only the new one", s.sessions)
	}
}

func TestCompletePasswordSetup(t *testing.T) {
	const long = "a long enough password"
	s, h := newSignInStore(), &hasher{}
	s.tokens[string(domain.HashToken("valid"))] = true
	c := command.CompletePasswordSetup{Store: s, Hasher: h}

	var invalid domain.InvalidFieldError
	if err := c.Handle(t.Context(), "valid", "short"); !errors.As(err, &invalid) || invalid.Field != "/password" {
		t.Errorf("short password: %v, want an InvalidFieldError on /password", err)
	}
	for _, token := range []string{"", "unknown"} {
		if err := c.Handle(t.Context(), token, long); !errors.Is(err, domain.ErrTokenInvalid) {
			t.Errorf("token %q: %v, want ErrTokenInvalid", token, err)
		}
	}
	if len(h.hashed) != 0 || s.setups != 0 {
		t.Errorf("without a valid token: %d hashes, %d setups, want none", len(h.hashed), s.setups)
	}
	if err := c.Handle(t.Context(), "valid", long); err != nil || len(h.hashed) != 1 {
		t.Errorf("valid token: %v, %d hashes", err, len(h.hashed))
	}
	if err := c.Handle(t.Context(), "valid", long); !errors.Is(err, domain.ErrTokenInvalid) {
		t.Errorf("used token: %v, want ErrTokenInvalid", err)
	}
}

// idp hands out the claims it is given and records the code it was asked to exchange.
type idp struct {
	claims domain.SSOClaims
	code   string
}

func (p *idp) AuthCodeURL(_ context.Context, state, _, _ string) (string, error) {
	return "https://idp.example.org/auth?state=" + state, nil
}

func (p *idp) Exchange(_ context.Context, code, _, _ string) (domain.SSOClaims, error) {
	p.code = code
	return p.claims, nil
}

func TestCompleteSSO(t *testing.T) {
	s := newSignInStore()
	s.ssoUser = domain.User{ID: "u", OrgID: "o", Role: domain.Viewer, Active: true}
	provider := &idp{claims: domain.SSOClaims{Subject: "sub"}}
	start := command.StartSSO{Store: s, IDP: provider, Now: clock}
	complete := command.CompleteSSO{Store: s, SSO: s, IDP: provider, Now: clock}

	begin := func(t *testing.T) (state string, started command.StartedSSO) {
		t.Helper()
		started, err := start.Handle(t.Context(), "/queries")
		if err != nil {
			t.Fatal(err)
		}
		_, state, _ = strings.Cut(started.RedirectURL, "state=")
		return state, started
	}

	t.Run("signs in and returns to the path", func(t *testing.T) {
		state, started := begin(t)
		res, path, err := complete.Handle(
			t.Context(),
			command.SSOCallback{State: state, Code: "code", BrowserToken: started.BrowserToken},
		)
		if err != nil || res.User.ID != "u" || path != "/queries" || provider.code != "code" {
			t.Errorf("got %+v, %q, %v", res, path, err)
		}
	})
	t.Run("state is used once", func(t *testing.T) {
		state, started := begin(t)
		cb := command.SSOCallback{State: state, Code: "code", BrowserToken: started.BrowserToken}
		if _, _, err := complete.Handle(t.Context(), cb); err != nil {
			t.Fatal(err)
		}
		if _, _, err := complete.Handle(t.Context(), cb); !errors.Is(err, domain.ErrSSOFailed) {
			t.Errorf("second use: %v, want ErrSSOFailed", err)
		}
	})
	t.Run("another browser is refused", func(t *testing.T) {
		state, _ := begin(t)
		cb := command.SSOCallback{State: state, Code: "code", BrowserToken: "other"}
		if _, _, err := complete.Handle(t.Context(), cb); !errors.Is(err, domain.ErrSSOFailed) {
			t.Errorf("%v, want ErrSSOFailed", err)
		}
	})
	t.Run("access_denied is a cancel", func(t *testing.T) {
		state, started := begin(t)
		cb := command.SSOCallback{State: state, Error: "access_denied", BrowserToken: started.BrowserToken}
		if _, _, err := complete.Handle(t.Context(), cb); !errors.Is(err, domain.ErrSSOCancelled) {
			t.Errorf("%v, want ErrSSOCancelled", err)
		}
	})
	t.Run("the email_verified claim is passed on as sent", func(t *testing.T) {
		state, started := begin(t)
		provider.claims = domain.SSOClaims{Subject: "sub", Email: "ana@example.org"}
		cb := command.SSOCallback{State: state, Code: "code", BrowserToken: started.BrowserToken}
		if _, _, err := complete.Handle(t.Context(), cb); err != nil || s.ssoClaims.EmailVerified {
			t.Errorf("%v, verified %v: want the claim as sent (false)", err, s.ssoClaims.EmailVerified)
		}
	})
	t.Run("TrustEmail treats the email as verified", func(t *testing.T) {
		state, started := begin(t)
		provider.claims = domain.SSOClaims{Subject: "sub", Email: "ana@example.org"}
		trusting := complete
		trusting.TrustEmail = true
		cb := command.SSOCallback{State: state, Code: "code", BrowserToken: started.BrowserToken}
		if _, _, err := trusting.Handle(t.Context(), cb); err != nil || !s.ssoClaims.EmailVerified {
			t.Errorf("%v, verified %v: want verified", err, s.ssoClaims.EmailVerified)
		}
	})
	t.Run("other provider errors are cut short", func(t *testing.T) {
		state, started := begin(t)
		long := string(make([]byte, 1000))
		cb := command.SSOCallback{State: state, Error: "x" + long, BrowserToken: started.BrowserToken}
		_, _, err := complete.Handle(t.Context(), cb)
		if !errors.Is(err, domain.ErrSSOFailed) || len(err.Error()) > 200 {
			t.Errorf("%d characters: %.80q…, want ErrSSOFailed in under 200", len(err.Error()), err)
		}
	})
}
