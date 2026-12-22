// Package config reads IntelCron's configuration from environment variables (ADR-0010: configuration
// and secrets come only from the environment). Every variable is documented in .env.example.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/mail"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/intelcron/intelcron/internal/platform/database"
)

// Role is a process role (ADR-0006).
type Role string

// The process roles (ADR-0006).
const (
	RoleAPI       Role = "api"
	RoleScheduler Role = "scheduler"
	RoleWorker    Role = "worker"
)

// AllRoles is what INTELCRON_ROLES=all expands to.
var AllRoles = []Role{RoleAPI, RoleScheduler, RoleWorker}

// Config is the process configuration.
type Config struct {
	// Roles this process runs (INTELCRON_ROLES: "all" or a comma-separated list).
	Roles []Role
	// HTTPAddr is the listen address for the API, UI and health endpoints (INTELCRON_HTTP_ADDR).
	HTTPAddr string
	// LogLevel is debug, info, warn or error (INTELCRON_LOG_LEVEL).
	LogLevel slog.Level
	// LogFormat is json or text (INTELCRON_LOG_FORMAT).
	LogFormat string
	// ShutdownTimeout bounds graceful shutdown (INTELCRON_SHUTDOWN_TIMEOUT, Go duration).
	ShutdownTimeout time.Duration
	// Postgres is how to reach PostgreSQL (INTELCRON_POSTGRES_*; ADR-0005).
	Postgres database.Postgres
	// ClickHouse is how to reach ClickHouse (INTELCRON_CLICKHOUSE_*; ADR-0005).
	ClickHouse database.ClickHouse
	// AppName is the name the UI shows instead of "IntelCron", without the logo, and Channel test messages use
	// (INTELCRON_APP_NAME, at most 64 characters). Empty (the default): IntelCron with its logo.
	AppName string
	// PublicURL is where users reach IntelCron, used in links such as password setup links
	// (INTELCRON_PUBLIC_URL, default http://localhost:8080).
	PublicURL string
	// SecureCookies marks the session cookie Secure with the __Host- prefix (INTELCRON_SECURE_COOKIES,
	// default true). Only turn it off for plain-HTTP test installs: browsers then drop Secure cookies.
	SecureCookies bool
	// OIDC is single sign-on with the Organization's identity provider (ADR-0010); off when Issuer is empty.
	OIDC OIDC
	// SecretKey is the master key that encrypts API keys entered in the UI (INTELCRON_SECRET_KEY: 32 random
	// bytes, base64). Optional: without it, keys can only come from environment variables. A secret: never log it.
	SecretKey []byte
	// ShodanBaseURL, URLScanBaseURL, CensysBaseURL and VirusTotalBaseURL override those platforms' API addresses
	// (INTELCRON_SHODAN_URL, INTELCRON_URLSCAN_URL, INTELCRON_CENSYS_URL, INTELCRON_VIRUSTOTAL_URL; default: each
	// client's DefaultBaseURL), for tests, proxies and the dev stand-in server. VirusTotal's Connector is boilerplate
	// only (docs/ROADMAP.md item 1).
	ShodanBaseURL, URLScanBaseURL, CensysBaseURL, VirusTotalBaseURL string
	// CensysOrganizationID is the Censys organization searches and credits belong to (CENSYS_ORG_ID): needed with a
	// service account (CENSYS_CLIENT_ID, CENSYS_CLIENT_SECRET; read where keys are used, like the other platform keys)
	// and for Starter and Enterprise accounts, empty for a Free one. Not a secret.
	CensysOrganizationID string
	// SMTP is the mail server that sends Alert emails (INTELCRON_SMTP_*); email Channels cannot send without it.
	SMTP SMTP
	// SlackBaseURL overrides Slack's Web API address (INTELCRON_SLACK_URL; default https://slack.com/api). For
	// tests and proxies only.
	SlackBaseURL string
	// LocalSignIn says who may sign in with a password (INTELCRON_LOCAL_SIGNIN): "on" (everyone, the
	// default) or "admins" (only Admins, as a break-glass account; everyone else uses SSO).
	LocalSignIn string
	// TrustedProxies are the reverse proxies whose X-Forwarded-For header gives the client's address, for the
	// sign-in rate limit per address (INTELCRON_TRUSTED_PROXIES: comma-separated addresses or CIDR ranges, e.g.
	// 172.18.0.0/16). Empty (the default): the header is ignored and the client is the TCP peer.
	TrustedProxies []netip.Prefix
}

