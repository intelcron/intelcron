// Package ports holds the identity context's incoming adapters (ADR-0007, ADR-0010): its part of the generated
// OpenAPI interface (sessions, password setup, single sign-on, the current user and the Users endpoints), the
// session and SSO cookies, and the authentication middleware.
package ports

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/identity/app/query"
	"github.com/intelcron/intelcron/internal/identity/domain"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
	"github.com/intelcron/intelcron/internal/platform/logging"
)

// Log keys of this package's lines (ADR-0016: the fixed keys are in platform/logging).
const (
	keyReason     = "reason"
	keyRetryAfter = "retry_after_s"
	keyStep       = "step"
)

// Cookie names: the __Host- prefix needs Secure (HTTPS, or http://localhost in browsers). Without
// INTELCRON_SECURE_COOKIES the cookie has no prefix and no Secure flag (plain-HTTP test installs only).
const (
	SecureCookieName   = "__Host-intelcron_session"
	InsecureCookieName = "intelcron_session"
)

// HTTP implements the identity operations of gen.StrictServerInterface. Its use case fields cannot carry the
// use cases' names where those are also the generated operations' method names (CompletePasswordSetup, …).
type HTTP struct {
	SignIn              command.SignIn
	SignOut             command.SignOut
	SetPassword         command.CompletePasswordSetup
	Me                  query.Me
	AuthenticateSession query.Authenticate
	Users               query.ListUsers
	Invite              command.InviteUser
	Change              command.ChangeUser
	NewSetupLink        command.CreateSetupLink
	SecureCookies       bool
	// TrustedProxies are the reverse proxies whose X-Forwarded-For is believed (INTELCRON_TRUSTED_PROXIES).
	TrustedProxies []netip.Prefix
	// PublicURL is where users reach IntelCron (no trailing slash), for links and SSO redirects.
	PublicURL string
	// AppName is the instance's own name (INTELCRON_APP_NAME); empty: IntelCron.
	AppName string
	// SSO is single sign-on; zero value = off.
	SSO SSO
	// Log is the process logger (required): refused sign-ins, why single sign-on failed (never emails, codes
	// or tokens) and sessions whose last-seen time could not be written.
	Log *slog.Logger
}

// CookieName is the session cookie's name for this configuration.
func (h HTTP) CookieName() string {
	if h.SecureCookies {
		return SecureCookieName
	}
	return InsecureCookieName
}

func (h HTTP) sessionCookie(value string, expires time.Time) string {
	// Secure is on unless INTELCRON_SECURE_COOKIES=false (plain-HTTP test installs); HttpOnly and SameSite always.
	c := &http.Cookie{ //nolint:gosec // G124: Secure is configurable on purpose, default true
		Name: h.CookieName(), Value: value, Path: "/",
		HttpOnly: true, Secure: h.SecureCookies, SameSite: http.SameSiteLaxMode,
	}
	if value == "" {
		c.MaxAge = -1
	} else {
		c.Expires = expires.UTC()
		c.MaxAge = int(time.Until(expires).Seconds())
	}
	return c.String()
}

