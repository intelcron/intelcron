package command

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"time"

	"github.com/intelcron/intelcron/internal/identity/domain"
)

// SSOStore is the persistence single sign-on needs (implemented by adapters/postgres).
type SSOStore interface {
	CreateSSOSignIn(ctx context.Context, a domain.SSOAttempt) error
	// TakeSSOSignIn uses up a sign-in in progress by its state hash (domain.ErrNotFound when unknown,
	// used or expired).
	TakeSSOSignIn(ctx context.Context, stateHash []byte) (domain.SSOAttempt, error)
	// SSOUser finds, links or creates the user for verified claims (domain.MatchSSOUser), in one transaction.
	SSOUser(ctx context.Context, c domain.SSOClaims) (domain.User, error)
}

// IdentityProvider is the Organization's OIDC identity provider (implemented by adapters/oidc).
type IdentityProvider interface {
	// AuthCodeURL is where the browser signs in: Authorization Code flow with PKCE (S256), state and nonce.
	AuthCodeURL(ctx context.Context, state, nonce, codeVerifier string) (string, error)
	// Exchange trades the code for an ID token and returns its claims after checking signature, issuer,
	// audience, expiry and nonce.
	Exchange(ctx context.Context, code, codeVerifier, nonce string) (domain.SSOClaims, error)
}

// StartedSSO is where to send the browser, and the binding token for its cookie (a secret).
type StartedSSO struct {
	RedirectURL  string
	BrowserToken string
	ExpiresAt    time.Time
}

// StartSSO begins an SSO sign-in (ADR-0010).
type StartSSO struct {
	Store SSOStore
	IDP   IdentityProvider
	Now   Clock
}

// Handle stores the sign-in in progress and returns the identity provider's URL. returnURL is kept only
// when it is a path in IntelCron (domain.SafeReturnPath).
func (c StartSSO) Handle(ctx context.Context, returnURL string) (StartedSSO, error) {
	state, stateHash := domain.NewToken()
	browser, browserHash := domain.NewToken()
	nonce, _ := domain.NewToken()
	verifier, _ := domain.NewToken() // 43 URL-safe characters: a valid PKCE code verifier (RFC 7636)
	expires := c.Now().Add(domain.SSOSignInLifetime)
	redirect, err := c.IDP.AuthCodeURL(ctx, state, nonce, verifier)
	if err != nil {
		return StartedSSO{}, fmt.Errorf("%w: %w", domain.ErrSSOFailed, err)
	}
	err = c.Store.CreateSSOSignIn(ctx, domain.SSOAttempt{
		StateHash: stateHash, BrowserHash: browserHash, Nonce: nonce, CodeVerifier: verifier,
		ReturnURL: domain.SafeReturnPath(returnURL), ExpiresAt: expires,
	})
	if err != nil {
		return StartedSSO{}, err
	}
	return StartedSSO{RedirectURL: redirect, BrowserToken: browser, ExpiresAt: expires}, nil
}

// SSOCallback is what the identity provider sends back to the callback URL.
type SSOCallback struct {
	State, Code string
	// Error is the provider's `error` parameter (e.g. access_denied when the user cancels).
	Error string
	// BrowserToken comes from the cookie StartSSO set.
	BrowserToken string
}

// CompleteSSO finishes an SSO sign-in: it checks state and browser, exchanges the code, finds or creates
// the user and starts a session.
type CompleteSSO struct {
	Store Store
	SSO   SSOStore
	IDP   IdentityProvider
	Now   Clock
	// TrustEmail treats the identity provider's email as verified, whatever its email_verified claim says
	// (INTELCRON_OIDC_TRUST_EMAIL): for a corporate identity provider where only the organization assigns
	// addresses.
	TrustEmail bool
}

// Handle returns the new session and the path to return to. Errors wrap domain.ErrSSOFailed (with the
// cause), or are domain.ErrSSOCancelled, ErrSSONoEmail, ErrSSOEmailUnverified, ErrSSOOtherIdentity or
// ErrUserDeactivated.
func (c CompleteSSO) Handle(ctx context.Context, cb SSOCallback) (SignedIn, string, error) {
	var attempt domain.SSOAttempt
	if cb.State != "" {
		a, err := c.SSO.TakeSSOSignIn(ctx, domain.HashToken(cb.State))
		switch {
		case errors.Is(err, domain.ErrNotFound):
			return SignedIn{}, "/", fmt.Errorf("%w: unknown, used or expired state", domain.ErrSSOFailed)
		case err != nil:
			return SignedIn{}, "/", err
		}
		attempt = a
	}
	switch {
	case cb.Error == "access_denied":
		return SignedIn{}, "/", domain.ErrSSOCancelled
	case cb.Error != "":
		code := oauthErrorCode(cb.Error)
		return SignedIn{}, "/", fmt.Errorf("%w: identity provider error %q", domain.ErrSSOFailed, code)
	case cb.State == "" || cb.Code == "":
		return SignedIn{}, "/", fmt.Errorf("%w: callback without state or code", domain.ErrSSOFailed)
	case cb.BrowserToken == "" ||
		subtle.ConstantTimeCompare(domain.HashToken(cb.BrowserToken), attempt.BrowserHash) != 1:
		// Started in another browser (or the cookie is gone): refuse, against login CSRF.
		return SignedIn{}, "/", fmt.Errorf("%w: sign-in was started in another browser", domain.ErrSSOFailed)
	}

	claims, err := c.IDP.Exchange(ctx, cb.Code, attempt.CodeVerifier, attempt.Nonce)
	if err != nil {
		return SignedIn{}, "/", fmt.Errorf("%w: %w", domain.ErrSSOFailed, err)
	}
	if c.TrustEmail {
		claims.EmailVerified = true
	}
	user, err := c.SSO.SSOUser(ctx, claims)
	if err != nil {
		return SignedIn{}, "/", err
	}
	signedIn, err := startSession(ctx, c.Store, user, c.Now())
	if err != nil {
		return SignedIn{}, "/", err
	}
	return signedIn, attempt.ReturnURL, nil
}

// maxOAuthErrorCode bounds the identity provider's error parameter in errors and logs: anyone can send the
// callback any text. OAuth error codes (RFC 6749 §4.1.2.1) are short ASCII words.
const maxOAuthErrorCode = 64

// oauthErrorCode returns the callback's error parameter cut to maxOAuthErrorCode bytes, or "invalid" when it
// is not a plausible OAuth error code (printable ASCII only).
func oauthErrorCode(code string) string {
	if len(code) > maxOAuthErrorCode {
		code = code[:maxOAuthErrorCode]
	}
	for _, r := range code {
		if r < 0x20 || r > 0x7e {
			return "invalid"
		}
	}
	return code
}