// OIDC configures single sign-on (INTELCRON_OIDC_*). The client secret is a secret: never log it.
type OIDC struct {
	// Issuer is the identity provider's issuer URL (INTELCRON_OIDC_ISSUER); empty turns SSO off.
	Issuer       string
	ClientID     string   // INTELCRON_OIDC_CLIENT_ID
	ClientSecret string   // INTELCRON_OIDC_CLIENT_SECRET
	Scopes       []string // INTELCRON_OIDC_SCOPES, space-separated; default "openid email profile"
	// Name is shown on the sign-in button, "Sign in with <Name>" (INTELCRON_OIDC_NAME, default "SSO").
	Name string
	// TrustEmail treats every email the identity provider sends as verified (INTELCRON_OIDC_TRUST_EMAIL, default
	// false): for a corporate identity provider where only the organization assigns addresses and that sends no
	// email_verified claim, such as Microsoft Entra ID. Anyone who can change their own email there could then
	// take the IntelCron account invited under that address.
	TrustEmail bool
}

// Enabled reports whether SSO is configured.
func (o OIDC) Enabled() bool { return o.Issuer != "" }

// SMTP configures the mail server for email Channels (INTELCRON_SMTP_*). The password is a secret: never log it.
type SMTP struct {
	Host     string // INTELCRON_SMTP_HOST; empty: no email is sent
	Port     int    // INTELCRON_SMTP_PORT; default 587 (starttls), 465 (tls) or 25 (none)
	Username string // INTELCRON_SMTP_USERNAME; empty: no authentication
	Password string // INTELCRON_SMTP_PASSWORD
	From     string // INTELCRON_SMTP_FROM: the sender address, e.g. intelcron@example.org (required with a host)
	// TLS is how the connection is secured (INTELCRON_SMTP_TLS): "starttls" (default), "tls" (implicit TLS) or
	// "none" (only for a local relay or a dev server such as Mailpit).
	TLS string
}

// Enabled reports whether a mail server is configured.
func (s SMTP) Enabled() bool { return s.Host != "" }

// Has reports whether the process runs role r.
func (c Config) Has(r Role) bool { return slices.Contains(c.Roles, r) }

// IsAll reports whether the process runs every role (INTELCRON_ROLES=all or all three listed).
func (c Config) IsAll() bool {
	for _, r := range AllRoles {
		if !c.Has(r) {
			return false
		}
	}
	return true
}