// CreateSession handles POST /api/v1/sessions.
func (h HTTP) CreateSession(
	ctx context.Context,
	req gen.CreateSessionRequestObject,
) (gen.CreateSessionResponseObject, error) {
	if req.Body == nil {
		return gen.CreateSession401ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusUnauthorized, domain.ErrInvalidCredentials.Error()),
			),
		}, nil
	}
	res, err := h.SignIn.Handle(ctx, req.Body.Email, req.Body.Password)
	var limited domain.RateLimitedError
	switch {
	case errors.As(err, &limited):
		secs := int(math.Ceil(limited.RetryAfter.Seconds()))
		h.Log.InfoContext(ctx, "sign-in refused", keyReason, "rate_limited", keyRetryAfter, secs)
		return gen.CreateSession429ApplicationProblemPlusJSONResponse{
			Body:    problem(http.StatusTooManyRequests, limited.Error()),
			Headers: gen.CreateSession429ResponseHeaders{RetryAfter: &secs},
		}, nil
	case errors.Is(err, domain.ErrInvalidCredentials):
		h.logRefusedSignIn(ctx, "invalid_credentials", err)
		return gen.CreateSession401ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusUnauthorized, domain.ErrInvalidCredentials.Error()),
			),
		}, nil
	case errors.Is(err, domain.ErrPasswordSignInAdmin):
		h.logRefusedSignIn(ctx, "sso_required", err)
		return gen.CreateSession403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Sign in with single sign-on. Only Admins may use a password."),
		), nil
	case err != nil:
		return nil, err
	}
	cookie := h.sessionCookie(res.SessionToken, res.ExpiresAt)
	return gen.CreateSession200JSONResponse{
		Body:    toMe(res.User),
		Headers: gen.CreateSession200ResponseHeaders{SetCookie: &cookie},
	}, nil
}

// logRefusedSignIn logs a refused sign-in at info with its reason and, when the email belongs to a user, their
// user_id (to spot attacks on one account); never the email (ADR-0016).
func (h HTTP) logRefusedSignIn(ctx context.Context, reason string, err error) {
	attrs := []slog.Attr{slog.String(keyReason, reason)}
	var refused command.RefusedSignInError
	if errors.As(err, &refused) {
		attrs = append(attrs, slog.String(logging.KeyUserID, refused.UserID))
	}
	h.Log.LogAttrs(ctx, slog.LevelInfo, "sign-in refused", attrs...)
}

// DeleteCurrentSession handles DELETE /api/v1/sessions/current.
func (h HTTP) DeleteCurrentSession(
	ctx context.Context,
	_ gen.DeleteCurrentSessionRequestObject,
) (gen.DeleteCurrentSessionResponseObject, error) {
	if err := h.SignOut.Handle(ctx); err != nil {
		return nil, err
	}
	cookie := h.sessionCookie("", time.Time{})
	return gen.DeleteCurrentSession204Response{
		Headers: gen.DeleteCurrentSession204ResponseHeaders{SetCookie: &cookie},
	}, nil
}

// GetMe handles GET /api/v1/me.
func (h HTTP) GetMe(ctx context.Context, _ gen.GetMeRequestObject) (gen.GetMeResponseObject, error) {
	u, err := h.Me.Handle(ctx)
	if err != nil {
		return nil, err
	}
	return gen.GetMe200JSONResponse(toMe(u)), nil
}

// CompletePasswordSetup handles POST /api/v1/password-setup.
func (h HTTP) CompletePasswordSetup(
	ctx context.Context,
	req gen.CompletePasswordSetupRequestObject,
) (gen.CompletePasswordSetupResponseObject, error) {
	if req.Body == nil {
		return gen.CompletePasswordSetup410ApplicationProblemPlusJSONResponse(
			problem(http.StatusGone, domain.ErrTokenInvalid.Error()),
		), nil
	}
	err := h.SetPassword.Handle(ctx, req.Body.Token, req.Body.Password)
	if p, ok := invalidField(err); ok {
		return gen.CompletePasswordSetup400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: p,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrTokenInvalid):
		return gen.CompletePasswordSetup410ApplicationProblemPlusJSONResponse(
			problem(http.StatusGone, domain.ErrTokenInvalid.Error()),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.CompletePasswordSetup204Response{}, nil
}

func toMe(u domain.User) gen.Me {
	id, _ := uuid.Parse(u.ID) // ids come from PostgreSQL uuid columns, so they always parse
	return gen.Me{ID: id, Email: openapi_types.Email(u.Email), DisplayName: u.DisplayName, Role: gen.Role(u.Role)}
}

func problem(status int, detail string) gen.Problem {
	return gen.Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: &detail}
}
