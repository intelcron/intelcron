package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcclickhouse "github.com/testcontainers/testcontainers-go/modules/clickhouse"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"go.yaml.in/yaml/v3"

	identitypg "github.com/intelcron/intelcron/internal/identity/adapters/postgres"
	identitycmd "github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/database"
	"github.com/intelcron/intelcron/internal/platform/httpserver"
	"github.com/intelcron/intelcron/internal/platform/migrate"
)

// TestPublicOperationsMatchSpec keeps publicOperations in step with the operations the spec marks
// `security: []` (no session needed).
func TestPublicOperationsMatchSpec(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/api/openapi.bundled.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string            `yaml:"operationId"`
			Security    *[]map[string]any `yaml:"security"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	public := map[string]bool{}
	for _, ops := range spec.Paths {
		for _, op := range ops {
			if op.OperationID != "" && op.Security != nil && len(*op.Security) == 0 {
				public[strings.ToUpper(op.OperationID[:1])+op.OperationID[1:]] = true
			}
		}
	}
	if len(public) != len(publicOperations) {
		t.Errorf("spec public operations %v, code %v", public, publicOperations)
	}
	for op := range public {
		if !publicOperations[op] {
			t.Errorf("spec marks %s public, code does not", op)
		}
	}
}

type client struct {
	t      *testing.T
	base   string
	cookie string
}

// result is the status and headers of a response (the body is already read and closed).
type result struct {
	StatusCode int
	Header     http.Header
}

func (c *client) do(method, path string, body any) (result, map[string]any) {
	c.t.Helper()
	return c.doWith(method, path, body, nil)
}

// doWith is do with extra request headers (e.g. If-Match, Idempotency-Key).
func (c *client) doWith(method, path string, body any, headers map[string]string) (result, map[string]any) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.base+path, r)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return result{StatusCode: resp.StatusCode, Header: resp.Header}, out
}

// TestSignInFlow runs the identity slice end to end on real databases: create-admin, password setup,
// sign-in (incl. cookie attributes), /me, the Connector catalog, sign-out and rate limiting.
func TestSignInFlow(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	pool, base := startAPI(ctx, t, config.Config{SecureCookies: true})
	c := &client{t: t, base: base}

	// create-admin: a fresh install needs the Organization name.
	create := identitycmd.CreateAdmin{Store: identitypg.New(pool), Now: time.Now}
	if _, _, err := create.Handle(ctx, "", "admin@example.org", "Ada Admin"); err == nil {
		t.Fatal("create-admin without an Organization name on a fresh install: want error")
	}
	token, _, err := create.Handle(ctx, "Acme CTI", " Admin@Example.org ", "Ada Admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := create.Handle(ctx, "", "admin@example.org", "Again"); err == nil {
		t.Error("second create-admin with the same email: want error")
	}

	// Password setup: too short (400 with a pointer), then valid (204), then the link is used up (410).
	pw := "correct horse battery staple"
	resp, body := c.do(http.MethodPost, "/password-setup", map[string]string{"token": token, "password": "too short"})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(toJSON(body), `"pointer":"/password"`) {
		t.Errorf("short password: %d %v", resp.StatusCode, body)
	}
	resp, body = c.do(
		http.MethodPost,
		"/password-setup",
		map[string]string{"token": token, "password": pw},
	)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("password setup: %d %v", resp.StatusCode, body)
	}
	resp, _ = c.do(
		http.MethodPost,
		"/password-setup",
		map[string]string{"token": token, "password": pw},
	)
	if resp.StatusCode != http.StatusGone {
		t.Errorf("reused setup link: %d, want 410", resp.StatusCode)
	}

	// Anonymous requests to protected operations: 401 problem.
	if resp, _ = c.do(http.MethodGet, "/me", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous /me: %d", resp.StatusCode)
	}

	// Sign in (email is case-insensitive): 200 with the user and a hardened session cookie.
	resp, body = c.do(http.MethodPost, "/sessions", map[string]string{"email": "ADMIN@example.org", "password": pw})
	if resp.StatusCode != http.StatusOK || body["role"] != "admin" || body["email"] != "admin@example.org" ||
		body["displayName"] != "Ada Admin" {
		t.Fatalf("sign in: %d %v", resp.StatusCode, body)
	}
	setCookie := resp.Header.Get("Set-Cookie")
	wantAttrs := []string{"__Host-intelcron_session=", "Path=/", "HttpOnly", "Secure", "SameSite=Lax", "Max-Age="}
	for _, attr := range wantAttrs {
		if !strings.Contains(setCookie, attr) {
			t.Errorf("Set-Cookie %q lacks %s", setCookie, attr)
		}
	}
	c.cookie = strings.SplitN(setCookie, ";", 2)[0]

	// Signed in: /me and the Connector catalog.
	if resp, body = c.do(http.MethodGet, "/me", nil); resp.StatusCode != http.StatusOK || body["role"] != "admin" {
		t.Errorf("/me: %d %v", resp.StatusCode, body)
	}
	resp, body = c.do(
		http.MethodGet,
		"/connectors",
		nil,
	)
	if resp.StatusCode != http.StatusOK ||
		len(body["items"].([]any)) != 4 {
		t.Errorf("/connectors: %d %v", resp.StatusCode, body)
	}

	// Sign out: the cookie is cleared and the old session no longer works.
	resp, _ = c.do(http.MethodDelete, "/sessions/current", nil)
	if resp.StatusCode != http.StatusNoContent || !strings.Contains(resp.Header.Get("Set-Cookie"), "Max-Age=0") {
		t.Errorf("sign out: %d %q", resp.StatusCode, resp.Header.Get("Set-Cookie"))
	}
	if resp, _ = c.do(http.MethodGet, "/me", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("/me after sign-out: %d", resp.StatusCode)
	}
	c.cookie = ""

	// Unknown email and wrong password get the same answer; 5 failures lock the account for a while.
	_, unknown := c.do(http.MethodPost, "/sessions", map[string]string{"email": "nobody@example.org", "password": pw})
	for i := 1; i <= 5; i++ {
		resp, body = c.do(
			http.MethodPost,
			"/sessions",
			map[string]string{"email": "admin@example.org", "password": "wrong password, attempt"},
		)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("wrong password #%d: %d", i, resp.StatusCode)
		}
	}
	if unknown["detail"] != body["detail"] {
		t.Errorf("unknown email (%v) and wrong password (%v) must look the same", unknown["detail"], body["detail"])
	}
	resp, _ = c.do(http.MethodPost, "/sessions", map[string]string{"email": "admin@example.org", "password": pw})
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Errorf(
			"after 5 failures: %d Retry-After=%q, want 429 even with the right password",
			resp.StatusCode,
			resp.Header.Get("Retry-After"),
		)
	}
}

// startAPI starts PostgreSQL and ClickHouse in containers, migrates them and serves /api/v1 on a test
// server; it returns the pool and the API base URL. Everything stops when the test ends.
func startAPI(ctx context.Context, t *testing.T, cfg config.Config) (*pgxpool.Pool, string) {
	t.Helper()
	pool, base, _ := startStack(ctx, t, cfg)
	return pool, base
}

// startStack is startAPI that also returns ClickHouse's settings for tests that run workers: over the HTTP protocol,
// while the API and the migrations use the native one, so both are tested end to end.
func startStack(ctx context.Context, t *testing.T, cfg config.Config) (*pgxpool.Pool, string, database.ClickHouse) {
	t.Helper()
	// The oldest supported PostgreSQL (ADR-0019), so the tests catch a feature it lacks.
	pg, err := tcpostgres.Run(ctx, "postgres:15.20", tcpostgres.WithDatabase("intelcron"),
		tcpostgres.WithUsername("intelcron"), tcpostgres.WithPassword("intelcron"), tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, pg)
	if err != nil {
		t.Fatal(err)
	}
	ch, err := tcclickhouse.Run(
		ctx,
		"clickhouse/clickhouse-server:26.8.46.6",
		tcclickhouse.WithDatabase(
			"intelcron",
		),
		tcclickhouse.WithUsername("intelcron"),
		tcclickhouse.WithPassword("intelcron"),
	)
	testcontainers.CleanupContainer(t, ch)
	if err != nil {
		t.Fatal(err)
	}
	pgSettings, chSettings := containerSettings(ctx, t, pg, ch, database.ProtocolNative)
	_, chWorkers := containerSettings(ctx, t, pg, ch, database.ProtocolHTTP)
	pool, err := database.OpenPostgres(ctx, pgSettings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	chDB := database.OpenClickHouseDB(chSettings)
	t.Cleanup(func() { _ = chDB.Close() })
	log := slog.New(slog.DiscardHandler)
	if err := migrate.Run(ctx, pool, chDB, chSettings, log); err != nil {
		t.Fatal(err)
	}

	chConn, err := database.OpenClickHouse(chSettings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = chConn.Close() })
	mux := http.NewServeMux()
	if err := mountAPI(ctx, mux, backends{pool: pool, ch: chConn, cfg: cfg, log: log}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpserver.NewHandler(mux, nil, log))
	t.Cleanup(srv.Close)
	return pool, srv.URL + "/api/v1", chWorkers
}

// containerSettings are the settings of the test containers, with ClickHouse over protocol.
func containerSettings(
	ctx context.Context,
	t *testing.T,
	pg *tcpostgres.PostgresContainer,
	ch *tcclickhouse.ClickHouseContainer,
	protocol string,
) (database.Postgres, database.ClickHouse) {
	t.Helper()
	host, err := pg.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pgPort, err := pg.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatal(err)
	}
	chPort, err := ch.MappedPort(ctx, map[string]string{
		database.ProtocolNative: "9000/tcp",
		database.ProtocolHTTP:   "8123/tcp",
	}[protocol])
	if err != nil {
		t.Fatal(err)
	}
	return database.Postgres{
		Host: host, Port: int(pgPort.Num()), User: "intelcron", Password: "intelcron", Database: "intelcron",
		SSLMode: "disable",
	}, database.ClickHouse{
		Host: host, Port: int(chPort.Num()), Protocol: protocol, User: "intelcron", Password: "intelcron",
		Database: "intelcron",
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