// Load builds the Config from getenv (usually os.Getenv). It returns all problems at once.
func Load(getenv func(string) string) (Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}

	var errs []error
	cfg := Config{
		HTTPAddr:  get("INTELCRON_HTTP_ADDR", ":8080"),
		LogFormat: get("INTELCRON_LOG_FORMAT", "json"),
		PublicURL: strings.TrimRight(get("INTELCRON_PUBLIC_URL", "http://localhost:8080"), "/"),
	}
	if !isHTTPURL(cfg.PublicURL) {
		errs = append(
			errs,
			errors.New("INTELCRON_PUBLIC_URL: must be an http(s) URL such as https://intelcron.example.org"),
		)
	}
	secure, err := strconv.ParseBool(get("INTELCRON_SECURE_COOKIES", "true"))
	if err != nil {
		errs = append(errs, errors.New("INTELCRON_SECURE_COOKIES: must be true or false"))
	}
	cfg.SecureCookies = secure
	cfg.Postgres, err = readPostgres(get)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.ClickHouse, err = readClickHouse(get)
	if err != nil {
		errs = append(errs, err)
	}

	roles, err := ParseRoles(get("INTELCRON_ROLES", "all"))
	if err != nil {
		errs = append(errs, fmt.Errorf("INTELCRON_ROLES: %w", err))
	}
	cfg.Roles = roles

	if err := cfg.LogLevel.UnmarshalText([]byte(get("INTELCRON_LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("INTELCRON_LOG_LEVEL: %w", err))
	}

	if cfg.LogFormat != "json" && cfg.LogFormat != "text" {
		errs = append(errs, fmt.Errorf("INTELCRON_LOG_FORMAT: %q is not json or text", cfg.LogFormat))
	}

	timeout, err := time.ParseDuration(get("INTELCRON_SHUTDOWN_TIMEOUT", "15s"))
	switch {
	case err != nil:
		errs = append(errs, fmt.Errorf("INTELCRON_SHUTDOWN_TIMEOUT: %w", err))
	case timeout <= 0:
		errs = append(errs, errors.New("INTELCRON_SHUTDOWN_TIMEOUT: must be positive"))
	}
	cfg.ShutdownTimeout = timeout

	cfg.OIDC, err = readOIDC(get)
	if err != nil {
		errs = append(errs, err)
	}
	if raw := get("INTELCRON_SECRET_KEY", ""); raw != "" {
		key, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(key) != 32 {
			errs = append(
				errs,
				errors.New(
					"INTELCRON_SECRET_KEY: must be 32 random bytes in base64, e.g. from `openssl rand -base64 32`",
				),
			)
		}
		cfg.SecretKey = key
	}
	cfg.ShodanBaseURL = strings.TrimRight(get("INTELCRON_SHODAN_URL", ""), "/")
	cfg.URLScanBaseURL = strings.TrimRight(get("INTELCRON_URLSCAN_URL", ""), "/")
	cfg.CensysBaseURL = strings.TrimRight(get("INTELCRON_CENSYS_URL", ""), "/")
	cfg.CensysOrganizationID = get("CENSYS_ORG_ID", "")
	if err := checkCensysAccount(get, cfg.CensysOrganizationID); err != nil {
		errs = append(errs, err)
	}
	cfg.VirusTotalBaseURL = strings.TrimRight(get("INTELCRON_VIRUSTOTAL_URL", ""), "/")
	cfg.SlackBaseURL = strings.TrimRight(get("INTELCRON_SLACK_URL", ""), "/")
	cfg.SMTP, err = readSMTP(get)
	if err != nil {
		errs = append(errs, err)
	}
	cfg.AppName = get("INTELCRON_APP_NAME", "")
	if err := checkAppName(cfg.AppName); err != nil {
		errs = append(errs, fmt.Errorf("INTELCRON_APP_NAME: %w", err))
	}
	cfg.LocalSignIn = get("INTELCRON_LOCAL_SIGNIN", "on")
	switch {
	case cfg.LocalSignIn != "on" && cfg.LocalSignIn != "admins":
		errs = append(errs, fmt.Errorf("INTELCRON_LOCAL_SIGNIN: %q is not on or admins", cfg.LocalSignIn))
	case cfg.LocalSignIn == "admins" && !cfg.OIDC.Enabled():
		errs = append(
			errs,
			errors.New("INTELCRON_LOCAL_SIGNIN=admins needs SSO (INTELCRON_OIDC_ISSUER), or non-Admins cannot sign in"),
		)
	}

	cfg.TrustedProxies, err = ParsePrefixes(get("INTELCRON_TRUSTED_PROXIES", ""))
	if err != nil {
		errs = append(errs, fmt.Errorf("INTELCRON_TRUSTED_PROXIES: %w", err))
	}

	return cfg, errors.Join(errs...)
}

// checkCensysAccount reports a Censys service account that is only partly set: its client id, client secret and
// organization id work only together. An organization id alone is fine (keys entered in the UI use it).
func checkCensysAccount(get func(key, def string) string, organizationID string) error {
	id, secret := get("CENSYS_CLIENT_ID", ""), get("CENSYS_CLIENT_SECRET", "")
	if id == "" && secret == "" {
		return nil
	}
	if id == "" || secret == "" || organizationID == "" {
		return errors.New("CENSYS_CLIENT_ID, CENSYS_CLIENT_SECRET and CENSYS_ORG_ID: set all three, or no client id " +
			"and secret")
	}
	return nil
}

// ParsePrefixes parses a comma-separated list of IP addresses and CIDR ranges ("10.0.0.0/8, 192.0.2.7"); an
// address is a range of one. IPv4-mapped IPv6 forms become IPv4. Empty gives none.
func ParsePrefixes(s string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for part := range strings.SplitSeq(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "/") {
			p, err := netip.ParsePrefix(part)
			if err != nil {
				return nil, fmt.Errorf("%q is not an address or CIDR range", part)
			}
			if p.Addr().Is4In6() {
				p = netip.PrefixFrom(p.Addr().Unmap(), max(p.Bits()-96, 0))
			}
			prefixes = append(prefixes, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("%q is not an address or CIDR range", part)
		}
		a = a.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(a, a.BitLen()))
	}
	return prefixes, nil
}

// isHTTPURL reports whether s is an absolute http or https URL with a host.
func isHTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// MaxAppNameLength is the most characters INTELCRON_APP_NAME may have: it fits the sidebar header and a tab title.
const MaxAppNameLength = 64

// checkAppName refuses a name that is too long or holds control characters (line breaks, tabs), which the UI and
// message titles cannot show.
func checkAppName(name string) error {
	if n := utf8.RuneCountInString(name); n > MaxAppNameLength {
		return fmt.Errorf("%d characters, at most %d", n, MaxAppNameLength)
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return errors.New("must not contain control characters such as line breaks")
	}
	return nil
}

