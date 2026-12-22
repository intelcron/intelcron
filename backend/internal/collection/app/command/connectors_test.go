package command_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/secrets"
)

// fakeStore keeps keys in memory, in the shape the PostgreSQL store does.
type fakeStore struct {
	reached bool
	enabled map[domain.ConnectorID]bool
	keys    map[string]command.StoredKey // org|connector|user
}

func newStore() *fakeStore {
	return &fakeStore{enabled: map[domain.ConnectorID]bool{}, keys: map[string]command.StoredKey{}}
}

func (s *fakeStore) SetConnectorEnabled(_ context.Context, _ string, c domain.ConnectorID, on bool, _ string) error {
	s.reached = true
	s.enabled[c] = on
	return nil
}

func (s *fakeStore) SaveAPIKey(_ context.Context, k command.StoredKey) error {
	s.reached = true
	s.keys[k.OrgID+"|"+string(k.Connector)+"|"+k.UserID] = k
	return nil
}

func (s *fakeStore) DeleteOrgAPIKey(_ context.Context, org string, c domain.ConnectorID) error {
	s.reached = true
	delete(s.keys, org+"|"+string(c)+"|")
	return nil
}

func (s *fakeStore) DeletePersonalAPIKey(_ context.Context, org string, c domain.ConnectorID, user string) error {
	s.reached = true
	delete(s.keys, org+"|"+string(c)+"|"+user)
	return nil
}

func (s *fakeStore) ConnectorSettings(context.Context, string) (map[domain.ConnectorID]bool, error) {
	return s.enabled, nil
}

func (s *fakeStore) EncryptedAPIKeys(
	_ context.Context,
	org string,
	c domain.ConnectorID,
	user string,
) ([]query.EncryptedKey, error) {
	var out []query.EncryptedKey
	if k, ok := s.keys[org+"|"+string(c)+"|"]; ok {
		out = append(out, query.EncryptedKey{Ciphertext: k.Ciphertext, KeyID: k.KeyID})
	}
	if k, ok := s.keys[org+"|"+string(c)+"|"+user]; ok && user != "" {
		out = append(out, query.EncryptedKey{Personal: true, Ciphertext: k.Ciphertext, KeyID: k.KeyID})
	}
	return out, nil
}

func as(role auth.Role, user string) context.Context {
	return auth.WithPrincipal(context.Background(), auth.Principal{UserID: user, OrgID: "org", Role: role})
}

// TestConnectorPermissions: Admins enable Connectors and set Organization keys; Analysts and Admins set
// their own keys; Viewers change nothing (ADR-0010, docs/permissions.md).
func TestConnectorPermissions(t *testing.T) {
	box, _ := secrets.New(bytes.Repeat([]byte{1}, 32))
	useCases := map[string]struct {
		run    func(context.Context, *fakeStore) error
		allows []auth.Role
	}{
		"enable": {func(ctx context.Context, s *fakeStore) error {
			return command.SetConnectorEnabled{Store: s}.Handle(ctx, domain.Shodan, false)
		}, []auth.Role{auth.RoleAdmin}},
		"set org key": {func(ctx context.Context, s *fakeStore) error {
			return command.SetOrgAPIKey{Store: s, Cipher: box}.Handle(ctx, domain.Shodan, "key-12345678")
		}, []auth.Role{auth.RoleAdmin}},
		"remove org key": {func(ctx context.Context, s *fakeStore) error {
			return command.RemoveOrgAPIKey{Store: s}.Handle(ctx, domain.Shodan)
		}, []auth.Role{auth.RoleAdmin}},
		"set personal key": {func(ctx context.Context, s *fakeStore) error {
			return command.SetPersonalAPIKey{Store: s, Cipher: box}.Handle(ctx, domain.Shodan, "key-12345678")
		}, []auth.Role{auth.RoleAdmin, auth.RoleAnalyst}},
		"remove personal key": {func(ctx context.Context, s *fakeStore) error {
			return command.RemovePersonalAPIKey{Store: s}.Handle(ctx, domain.Shodan)
		}, []auth.Role{auth.RoleAdmin, auth.RoleAnalyst}},
	}
	for name, uc := range useCases {
		for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleAnalyst, auth.RoleViewer} {
			s := newStore()
			err := uc.run(as(role, "u"), s)
			allowed := false
			for _, r := range uc.allows {
				allowed = allowed || r == role
			}
			if allowed != (err == nil) || allowed != s.reached || (!allowed && !errors.Is(err, auth.ErrForbidden)) {
				t.Errorf("%s as %s: err=%v reached=%v, allowed=%v", name, role, err, s.reached, allowed)
			}
		}
		if err := uc.run(context.Background(), newStore()); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("%s anonymous: %v", name, err)
		}
	}
}

