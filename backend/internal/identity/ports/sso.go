package ports

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/identity/domain"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
	"github.com/intelcron/intelcron/internal/platform/logging"
)

// Cookie that ties an SSO sign-in to the browser that started it (login CSRF protection).
const (
	SecureSSOCookieName   = "__Host-intelcron_sso"
	InsecureSSOCookieName = "intelcron_sso"
)

// SSO configures single sign-on in the HTTP port; the zero value means SSO is off.
type SSO struct {
	Enabled bool
	// Name is shown on the sign-in button.
	Name     string
	Start    command.StartSSO
	Complete command.CompleteSSO
}

type ssoCookieKey struct{}

func (h HTTP) ssoCookieName() string {
	if h.SecureCookies {
		return SecureSSOCookieName
	}
	return InsecureSSOCookieName
}

// GetAuthConfig handles GET /api/v1/auth-config.
func (h HTTP) GetAuthConfig(context.Context, gen.GetAuthConfigRequestObject) (gen.GetAuthConfigResponseObject, error) {
	res := gen.GetAuthConfig200JSONResponse{PasswordSignIn: gen.AuthConfigPasswordSignInEveryone}
	if h.SignIn.AdminsOnly {
		res.PasswordSignIn = gen.AuthConfigPasswordSignInAdmins
	}
	if h.AppName != "" {
		res.AppName = &h.AppName
	}
	if h.SSO.Enabled {
		res.Sso = &struct {
			Name string `json:"name"`
		}{Name: h.SSO.Name}
	}
	return res, nil
}

// StartSsoSignIn handles GET /api/v1/sessions/oidc: a browser navigation to the identity provider.
func (h HTTP) StartSsoSignIn(
	ctx context.Context,
	req gen.StartSsoSignInRequestObject,
) (gen.StartSsoSignInResponseObject, error) {
	if !h.SSO.Enabled {
		return gen.StartSsoSignIn404ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusNotFound, "Single sign-on is not configured."),
			),
		}, nil
	}
	var returnURL string
	if req.Params.ReturnURL != nil {
		returnURL = *req.Params.ReturnURL
	}
	started, err := h.SSO.Start.Handle(ctx, returnURL)
	if err != nil {
		h.logSSOError(ctx, "start", err)
		location := h.signInError(err)
		return gen.StartSsoSignIn302Response{Headers: gen.StartSsoSignIn302ResponseHeaders{Location: &location}}, nil
	}
	cookie := h.ssoCookie(started.BrowserToken, started.ExpiresAt)
	return gen.StartSsoSignIn302Response{
		Headers: gen.StartSsoSignIn302ResponseHeaders{Location: &started.RedirectURL, SetCookie: &cookie},
	}, nil
}

// CompleteSsoSignIn handles GET /api/v1/sessions/oidc/callback: the identity provider's redirect.
func (h HTTP) CompleteSsoSignIn(
	ctx context.Context,
	req gen.CompleteSsoSignInRequestObject,
) (gen.CompleteSsoSignInResponseObject, error) {
	if !h.SSO.Enabled {
		location := h.signInError(domain.ErrSSOFailed)
		return gen.CompleteSsoSignIn302Response{
			Headers: gen.CompleteSsoSignIn302ResponseHeaders{Location: &location},
		}, nil
	}
	cb := command.SSOCallback{BrowserToken: ssoCookieFrom(ctx)}
	if p := req.Params; p.State != nil {
		cb.State = *p.State
	}
	if p := req.Params; p.Code != nil {
		cb.Code = *p.Code
	}
	if p := req.Params; p.Error != nil {
		cb.Error = *p.Error
	}
	res, returnPath, err := h.SSO.Complete.Handle(ctx, cb)
	if err != nil {
		h.logSSOError(ctx, "callback", err)
		location := h.signInError(err)
		return gen.CompleteSsoSignIn302Response{
			Headers: gen.CompleteSsoSignIn302ResponseHeaders{Location: &location},
		}, nil
	}
	location := h.PublicURL + domain.SafeReturnPath(returnPath)
	// The SSO cookie stays until it expires (SSOSignInLifetime): its sign-in is already used up, and the spec
	// has one Set-Cookie header here.
	cookie := h.sessionCookie(res.SessionToken, res.ExpiresAt)
	return gen.CompleteSsoSignIn302Response{
		Headers: gen.CompleteSsoSignIn302ResponseHeaders{Location: &location, SetCookie: &cookie},
	}, nil
}

// signInError is the sign-in page with a short error code the page explains.
func (h HTTP) signInError(err error) string {
	code := "failed"
	switch {
	case errors.Is(err, domain.ErrSSOCancelled):
		code = "cancelled"
	case errors.Is(err, domain.ErrSSONoEmail):
		code = "no-email"
	case errors.Is(err, domain.ErrSSOEmailUnverified):
		code = "email-unverified"
	case errors.Is(err, domain.ErrSSOOtherIdentity):
		code = "other-identity"
	case errors.Is(err, domain.ErrUserDeactivated):
		code = "deactivated"
	}
	return h.PublicURL + "/sign-in?ssoError=" + url.QueryEscape(code)
}

// logSSOError logs why SSO failed (the cause never holds codes or tokens); expected outcomes at info.
func (h HTTP) logSSOError(ctx context.Context, step string, err error) {
	switch {
	case errors.Is(err, domain.ErrSSOCancelled),
		errors.Is(err, domain.ErrUserDeactivated),
		errors.Is(err, domain.ErrSSONoEmail),
		errors.Is(err, domain.ErrSSOEmailUnverified),
		errors.Is(err, domain.ErrSSOOtherIdentity):
		h.Log.InfoContext(ctx, "single sign-on refused", keyStep, step, logging.KeyError, err)
	case errors.Is(err, domain.ErrSSOFailed):
		h.Log.WarnContext(ctx, "single sign-on failed", keyStep, step, logging.KeyError, err)
	default:
		h.Log.ErrorContext(ctx, "single sign-on failed", keyStep, step, logging.KeyError, err)
	}
}

func (h HTTP) ssoCookie(value string, expires time.Time) string {
	c := &http.Cookie{ //nolint:gosec // G124: Secure is configurable on purpose, default true
		Name: h.ssoCookieName(), Value: value, Path: "/",
		HttpOnly: true, Secure: h.SecureCookies, SameSite: http.SameSiteLaxMode,
		Expires: expires.UTC(), MaxAge: int(time.Until(expires).Seconds()),
	}
	return c.String()
}

func withSSOCookie(ctx context.Context, value string) context.Context {
	return context.WithValue(ctx, ssoCookieKey{}, value)
}

func ssoCookieFrom(ctx context.Context) string {
	v, _ := ctx.Value(ssoCookieKey{}).(string)
	return v
}
