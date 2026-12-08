package domain

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// IntegrationKind is a Channel kind that sends with the Organization's bot token (Slack, Mattermost). Email uses
// the instance's SMTP server instead (ADR-0014).
type IntegrationKind = ChannelKind

// IntegrationKinds are the Channel kinds with a bot token.
var IntegrationKinds = []IntegrationKind{Slack, Mattermost}

// TokenEnvVar is the environment variable that may hold a kind's bot token (it wins over a stored token).
func TokenEnvVar(k IntegrationKind) string {
	switch k {
	case Slack:
		return "SLACK_BOT_TOKEN"
	case Mattermost:
		return "MATTERMOST_BOT_TOKEN"
	default: // email sends through the instance's mail server, without a bot token
		return ""
	}
}

// MattermostURLEnvVar holds the Mattermost server's address when its token comes from MATTERMOST_BOT_TOKEN.
const MattermostURLEnvVar = "MATTERMOST_URL"

// TokenSource says where a kind's token comes from.
type TokenSource string

// The TokenSource values: an environment variable, stored encrypted, or none.
const (
	TokenFromEnv TokenSource = "env"
	TokenStored  TokenSource = "stored"
	TokenNone    TokenSource = "none"
)

// Integration is the state of a kind's bot token, never the token itself.
type Integration struct {
	Kind      IntegrationKind
	Source    TokenSource
	Last4     string
	ServerURL string // Mattermost only
}

// EmailState is whether the instance can send email, and from which address.
type EmailState struct {
	Configured bool
	From       string
}

// Integrations is how each Channel kind sends, and whether tokens can be stored at all.
type Integrations struct {
	Email        EmailState
	Slack        Integration
	Mattermost   Integration
	TokenStorage bool
}

// StoredToken is a token as stored: encrypted, with the master key's id and its last 4 characters.
type StoredToken struct {
	Kind       IntegrationKind
	ServerURL  string
	Ciphertext []byte
	KeyID      string
	Last4      string
}

// Credentials is what sending to a Slack or Mattermost Channel needs; a secret: never log it.
type Credentials struct {
	Token     string
	ServerURL string
}

var (
	// ErrTokenFromEnv reports that an environment variable sets this token, so it cannot be changed here.
	ErrTokenFromEnv = errors.New("this token comes from an environment variable and cannot be changed here")
	// ErrTokenStorageOff reports that tokens cannot be stored without INTELCRON_SECRET_KEY.
	ErrTokenStorageOff = errors.New("tokens cannot be stored: INTELCRON_SECRET_KEY is not set")
	// ErrCannotDecrypt reports that a stored token no longer opens (another master key).
	ErrCannotDecrypt = errors.New("the stored token cannot be read: INTELCRON_SECRET_KEY changed; enter it again")
)

// NotSetUpError reports that a Channel kind cannot send yet (no SMTP server, or no bot token). NoServerURL: the
// Mattermost bot token comes from MATTERMOST_BOT_TOKEN, but MATTERMOST_URL is missing or not a valid address.
type NotSetUpError struct {
	Kind        ChannelKind
	NoServerURL bool
}

func (e NotSetUpError) Error() string {
	if e.NoServerURL {
		return "Mattermost Channels cannot send: MATTERMOST_BOT_TOKEN is set, but MATTERMOST_URL is missing or " +
			"not a valid address (e.g. https://chat.example.org)."
	}
	switch e.Kind {
	case Email:
		return "Email Channels cannot send: the instance has no mail server (INTELCRON_SMTP_HOST)."
	case Slack:
		return "Slack Channels cannot send yet: add the Organization's Slack bot token in Settings → Channels."
	case Mattermost:
		return "Mattermost Channels cannot send yet: add the Mattermost server and bot token in Settings → Channels."
	}
	return "This Channel kind cannot send."
}

// DeliveryError reports that the mail server or platform did not take a message. Reason is safe to show (never a
// token); Temporary failures are worth retrying, after RetryAfter when the platform said so.
type DeliveryError struct {
	Reason     string
	Temporary  bool
	RetryAfter time.Duration
}

func (e DeliveryError) Error() string { return e.Reason }

// MaxTokenLength bounds a bot token.
const MaxTokenLength = 512

// CheckToken trims and checks a token to store for a kind, and for Mattermost its server's address (http or
// https, no query or fragment; a path is allowed for a server under a subpath). Errors: InvalidFieldError.
func CheckToken(kind IntegrationKind, token, serverURL string) (StoredToken, string, error) {
	token = strings.TrimSpace(token)
	switch {
	case kind != Slack && kind != Mattermost:
		return StoredToken{}, "", InvalidFieldError{
			Field:  "/kind",
			Reason: "Only Slack and Mattermost use a bot token.",
		}
	case token == "":
		return StoredToken{}, "", InvalidFieldError{Field: "/token", Reason: "Enter the bot token."}
	case utf8.RuneCountInString(token) > MaxTokenLength || strings.ContainsAny(token, " \t\r\n"):
		return StoredToken{}, "", InvalidFieldError{Field: "/token", Reason: "This does not look like a bot token."}
	case kind == Slack && !strings.HasPrefix(token, "xoxb-"):
		return StoredToken{}, "", InvalidFieldError{Field: "/token", Reason: "A Slack bot token starts with xoxb-."}
	}
	out := StoredToken{Kind: kind, Last4: Last4(token)}
	if kind == Mattermost {
		u, err := CheckServerURL(serverURL)
		if err != nil {
			return StoredToken{}, "", err
		}
		out.ServerURL = u
	}
	return out, token, nil
}

// CheckServerURL checks and normalizes a Mattermost server address (no trailing slash).
func CheckServerURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	isWeb := raw != "" && err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
	isPlain := isWeb && u.RawQuery == "" && u.Fragment == "" && u.User == nil
	if !isPlain {
		return "", InvalidFieldError{
			Field:  "/serverUrl",
			Reason: "Enter the Mattermost server's address, e.g. https://chat.example.org.",
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// Last4 is what is shown of a token.
func Last4(token string) string {
	r := []rune(token)
	return string(r[max(0, len(r)-4):])
}

// TokenAssociatedData binds a stored token to its Organization and kind, so a copied row does not open.
func TokenAssociatedData(orgID string, kind IntegrationKind) []byte {
	return fmt.Appendf(nil, "channel-integration|%s|%s", orgID, kind)
}
