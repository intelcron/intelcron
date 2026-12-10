package command

import (
	"context"
	"errors"
	"slices"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// IntegrationStore is the persistence of the Organization's Slack and Mattermost bot tokens (adapters/postgres).
type IntegrationStore interface {
	StoredTokens(ctx context.Context, orgID string) ([]domain.StoredToken, error)
	StoreToken(ctx context.Context, orgID, by string, t domain.StoredToken) error
	RemoveToken(ctx context.Context, orgID string, kind domain.IntegrationKind) error
}

// Cipher seals tokens for storage (platform/secrets.Box); nil without INTELCRON_SECRET_KEY.
type Cipher interface {
	Seal(plaintext, associatedData []byte) []byte
	KeyID() string
}

// Opener opens stored tokens (platform/secrets.Box).
type Opener interface {
	Open(sealed []byte, keyID string, associatedData []byte) ([]byte, error)
}

// Env reads an environment variable (os.Getenv).
type Env func(string) string

// IntegrationResolver reads and resolves how Channel kinds send: the instance's SMTP server for email, and for Slack
// and Mattermost the Organization's bot token from an environment variable, else the stored one (ADR-0014).
type IntegrationResolver struct {
	Store IntegrationStore
	Env   Env
	// Email is the SMTP server's state (from config).
	Email domain.EmailState
	// Box opens stored tokens; nil without INTELCRON_SECRET_KEY.
	Box Opener
}

// State is the state per kind for an Organization (never a token).
func (i IntegrationResolver) State(ctx context.Context, orgID string) (domain.Integrations, error) {
	stored, err := i.Store.StoredTokens(ctx, orgID)
	if err != nil {
		return domain.Integrations{}, err
	}
	out := domain.Integrations{Email: i.Email, TokenStorage: i.Box != nil}
	for _, kind := range domain.IntegrationKinds {
		s := domain.Integration{Kind: kind, Source: domain.TokenNone}
		if env := i.env(domain.TokenEnvVar(kind)); env != "" {
			s.Source, s.Last4 = domain.TokenFromEnv, domain.Last4(env)
			if kind == domain.Mattermost {
				s.ServerURL = i.env(domain.MattermostURLEnvVar)
			}
		} else if idx := slices.IndexFunc(stored, func(t domain.StoredToken) bool { return t.Kind == kind }); idx >= 0 {
			s.Source, s.Last4, s.ServerURL = domain.TokenStored, stored[idx].Last4, stored[idx].ServerURL
		}
		if kind == domain.Slack {
			out.Slack = s
		} else {
			out.Mattermost = s
		}
	}
	return out, nil
}

// Credentials are what sending to a kind needs. Errors: domain.NotSetUpError, domain.ErrCannotDecrypt.
func (i IntegrationResolver) Credentials(
	ctx context.Context,
	orgID string,
	kind domain.ChannelKind,
) (domain.Credentials, error) {
	switch kind {
	case domain.Email:
		if !i.Email.Configured {
			return domain.Credentials{}, domain.NotSetUpError{Kind: kind}
		}
		return domain.Credentials{}, nil
	case domain.Slack, domain.Mattermost:
	default:
		return domain.Credentials{}, domain.NotSetUpError{Kind: kind}
	}
	if env := i.env(domain.TokenEnvVar(kind)); env != "" {
		c := domain.Credentials{Token: env}
		if kind == domain.Mattermost {
			u, err := domain.CheckServerURL(i.env(domain.MattermostURLEnvVar))
			if err != nil {
				return domain.Credentials{}, domain.NotSetUpError{Kind: kind, NoServerURL: true}
			}
			c.ServerURL = u
		}
		return c, nil
	}
	stored, err := i.Store.StoredTokens(ctx, orgID)
	if err != nil {
		return domain.Credentials{}, err
	}
	idx := slices.IndexFunc(stored, func(t domain.StoredToken) bool { return t.Kind == kind })
	if idx < 0 || i.Box == nil {
		return domain.Credentials{}, domain.NotSetUpError{Kind: kind}
	}
	t := stored[idx]
	plain, err := i.Box.Open(t.Ciphertext, t.KeyID, domain.TokenAssociatedData(orgID, kind))
	if err != nil {
		return domain.Credentials{}, domain.ErrCannotDecrypt
	}
	return domain.Credentials{Token: string(plain), ServerURL: t.ServerURL}, nil
}

func (i IntegrationResolver) env(key string) string {
	if i.Env == nil {
		return ""
	}
	return i.Env(key)
}

// GetIntegrations shows how each Channel kind sends. Admins only.
type GetIntegrations struct{ Integrations IntegrationResolver }

// Handle errors: auth.ErrForbidden.
func (g GetIntegrations) Handle(ctx context.Context) (domain.Integrations, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return domain.Integrations{}, err
	}
	return g.Integrations.State(ctx, p.OrgID)
}

