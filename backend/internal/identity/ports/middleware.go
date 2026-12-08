package ports

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/intelcron/intelcron/internal/identity/app/query"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
	"github.com/intelcron/intelcron/internal/platform/logging"
)

// SessionMiddleware is HTTP middleware for API operations: it puts the client address and session cookie in
// the context (auth.Request) and, for a valid session, the signed-in user (auth.Principal; its user_id and org_id
// also go on the request's log lines, ADR-0016). It never rejects a request; RequireSession does that per
// operation. When the session cannot be checked, the error goes in auth.Request.SessionErr for RequireSession,
// so it is logged once, as a failed operation.
func (h HTTP) SessionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := auth.Request{ClientIP: h.clientIP(r)}
		if c, err := r.Cookie(h.CookieName()); err == nil {
			req.SessionToken = c.Value
		}
		ctx := r.Context()
		if c, err := r.Cookie(h.ssoCookieName()); err == nil {
			ctx = withSSOCookie(ctx, c.Value)
		}
		if req.SessionToken != "" {
			p, err := h.AuthenticateSession.Handle(auth.WithRequest(ctx, req), req.SessionToken)
			switch {
			case err == nil:
				ctx = withPrincipal(ctx, p)
			case errors.Is(err, query.ErrSessionNotTouched):
				ctx = withPrincipal(ctx, p)
				h.Log.WarnContext(ctx, "session last-seen time not written", logging.KeyError, err)
			case !errors.Is(err, auth.ErrUnauthenticated):
				req.SessionErr = fmt.Errorf("check session: %w", err)
			}
		}
		next.ServeHTTP(w, r.WithContext(auth.WithRequest(ctx, req)))
	})
}

// withPrincipal puts the signed-in user in ctx and its ids on the request's log lines.
func withPrincipal(ctx context.Context, p auth.Principal) context.Context {
	ctx = auth.WithPrincipal(ctx, p)
	logging.Annotate(ctx, slog.String(logging.KeyUserID, p.UserID), slog.String(logging.KeyOrgID, p.OrgID))
	return ctx
}

// RequireSession is strict middleware: every operation except the public ones needs a signed-in user
// (the spec's root `security: [session]`; public operations declare `security: []`). When the session could
// not be checked, it returns that error instead of auth.ErrUnauthenticated.
func RequireSession(public map[string]bool) gen.StrictMiddlewareFunc {
	return func(f gen.StrictHandlerFunc, operationID string) gen.StrictHandlerFunc {
		if public[operationID] {
			return f
		}
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			if _, err := auth.Require(ctx); err != nil {
				if sessionErr := auth.RequestFrom(ctx).SessionErr; sessionErr != nil {
					return nil, sessionErr
				}
				return nil, err
			}
			return f(ctx, w, r, request)
		}
	}
}

// clientIP is the address the sign-in rate limit counts (ADR-0010): the TCP peer, or, when the peer is one of
// TrustedProxies, the nearest address in X-Forwarded-For that is not a trusted proxy. The header is read from
// the right: a client can put anything at its left end, only the entries our proxies appended are trusted.
func (h HTTP) clientIP(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return netip.IPv6Unspecified()
	}
	client := peer.Unmap()
	if !h.trusted(client) {
		return client
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return client // a malformed entry: the last trusted hop is all we know
		}
		client = hop.Unmap()
		if !h.trusted(client) {
			return client
		}
	}
	return client
}

func (h HTTP) trusted(a netip.Addr) bool {
	for _, p := range h.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
