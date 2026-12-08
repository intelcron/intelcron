// Package oidc is the identity context's adapter for the Organization's OIDC identity provider
// (coreos/go-oidc + golang.org/x/oauth2; ADR-0010).
package oidc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/identity/domain"
)

// Config is the identity provider's client registration. ClientSecret is a secret: never log it.
type Config struct {
	Issuer, ClientID, ClientSecret string
	Scopes                         []string
	// RedirectURL is IntelCron's callback, registered at the identity provider.
	RedirectURL string
}

// Provider implements command.IdentityProvider. It discovers the provider lazily (and again after a
// failure), so IntelCron starts even when the identity provider is down.
type Provider struct {
	cfg    Config
	client *http.Client

	mu       sync.Mutex
	oauth    *oauth2.Config
	verifier *gooidc.IDTokenVerifier
}

var _ command.IdentityProvider = (*Provider)(nil)

// New returns a Provider; every request to the identity provider times out after 10 seconds.
func New(cfg Config) *Provider {
	return &Provider{cfg: cfg, client: &http.Client{Timeout: 10 * time.Second}}
}

func (p *Provider) ctx(ctx context.Context) context.Context {
	return gooidc.ClientContext(ctx, p.client)
}

// discover fetches the provider's configuration once. It holds the lock during the request (up to 10
// seconds), so while the identity provider is down, SSO starts wait in line rather than all asking at once.
func (p *Provider) discover(ctx context.Context) (*oauth2.Config, *gooidc.IDTokenVerifier, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.oauth != nil {
		return p.oauth, p.verifier, nil
	}
	provider, err := gooidc.NewProvider(p.ctx(ctx), p.cfg.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("discover %s: %w", p.cfg.Issuer, err)
	}
	p.oauth = &oauth2.Config{
		ClientID: p.cfg.ClientID, ClientSecret: p.cfg.ClientSecret, RedirectURL: p.cfg.RedirectURL,
		Endpoint: provider.Endpoint(), Scopes: p.cfg.Scopes,
	}
	p.verifier = provider.Verifier(&gooidc.Config{ClientID: p.cfg.ClientID})
	return p.oauth, p.verifier, nil
}

// AuthCodeURL implements command.IdentityProvider.
func (p *Provider) AuthCodeURL(ctx context.Context, state, nonce, codeVerifier string) (string, error) {
	oauth, _, err := p.discover(ctx)
	if err != nil {
		return "", err
	}
	return oauth.AuthCodeURL(state, gooidc.Nonce(nonce), oauth2.S256ChallengeOption(codeVerifier)), nil
}

// Exchange implements command.IdentityProvider.
func (p *Provider) Exchange(ctx context.Context, code, codeVerifier, nonce string) (domain.SSOClaims, error) {
	oauth, verifier, err := p.discover(ctx)
	if err != nil {
		return domain.SSOClaims{}, err
	}
	ctx = p.ctx(ctx)
	token, err := oauth.Exchange(ctx, code, oauth2.VerifierOption(codeVerifier))
	if err != nil {
		return domain.SSOClaims{}, exchangeError(err)
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || raw == "" {
		return domain.SSOClaims{}, errors.New("token response has no id_token")
	}
	idToken, err := verifier.Verify(ctx, raw) // signature, issuer, audience, expiry
	if err != nil {
		return domain.SSOClaims{}, fmt.Errorf("verify ID token: %w", err)
	}
	if idToken.Nonce != nonce {
		return domain.SSOClaims{}, errors.New("ID token nonce does not match")
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified any    `json:"email_verified"` // bool, or "true" with some providers
		Name          string `json:"name"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return domain.SSOClaims{}, fmt.Errorf("ID token claims: %w", err)
	}
	return domain.SSOClaims{
		Subject:       idToken.Subject,
		Email:         claims.Email,
		EmailVerified: verified(claims.EmailVerified),
		Name:          claims.Name,
	}, nil
}

// exchangeError keeps only the OAuth error code and HTTP status of a failed token exchange: an
// oauth2.RetrieveError's text holds the identity provider's whole answer, which is never logged (ADR-0016).
func exchangeError(err error) error {
	var retrieve *oauth2.RetrieveError
	if !errors.As(err, &retrieve) {
		return fmt.Errorf("token exchange: %w", err)
	}
	status := 0
	if retrieve.Response != nil {
		status = retrieve.Response.StatusCode
	}
	return fmt.Errorf("token exchange: identity provider answered HTTP %d, error %q", status, retrieve.ErrorCode)
}

// verified reads the email_verified claim: a boolean, or the string "true" with some providers.
func verified(v any) bool {
	switch v := v.(type) {
	case bool:
		return v
	case string:
		return v == "true"
	}
	return false
}