func TestSetKeyRules(t *testing.T) {
	box, _ := secrets.New(bytes.Repeat([]byte{1}, 32))
	admin := as(auth.RoleAdmin, "u")
	env := func(k string) string { return map[string]string{"SHODAN_API_KEY": "from-env-1234"}[k] }
	s := newStore()
	if err := (command.SetOrgAPIKey{Store: s, Cipher: box, Env: env}).Handle(
		admin,
		domain.Shodan,
		"key-12345678",
	); !errors.Is(err, domain.ErrKeyFromEnv) {
		t.Errorf("key set by environment variable: %v", err)
	}
	if err := (command.SetOrgAPIKey{Store: s, Env: env}).Handle(admin, domain.Censys, "key-12345678"); !errors.Is(
		err,
		domain.ErrKeyStorageOff,
	) {
		t.Errorf("no INTELCRON_SECRET_KEY: %v", err)
	}
	if err := (command.SetOrgAPIKey{Store: s, Cipher: box}).Handle(admin, "nope", "key-12345678"); !errors.Is(
		err,
		domain.ErrUnknownConnector,
	) {
		t.Errorf("unknown Connector: %v", err)
	}
	var invalid domain.InvalidAPIKeyError
	if err := (command.SetOrgAPIKey{Store: s, Cipher: box}).Handle(admin, domain.Censys, "has space in it"); !errors.As(
		err,
		&invalid,
	) {
		t.Errorf("invalid key: %v", err)
	}
	if err := (command.SetOrgAPIKey{Store: s, Cipher: box}).Handle(
		admin,
		domain.Censys,
		"  censys-key-ABCD ",
	); err != nil {
		t.Fatal(err)
	}
	k := s.keys["org|censys|"]
	if k.Last4 != "ABCD" || k.KeyID != box.KeyID() || bytes.Contains(k.Ciphertext, []byte("censys-key")) {
		t.Errorf("stored key: last4=%q keyID=%q (ciphertext must not hold the key)", k.Last4, k.KeyID)
	}
}