// SetIntegration stores the Organization's Slack or Mattermost bot token, encrypted. Admins only.
type SetIntegration struct {
	Integrations IntegrationResolver
	// Cipher is nil without INTELCRON_SECRET_KEY: then tokens cannot be stored.
	Cipher Cipher
}

// Handle errors: auth.ErrForbidden, domain.InvalidFieldError, domain.ErrTokenFromEnv, domain.ErrTokenStorageOff.
func (s SetIntegration) Handle(
	ctx context.Context,
	kind domain.IntegrationKind,
	token, serverURL string,
) (domain.Integrations, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return domain.Integrations{}, err
	}
	stored, plain, err := domain.CheckToken(kind, token, serverURL)
	if err != nil {
		return domain.Integrations{}, err
	}
	if s.Integrations.env(domain.TokenEnvVar(kind)) != "" {
		return domain.Integrations{}, domain.ErrTokenFromEnv
	}
	if s.Cipher == nil {
		return domain.Integrations{}, domain.ErrTokenStorageOff
	}
	stored.Ciphertext = s.Cipher.Seal([]byte(plain), domain.TokenAssociatedData(p.OrgID, kind))
	stored.KeyID = s.Cipher.KeyID()
	if err := s.Integrations.Store.StoreToken(ctx, p.OrgID, p.UserID, stored); err != nil {
		return domain.Integrations{}, err
	}
	return s.Integrations.State(ctx, p.OrgID)
}

// RemoveIntegration removes the stored token of a kind (one from an environment variable stays). Admins only.
type RemoveIntegration struct{ Integrations IntegrationResolver }

// Handle errors: auth.ErrForbidden, domain.InvalidFieldError.
func (r RemoveIntegration) Handle(ctx context.Context, kind domain.IntegrationKind) (domain.Integrations, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return domain.Integrations{}, err
	}
	if kind != domain.Slack && kind != domain.Mattermost {
		return domain.Integrations{}, domain.InvalidFieldError{
			Field:  "/kind",
			Reason: "Only Slack and Mattermost use a bot token.",
		}
	}
	if err := r.Integrations.Store.RemoveToken(ctx, p.OrgID, kind); err != nil {
		return domain.Integrations{}, err
	}
	return r.Integrations.State(ctx, p.OrgID)
}

// Sender delivers a Notification to a Channel of one kind (adapters/notify). Errors: domain.DeliveryError (a reason
// that is safe to show; Temporary ones are worth retrying), context errors.
type Sender interface {
	Send(ctx context.Context, target string, creds domain.Credentials, n domain.Notification) error
}

// TestChannel sends a test message to a Channel, so an Admin sees that Alerts will arrive. Admins only.
type TestChannel struct {
	Channels     ChannelStore
	Integrations IntegrationResolver
	Senders      map[domain.ChannelKind]Sender
	PublicURL    string
	// AppName is the instance's own name for the message (INTELCRON_APP_NAME); empty: IntelCron.
	AppName string
}

// Handle errors: auth.ErrForbidden, domain.ErrNotFound, domain.NotSetUpError, domain.ErrCannotDecrypt,
// domain.DeliveryError.
func (t TestChannel) Handle(ctx context.Context, channelID string) error {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return err
	}
	ch, err := t.Channels.Channel(ctx, p.OrgID, channelID)
	if err != nil {
		return err
	}
	sender, ok := t.Senders[ch.Kind]
	if !ok {
		return domain.NotSetUpError{Kind: ch.Kind}
	}
	creds, err := t.Integrations.Credentials(ctx, p.OrgID, ch.Kind)
	if err != nil {
		return err
	}
	err = sender.Send(ctx, ch.Target, creds, domain.TestNotification(ch.Name, t.PublicURL, t.AppName))
	var delivery domain.DeliveryError
	unexplained := err != nil && !errors.As(err, &delivery) && ctx.Err() == nil
	if unexplained {
		return domain.DeliveryError{Reason: couldNotSend, Temporary: true}
	}
	return err
}