// readOIDC reads INTELCRON_OIDC_*; without an issuer single sign-on is off and the rest is not checked.
func readOIDC(get func(key, def string) string) (OIDC, error) {
	o := OIDC{
		Issuer:       strings.TrimRight(get("INTELCRON_OIDC_ISSUER", ""), "/"),
		ClientID:     get("INTELCRON_OIDC_CLIENT_ID", ""),
		ClientSecret: get("INTELCRON_OIDC_CLIENT_SECRET", ""),
		Scopes:       strings.Fields(get("INTELCRON_OIDC_SCOPES", "openid email profile")),
		Name:         get("INTELCRON_OIDC_NAME", "SSO"),
	}
	if !o.Enabled() {
		return o, nil
	}
	var errs []error
	trust, err := strconv.ParseBool(get("INTELCRON_OIDC_TRUST_EMAIL", "false"))
	if err != nil {
		errs = append(errs, errors.New("INTELCRON_OIDC_TRUST_EMAIL: must be true or false"))
	}
	o.TrustEmail = trust
	if !isHTTPURL(o.Issuer) {
		errs = append(errs, errors.New(
			"INTELCRON_OIDC_ISSUER: must be the identity provider's issuer URL, e.g. https://login.example.org",
		))
	}
	if o.ClientID == "" || o.ClientSecret == "" {
		errs = append(errs, errors.New(
			"INTELCRON_OIDC_CLIENT_ID and INTELCRON_OIDC_CLIENT_SECRET: required with INTELCRON_OIDC_ISSUER",
		))
	}
	if !slices.Contains(o.Scopes, "openid") {
		errs = append(errs, errors.New("INTELCRON_OIDC_SCOPES: must include openid"))
	}
	return o, errors.Join(errs...)
}

// readSMTP reads INTELCRON_SMTP_*; without a host it is off and the rest is ignored.
func readSMTP(get func(key, def string) string) (SMTP, error) {
	s := SMTP{
		Host:     get("INTELCRON_SMTP_HOST", ""),
		Username: get("INTELCRON_SMTP_USERNAME", ""),
		Password: get("INTELCRON_SMTP_PASSWORD", ""),
		From:     get("INTELCRON_SMTP_FROM", ""),
		TLS:      strings.ToLower(get("INTELCRON_SMTP_TLS", "starttls")),
	}
	if !s.Enabled() {
		return SMTP{}, nil
	}
	var errs []error
	defaults := map[string]int{"starttls": 587, "tls": 465, "none": 25}
	def, ok := defaults[s.TLS]
	if !ok {
		errs = append(errs, fmt.Errorf("INTELCRON_SMTP_TLS: %q is not starttls, tls or none", s.TLS))
	}
	s.Port = def
	if raw := get("INTELCRON_SMTP_PORT", ""); raw != "" {
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			errs = append(errs, fmt.Errorf("INTELCRON_SMTP_PORT: %q is not a port number", raw))
		}
		s.Port = port
	}
	if a, err := mail.ParseAddress(s.From); err != nil || a.Name != "" {
		errs = append(errs, errors.New(
			"INTELCRON_SMTP_FROM: required with INTELCRON_SMTP_HOST, one address such as intelcron@example.org",
		))
	}
	if s.Username != "" && s.Password == "" {
		errs = append(errs, errors.New("INTELCRON_SMTP_PASSWORD: required with INTELCRON_SMTP_USERNAME"))
	}
	return s, errors.Join(errs...)
}

// ParseRoles parses "all" or a comma-separated list of roles, without duplicates.
func ParseRoles(s string) ([]Role, error) {
	if strings.TrimSpace(s) == "all" {
		return slices.Clone(AllRoles), nil
	}
	var roles []Role
	for part := range strings.SplitSeq(s, ",") {
		r := Role(strings.TrimSpace(part))
		switch {
		case r == "":
			continue
		case !slices.Contains(AllRoles, r):
			return nil, fmt.Errorf("unknown role %q (use all, api, scheduler or worker)", r)
		case !slices.Contains(roles, r):
			roles = append(roles, r)
		}
	}
	if len(roles) == 0 {
		return nil, errors.New("no roles given")
	}
	return roles, nil
}

// sslModes are libpq's sslmode values.
var sslModes = []string{"disable", "allow", "prefer", "require", "verify-ca", "verify-full"}

