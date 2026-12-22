package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/platform/database"
)

// env returns a getenv for m, with the required database settings unless m sets them.
func env(m map[string]string) func(string) string {
	return func(k string) string {
		if v, ok := m[k]; ok {
			return v
		}
		return map[string]string{
			"INTELCRON_POSTGRES_HOST":       "localhost",
			"INTELCRON_POSTGRES_USER":       "intelcron",
			"INTELCRON_POSTGRES_DATABASE":   "intelcron",
			"INTELCRON_CLICKHOUSE_HOST":     "localhost",
			"INTELCRON_CLICKHOUSE_DATABASE": "intelcron",
		}[k]
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Roles) != 3 || !cfg.Has(RoleAPI) || !cfg.Has(RoleScheduler) || !cfg.Has(RoleWorker) {
		t.Errorf("Roles = %v, want all three", cfg.Roles)
	}
	if cfg.HTTPAddr != ":8080" || cfg.LogFormat != "json" || cfg.LogLevel != slog.LevelInfo ||
		cfg.ShutdownTimeout != 15*time.Second ||
		cfg.PublicURL != "http://localhost:8080" ||
		!cfg.SecureCookies ||
		cfg.AppName != "" {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadValues(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"INTELCRON_ROLES":            " worker , api, worker ",
		"INTELCRON_HTTP_ADDR":        "127.0.0.1:9090",
		"INTELCRON_LOG_LEVEL":        "debug",
		"INTELCRON_LOG_FORMAT":       "text",
		"INTELCRON_SHUTDOWN_TIMEOUT": "3s",
		"INTELCRON_URLSCAN_URL":      "http://stand-in:8090/urlscan/",
		"INTELCRON_CENSYS_URL":       "http://stand-in:8090/censys",
		"INTELCRON_VIRUSTOTAL_URL":   "http://stand-in:8090/virustotal/",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Roles) != 2 || cfg.Roles[0] != RoleWorker || cfg.Roles[1] != RoleAPI || cfg.Has(RoleScheduler) {
		t.Errorf("Roles = %v, want [worker api]", cfg.Roles)
	}
	if cfg.HTTPAddr != "127.0.0.1:9090" || cfg.LogLevel != slog.LevelDebug || cfg.LogFormat != "text" ||
		cfg.ShutdownTimeout != 3*time.Second {
		t.Errorf("unexpected config: %+v", cfg)
	}
	if cfg.URLScanBaseURL != "http://stand-in:8090/urlscan" || cfg.CensysBaseURL != "http://stand-in:8090/censys" ||
		cfg.VirusTotalBaseURL != "http://stand-in:8090/virustotal" {
		t.Errorf(
			"Connector addresses (trailing slash trimmed): %q %q %q",
			cfg.URLScanBaseURL,
			cfg.CensysBaseURL,
			cfg.VirusTotalBaseURL,
		)
	}
}

func TestLoadReportsAllErrors(t *testing.T) {
	_, err := Load(env(map[string]string{
		"INTELCRON_ROLES":               "api,web",
		"INTELCRON_LOG_LEVEL":           "loud",
		"INTELCRON_LOG_FORMAT":          "xml",
		"INTELCRON_SHUTDOWN_TIMEOUT":    "-1s",
		"INTELCRON_POSTGRES_HOST":       "",
		"INTELCRON_POSTGRES_PORT":       "70000",
		"INTELCRON_POSTGRES_SSLMODE":    "sometimes",
		"INTELCRON_CLICKHOUSE_HOST":     " ",
		"INTELCRON_CLICKHOUSE_PROTOCOL": "grpc",
		"INTELCRON_CLICKHOUSE_SECURE":   "yes please",
		"INTELCRON_CLICKHOUSE_DATABASE": "intelcron`; DROP",
		"INTELCRON_CLICKHOUSE_CLUSTER":  "{cluster}",
		"INTELCRON_PUBLIC_URL":          "intelcron.example.org",
		"INTELCRON_SECURE_COOKIES":      "maybe",
	}))
	if err == nil {
		t.Fatal("Load: want error")
	}
	for _, want := range []string{
		"INTELCRON_ROLES",
		`"web"`,
		"INTELCRON_LOG_LEVEL",
		"INTELCRON_LOG_FORMAT",
		"INTELCRON_SHUTDOWN_TIMEOUT",
		"INTELCRON_POSTGRES_HOST",
		"INTELCRON_POSTGRES_PORT",
		"INTELCRON_POSTGRES_SSLMODE",
		"INTELCRON_CLICKHOUSE_HOST",
		"INTELCRON_CLICKHOUSE_PROTOCOL",
		"INTELCRON_CLICKHOUSE_SECURE",
		"INTELCRON_CLICKHOUSE_DATABASE",
		"INTELCRON_CLICKHOUSE_CLUSTER",
		"INTELCRON_PUBLIC_URL",
		"INTELCRON_SECURE_COOKIES",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestParseRolesEmpty(t *testing.T) {
	if _, err := ParseRoles(" , "); err == nil {
		t.Error("ParseRoles: want error for an empty list")
	}
}

func TestIsAll(t *testing.T) {
	for roles, want := range map[string]bool{
		"all":                  true,
		"api,scheduler,worker": true,
		"worker,api,scheduler": true,
		"api,worker":           false,
		"api":                  false,
	} {
		cfg, err := Load(env(map[string]string{"INTELCRON_ROLES": roles}))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.IsAll() != want {
			t.Errorf("roles %q: IsAll = %v, want %v", roles, cfg.IsAll(), want)
		}
	}
}

func TestLoadOIDC(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil || cfg.OIDC.Enabled() || cfg.LocalSignIn != "on" {
		t.Fatalf("defaults: SSO off, local sign-in on: %+v %v", cfg.OIDC, err)
	}
	cfg, err = Load(env(map[string]string{
		"INTELCRON_OIDC_ISSUER":        "https://login.example.org/",
		"INTELCRON_OIDC_CLIENT_ID":     "intelcron",
		"INTELCRON_OIDC_CLIENT_SECRET": "s3cret",
		"INTELCRON_OIDC_NAME":          "Okta",
		"INTELCRON_LOCAL_SIGNIN":       "admins",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.OIDC.Enabled() || cfg.OIDC.Issuer != "https://login.example.org" || cfg.OIDC.Name != "Okta" ||
		strings.Join(cfg.OIDC.Scopes, " ") != "openid email profile" || cfg.LocalSignIn != "admins" ||
		cfg.OIDC.TrustEmail {
		t.Errorf("unexpected OIDC config: %+v %s", cfg.OIDC, cfg.LocalSignIn)
	}

	cfg, err = Load(env(map[string]string{
		"INTELCRON_OIDC_ISSUER":        "https://login.example.org",
		"INTELCRON_OIDC_CLIENT_ID":     "intelcron",
		"INTELCRON_OIDC_CLIENT_SECRET": "s3cret",
		"INTELCRON_OIDC_TRUST_EMAIL":   "true",
	}))
	if err != nil || !cfg.OIDC.TrustEmail {
		t.Errorf("INTELCRON_OIDC_TRUST_EMAIL=true: TrustEmail %v, %v", cfg.OIDC.TrustEmail, err)
	}

	_, err = Load(env(map[string]string{
		"INTELCRON_OIDC_ISSUER":      "login.example.org",
		"INTELCRON_OIDC_SCOPES":      "email",
		"INTELCRON_LOCAL_SIGNIN":     "off",
		"INTELCRON_OIDC_TRUST_EMAIL": "yes please",
	}))
	for _, want := range []string{
		"INTELCRON_OIDC_ISSUER",
		"INTELCRON_OIDC_CLIENT_ID",
		"INTELCRON_OIDC_SCOPES",
		"INTELCRON_LOCAL_SIGNIN",
		"INTELCRON_OIDC_TRUST_EMAIL",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want an error about %s, got %v", want, err)
		}
	}
	if _, err = Load(env(map[string]string{"INTELCRON_LOCAL_SIGNIN": "admins"})); err == nil ||
		!strings.Contains(err.Error(), "needs SSO") {
		t.Errorf("admins-only without SSO: %v", err)
	}
}

func TestLoadSecretKey(t *testing.T) {
	key := "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=" // bytes 0..31, test-only
	cfg, err := Load(env(map[string]string{"INTELCRON_SECRET_KEY": key}))
	if err != nil || len(cfg.SecretKey) != 32 || cfg.SecretKey[31] != 31 {
		t.Fatalf("valid key: %v %v", cfg.SecretKey, err)
	}
	for _, bad := range []string{"not base64!", "c2hvcnQ="} {
		if _, err := Load(env(map[string]string{"INTELCRON_SECRET_KEY": bad})); err == nil ||
			!strings.Contains(err.Error(), "INTELCRON_SECRET_KEY") {
			t.Errorf("%q: want an error, got %v", bad, err)
		}
	}
}

func TestLoadSMTP(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil || cfg.SMTP.Enabled() {
		t.Fatalf("off by default: %+v %v", cfg.SMTP, err)
	}
	cfg, err = Load(
		env(
			map[string]string{
				"INTELCRON_SMTP_HOST": "localhost",
				"INTELCRON_SMTP_FROM": "intelcron@example.org",
				"INTELCRON_SMTP_TLS":  "none",
			},
		),
	)
	if err != nil || cfg.SMTP.Port != 25 || cfg.SMTP.TLS != "none" {
		t.Errorf("Mailpit-like: %+v %v", cfg.SMTP, err)
	}
	cfg, err = Load(env(map[string]string{
		"INTELCRON_SMTP_HOST": "smtp.example.org", "INTELCRON_SMTP_FROM": "intelcron@example.org",
		"INTELCRON_SMTP_USERNAME": "intelcron", "INTELCRON_SMTP_PASSWORD": "pw", "INTELCRON_SMTP_PORT": "2525",
	}))
	if err != nil || cfg.SMTP.Port != 2525 || cfg.SMTP.TLS != "starttls" || cfg.SMTP.Username != "intelcron" {
		t.Errorf("with auth: %+v %v", cfg.SMTP, err)
	}
	if cfg, _ := Load(
		env(
			map[string]string{
				"INTELCRON_SMTP_HOST": "h",
				"INTELCRON_SMTP_FROM": "a@example.org",
				"INTELCRON_SMTP_TLS":  "tls",
			},
		),
	); cfg.SMTP.Port != 465 {
		t.Errorf("implicit TLS port: %d", cfg.SMTP.Port)
	}
	_, err = Load(env(map[string]string{
		"INTELCRON_SMTP_HOST": "h", "INTELCRON_SMTP_FROM": "IntelCron <a@example.org>", "INTELCRON_SMTP_TLS": "ssl",
		"INTELCRON_SMTP_PORT": "x", "INTELCRON_SMTP_USERNAME": "u",
	}))
	for _, want := range []string{
		"INTELCRON_SMTP_TLS",
		"INTELCRON_SMTP_PORT",
		"INTELCRON_SMTP_FROM",
		"INTELCRON_SMTP_PASSWORD",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want an error about %s: %v", want, err)
		}
	}
}

func TestParsePrefixes(t *testing.T) {
	got, err := ParsePrefixes(" 10.1.2.3/8, 192.0.2.7 ,::ffff:198.51.100.1,2001:db8::/32,")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.0.0.0/8", "192.0.2.7/32", "198.51.100.1/32", "2001:db8::/32"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i, p := range got {
		if p.String() != want[i] {
			t.Errorf("prefix %d = %s, want %s", i, p, want[i])
		}
	}
	for _, bad := range []string{"proxy.local", "10.0.0.0/33"} {
		if _, err := ParsePrefixes(bad); err == nil {
			t.Errorf("ParsePrefixes(%q) accepted", bad)
		}
	}
	if got, err := ParsePrefixes(""); err != nil || len(got) != 0 {
		t.Errorf("empty: %v, %v", got, err)
	}
}

func TestLoadDatabases(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if want := (database.Postgres{
		Host: "localhost", Port: 5432, User: "intelcron", Database: "intelcron", SSLMode: "prefer",
	}); cfg.Postgres != want {
		t.Errorf("Postgres defaults = %+v, want %+v", cfg.Postgres, want)
	}
	if want := (database.ClickHouse{
		Host: "localhost", Port: 9000, Protocol: "native", User: "default", Database: "intelcron",
	}); cfg.ClickHouse != want {
		t.Errorf("ClickHouse defaults = %+v, want %+v", cfg.ClickHouse, want)
	}

	// A ClickHouse behind an HTTPS proxy, and a remote PostgreSQL with TLS.
	cfg, err = Load(env(map[string]string{
		"INTELCRON_POSTGRES_HOST":       "pg.example.org",
		"INTELCRON_POSTGRES_PORT":       "6432",
		"INTELCRON_POSTGRES_PASSWORD":   "s3cret",
		"INTELCRON_POSTGRES_SSLMODE":    "verify-full",
		"INTELCRON_CLICKHOUSE_HOST":     "dwh.example.org",
		"INTELCRON_CLICKHOUSE_PORT":     "443",
		"INTELCRON_CLICKHOUSE_PROTOCOL": "http",
		"INTELCRON_CLICKHOUSE_SECURE":   "true",
		"INTELCRON_CLICKHOUSE_USER":     "app",
		"INTELCRON_CLICKHOUSE_DATABASE": "app_intelcron",
		"INTELCRON_CLICKHOUSE_CLUSTER":  "dwh-cluster",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if want := (database.Postgres{
		Host: "pg.example.org", Port: 6432, User: "intelcron", Password: "s3cret", Database: "intelcron",
		SSLMode: "verify-full",
	}); cfg.Postgres != want {
		t.Errorf("Postgres = %+v, want %+v", cfg.Postgres, want)
	}
	if want := (database.ClickHouse{
		Host: "dwh.example.org", Port: 443, Protocol: "http", Secure: true, User: "app", Database: "app_intelcron",
		Cluster: "dwh-cluster",
	}); cfg.ClickHouse != want {
		t.Errorf("ClickHouse = %+v, want %+v", cfg.ClickHouse, want)
	}

	// The ClickHouse port follows the protocol and TLS unless set.
	for _, c := range []struct {
		protocol, secure string
		port             int
	}{{"native", "false", 9000}, {"native", "true", 9440}, {"http", "false", 8123}, {"http", "true", 8443}} {
		s, err := ClickHouseSettings(env(map[string]string{
			"INTELCRON_CLICKHOUSE_PROTOCOL": c.protocol,
			"INTELCRON_CLICKHOUSE_SECURE":   c.secure,
		}))
		if err != nil || s.Port != c.port {
			t.Errorf("%s, secure %s: port %d (%v), want %d", c.protocol, c.secure, s.Port, err, c.port)
		}
	}
}

func TestLoadAppName(t *testing.T) {
	cfg, err := Load(env(map[string]string{"INTELCRON_APP_NAME": "  Acme Exposure Watch  "}))
	if err != nil || cfg.AppName != "Acme Exposure Watch" {
		t.Errorf("AppName = %q, %v", cfg.AppName, err)
	}
	if _, err = Load(env(map[string]string{"INTELCRON_APP_NAME": strings.Repeat("é", MaxAppNameLength)})); err != nil {
		t.Errorf("64 characters (not bytes) are allowed: %v", err)
	}
	for _, bad := range []string{strings.Repeat("x", MaxAppNameLength+1), "Acme\nWatch"} {
		if _, err := Load(env(map[string]string{"INTELCRON_APP_NAME": bad})); err == nil ||
			!strings.Contains(err.Error(), "INTELCRON_APP_NAME") {
			t.Errorf("%q: want an error, got %v", bad, err)
		}
	}
}

func TestLoadCensysAccount(t *testing.T) {
	for name, tc := range map[string]struct {
		orgID, clientID, secret string
		ok                      bool
	}{
		"nothing set":                           {"", "", "", true},
		"all three":                             {"org-1", "id", "hush", true},
		"organization id only (keys in the UI)": {"org-1", "", "", true},
		"no client secret":                      {"org-1", "id", "", false},
		"no client id":                          {"org-1", "", "hush", false},
		"no organization id":                    {"", "id", "hush", false},
	} {
		cfg, err := Load(env(map[string]string{
			"CENSYS_ORG_ID": tc.orgID, "CENSYS_CLIENT_ID": tc.clientID, "CENSYS_CLIENT_SECRET": tc.secret,
		}))
		if (err == nil) != tc.ok || cfg.CensysOrganizationID != tc.orgID {
			t.Errorf("%s: organization %q, error %v", name, cfg.CensysOrganizationID, err)
		}
		if err != nil &&
			(!strings.Contains(err.Error(), "CENSYS_CLIENT_SECRET") || strings.Contains(err.Error(), "hush")) {
			t.Errorf("%s: the error names the variables, never the secret: %v", name, err)
		}
	}
}
