// Package logging builds the process logger (log/slog, ADR-0016): JSON or text on stdout, with the fields of the
// request or job a line belongs to added from its context. Attributes whose key looks like a secret are redacted,
// as a safety net: code must still never log secrets (ADR-0010).
package logging

import (
	"context"
	"io"
	"log/slog"
	"strings"
)

// redacted replaces the value of attributes with a secret-looking key.
const redacted = "[REDACTED]"

// Keys of the fields every package uses for the same thing (ADR-0016), so logs can be searched across the backend.
const (
	KeyRequestID  = "request_id"
	KeyUserID     = "user_id"
	KeyOrgID      = "org_id"
	KeyOperation  = "operation"
	KeyQueryID    = "query_id"
	KeyRunID      = "run_id"
	KeyViewID     = "view_id"
	KeyConnector  = "connector"
	KeyJobKind    = "job_kind"
	KeyJobID      = "job_id"
	KeyAttempt    = "attempt"
	KeyError      = "error"
	KeyStatus     = "status"
	KeyMethod     = "method"
	KeyRoute      = "route"
	KeyPath       = "path"
	KeyDurationMS = "duration_ms"
	// KeyStack holds a panic's stack trace.
	KeyStack = "stack"
	// KeyMaxAttempts is how many attempts a job gets.
	KeyMaxAttempts = "max_attempts"
	// KeyBytes is the size of a response body.
	KeyBytes = "bytes"
)

var secretKeyParts = []string{"password", "secret", "token", "apikey", "api_key", "authorization", "cookie", "session"}

// New returns a JSON (format "json") or text logger writing to w at the given level. Its lines get the fields
// that With and Annotate put in the context of a *Context call (InfoContext, ErrorContext, …). On a logger made
// with WithGroup those fields land inside the group, so log tools no longer find them under their fixed keys: give
// grouped detail its own attribute (slog.Group) instead of grouping the logger.
func New(w io.Writer, level slog.Level, format string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: redact}
	var h slog.Handler = slog.NewJSONHandler(w, opts)
	if format == "text" {
		h = slog.NewTextHandler(w, opts)
	}
	return slog.New(contextHandler{h})
}

func redact(_ []string, a slog.Attr) slog.Attr {
	if isSecretKey(a.Key) {
		return slog.String(a.Key, redacted)
	}
	return a
}

// isSecretKey reports whether an attribute key looks like it holds a secret.
func isSecretKey(key string) bool {
	k := strings.ToLower(strings.ReplaceAll(key, "-", "_"))
	for _, part := range secretKeyParts {
		if strings.Contains(k, part) {
			return true
		}
	}
	return false
}

// AtLeast returns log with its lines below min dropped, for a library that logs more than the process needs.
func AtLeast(log *slog.Logger, minLevel slog.Level) *slog.Logger {
	return slog.New(minLevelHandler{Handler: log.Handler(), min: minLevel})
}

type minLevelHandler struct {
	slog.Handler
	min slog.Level
}

func (h minLevelHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= h.min && h.Handler.Enabled(ctx, l)
}

func (h minLevelHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return minLevelHandler{Handler: h.Handler.WithAttrs(attrs), min: h.min}
}

func (h minLevelHandler) WithGroup(name string) slog.Handler {
	return minLevelHandler{Handler: h.Handler.WithGroup(name), min: h.min}
}