// readPostgres reads INTELCRON_POSTGRES_*: host, user and database are required.
func readPostgres(get func(key, def string) string) (database.Postgres, error) {
	s := database.Postgres{
		Host:     get("INTELCRON_POSTGRES_HOST", ""),
		User:     get("INTELCRON_POSTGRES_USER", ""),
		Password: get("INTELCRON_POSTGRES_PASSWORD", ""),
		Database: get("INTELCRON_POSTGRES_DATABASE", ""),
		SSLMode:  get("INTELCRON_POSTGRES_SSLMODE", "prefer"),
	}
	var errs []error
	errs = append(errs, required(map[string]string{
		"INTELCRON_POSTGRES_HOST":     s.Host,
		"INTELCRON_POSTGRES_USER":     s.User,
		"INTELCRON_POSTGRES_DATABASE": s.Database,
	})...)
	var err error
	if s.Port, err = port(get("INTELCRON_POSTGRES_PORT", "5432")); err != nil {
		errs = append(errs, fmt.Errorf("INTELCRON_POSTGRES_PORT: %w", err))
	}
	if !slices.Contains(sslModes, s.SSLMode) {
		errs = append(errs, fmt.Errorf("INTELCRON_POSTGRES_SSLMODE: %q is not one of %s", s.SSLMode,
			strings.Join(sslModes, ", ")))
	}
	return s, errors.Join(errs...)
}

// ClickHouseSettings reads INTELCRON_CLICKHOUSE_* from getenv (usually os.Getenv), as Load does; for tools that
// need only ClickHouse, such as the Observables overview benchmark.
func ClickHouseSettings(getenv func(string) string) (database.ClickHouse, error) {
	return readClickHouse(func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	})
}

// readClickHouse reads INTELCRON_CLICKHOUSE_*: host and database are required; the port defaults by protocol and
// TLS (native 9000 or 9440, http 8123 or 8443). The database and the optional cluster (ADR-0017) are names that
// migrations write into their SQL, so they may only hold letters, digits, _ and -.
func readClickHouse(get func(key, def string) string) (database.ClickHouse, error) {
	s := database.ClickHouse{
		Host:     get("INTELCRON_CLICKHOUSE_HOST", ""),
		Protocol: get("INTELCRON_CLICKHOUSE_PROTOCOL", database.ProtocolNative),
		User:     get("INTELCRON_CLICKHOUSE_USER", "default"),
		Password: get("INTELCRON_CLICKHOUSE_PASSWORD", ""),
		Database: get("INTELCRON_CLICKHOUSE_DATABASE", ""),
		Cluster:  get("INTELCRON_CLICKHOUSE_CLUSTER", ""),
	}
	errs := required(map[string]string{
		"INTELCRON_CLICKHOUSE_HOST":     s.Host,
		"INTELCRON_CLICKHOUSE_DATABASE": s.Database,
	})
	for _, n := range []struct{ key, value string }{
		{"INTELCRON_CLICKHOUSE_DATABASE", s.Database},
		{"INTELCRON_CLICKHOUSE_CLUSTER", s.Cluster},
	} {
		if n.value != "" && !clickhouseName.MatchString(n.value) {
			errs = append(errs, fmt.Errorf("%s: %q may only hold letters, digits, _ and -", n.key, n.value))
		}
	}
	if s.Protocol != database.ProtocolNative && s.Protocol != database.ProtocolHTTP {
		errs = append(errs, fmt.Errorf("INTELCRON_CLICKHOUSE_PROTOCOL: %q is not native or http", s.Protocol))
	}
	secure, err := strconv.ParseBool(get("INTELCRON_CLICKHOUSE_SECURE", "false"))
	if err != nil {
		errs = append(errs, errors.New("INTELCRON_CLICKHOUSE_SECURE: must be true or false"))
	}
	s.Secure = secure
	defaultPort := "9000"
	switch http := s.Protocol == database.ProtocolHTTP; {
	case http && secure:
		defaultPort = "8443"
	case http:
		defaultPort = "8123"
	case secure:
		defaultPort = "9440"
	}
	if s.Port, err = port(get("INTELCRON_CLICKHOUSE_PORT", defaultPort)); err != nil {
		errs = append(errs, fmt.Errorf("INTELCRON_CLICKHOUSE_PORT: %w", err))
	}
	return s, errors.Join(errs...)
}

// clickhouseName is a ClickHouse database or cluster name that is safe to quote into SQL.
var clickhouseName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// required returns an error per variable in vars (name → value) that is empty, in name order.
func required(vars map[string]string) []error {
	var errs []error
	for _, k := range slices.Sorted(maps.Keys(vars)) {
		if vars[k] == "" {
			errs = append(errs, fmt.Errorf("%s: required (see .env.example)", k))
		}
	}
	return errs
}

// port parses a TCP port, 1–65535.
func port(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("%q is not a port (1–65535)", s)
	}
	return n, nil
}