// TestResolveAPIKey: the author's personal key, else the environment variable, else the stored
// Organization key; disabled Connectors and missing keys are errors.
func TestResolveAPIKey(t *testing.T) {
	box, _ := secrets.New(bytes.Repeat([]byte{1}, 32))
	s := newStore()
	env := map[string]string{}
	resolver := query.ResolveAPIKey{Store: s, Opener: box, Env: func(k string) string { return env[k] }}
	resolve := func(user string) (query.ResolvedKey, error) {
		return resolver.Handle(context.Background(), "org", user, domain.Censys)
	}

	if _, err := resolve("ana"); !errors.Is(err, domain.ErrNoAPIKey) {
		t.Errorf("no key: %v", err)
	}
	_ = command.SetOrgAPIKey{Store: s, Cipher: box}.Handle(as(auth.RoleAdmin, "ada"), domain.Censys, "org-stored-key")
	if k, err := resolve("ana"); err != nil || k.Key != "org-stored-key" || k.Use != query.UseStored {
		t.Errorf("stored Organization key: %+v %v", k, err)
	}
	env["CENSYS_CLIENT_ID"] = "client-id"
	if k, _ := resolve("ana"); k.Use != query.UseStored {
		t.Errorf("a client id without its secret is no key: %+v", k)
	}
	env["CENSYS_CLIENT_SECRET"] = " client-secret "
	if k, _ := resolve("ana"); k.Key != "client-id:client-secret" || k.Use != query.UseEnv {
		t.Errorf("environment variable wins over the stored key: %+v", k)
	}
	_ = command.SetPersonalAPIKey{
		Store:  s,
		Cipher: box,
	}.Handle(as(auth.RoleAnalyst, "ana"), domain.Censys, "ana-personal-key")
	if k, _ := resolve("ana"); k.Key != "ana-personal-key" || k.Use != query.UsePersonal {
		t.Errorf("personal key wins: %+v", k)
	}
	if k, _ := resolve("bob"); k.Use != query.UseEnv {
		t.Errorf("another author does not get Ana's key: %+v", k)
	}
	noSecretKey := query.ResolveAPIKey{Store: s, Env: resolver.Env} // INTELCRON_SECRET_KEY not set
	if _, err := noSecretKey.Handle(context.Background(), "org", "ana", domain.Censys); !errors.Is(
		err,
		domain.ErrKeyStorageOff,
	) {
		t.Errorf("stored personal key without INTELCRON_SECRET_KEY: %v", err)
	}
	s.enabled[domain.Censys] = false
	if _, err := resolve("ana"); !errors.Is(err, domain.ErrConnectorOff) {
		t.Errorf("disabled Connector: %v", err)
	}
	if got := (query.ResolvedKey{Key: "secret", Use: query.UseEnv}).LogValue().
		String(); bytes.Contains([]byte(got), []byte("secret]")) ||
		!bytes.Contains([]byte(got), []byte("REDACTED")) {
		t.Errorf("LogValue must redact the key: %s", got)
	}
}

type fakeChecker struct{ got string }

func (f *fakeChecker) CheckKey(_ context.Context, key string) (domain.KeyCheck, error) {
	f.got = key
	return domain.KeyCheck{Valid: true, Plan: "dev", Quota: &domain.QuotaUsage{Used: 15, Limit: 100}}, nil
}

// TestCheckAPIKey: Analysts and Admins check the key their own searches would use; Viewers cannot; only
// Connectors with a checker.
func TestCheckAPIKey(t *testing.T) {
	box, _ := secrets.New(bytes.Repeat([]byte{1}, 32))
	s := newStore()
	checker := &fakeChecker{}
	check := query.CheckAPIKey{
		Resolve: query.ResolveAPIKey{
			Store:  s,
			Opener: box,
			Env:    func(k string) string { return map[string]string{"SHODAN_API_KEY": "org-env-key"}[k] },
		},
		Checkers: map[domain.ConnectorID]query.KeyChecker{domain.Shodan: checker},
	}
	res, err := check.Handle(as(auth.RoleAnalyst, "ana"), domain.Shodan)
	if err != nil || !res.Valid || res.Use != query.UseEnv || checker.got != "org-env-key" || res.Quota.Used != 15 {
		t.Fatalf("Organization key: %+v %v (checked %q)", res, err, checker.got)
	}
	_ = command.SetPersonalAPIKey{
		Store:  s,
		Cipher: box,
	}.Handle(as(auth.RoleAnalyst, "ana"), domain.Shodan, "ana-personal-key")
	if res, _ = check.Handle(as(auth.RoleAnalyst, "ana"), domain.Shodan); res.Use != query.UsePersonal ||
		checker.got != "ana-personal-key" {
		t.Errorf("own key: %+v (checked %q)", res, checker.got)
	}
	if _, err = check.Handle(as(auth.RoleViewer, "vic"), domain.Shodan); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("Viewer: %v", err)
	}
	if _, err = check.Handle(as(auth.RoleAdmin, "ada"), domain.Censys); !errors.Is(err, domain.ErrCheckNotSupported) {
		t.Errorf("Censys: %v", err)
	}
}
