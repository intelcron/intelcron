package httpserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/intelcron/intelcron/internal/platform/logging"
)

// RequestIDHeader carries a request's id: taken from a reverse proxy when well-formed, else generated, and always
// returned, so a user can quote it when reporting a problem (ADR-0016).
const RequestIDHeader = "X-Request-Id"

// maxRequestIDLen bounds an id taken from a client or proxy.
const maxRequestIDLen = 64

// withLogging wraps h in the request id, access log and panic recovery middleware (ADR-0016), outermost first:
// recovery sits inside the access log, so a panic shows there as a 500.
func withLogging(h http.Handler, log *slog.Logger) http.Handler {
	return requestID(accessLog(recoverPanics(h, log), log))
}

// requestID gives every request an id (see RequestIDHeader) and a logging scope that carries it, so every line
// logged while handling the request has its request_id.
func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(RequestIDHeader)
		if !validRequestID(id) {
			id = newRequestID()
		}
		w.Header().Set(RequestIDHeader, id)
		ctx := logging.Scope(r.Context())
		logging.Annotate(ctx, slog.String(logging.KeyRequestID, id))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// validRequestID reports whether an incoming id is safe to log and echo: 1 to 64 letters, digits, '.', '_' or '-'.
func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLen {
		return false
	}
	for _, c := range id {
		if !isRequestIDChar(c) {
			return false
		}
	}
	return true
}

func isRequestIDChar(c rune) bool {
	isLetter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	isDigit := c >= '0' && c <= '9'
	return isLetter || isDigit || c == '.' || c == '_' || c == '-'
}

// newRequestID returns a UUIDv7. uuid.NewV7 fails only when crypto/rand does, which it never does since Go 1.24.
func newRequestID() string {
	return uuid.Must(uuid.NewV7()).String()
}

// recoverPanics turns a panic in a handler into an error line with its stack trace and a 500 problem. When the
// handler had already started its response, a 500 can no longer be sent: the panic becomes http.ErrAbortHandler, so
// net/http drops the connection and the client never takes a cut-off body for a complete one. http.ErrAbortHandler
// itself passes through, as net/http uses it to abort a response on purpose.
func recoverPanics(next http.Handler, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := asRecorder(w)
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v)
			}
			log.ErrorContext(r.Context(), "http handler panicked",
				slog.String(logging.KeyMethod, r.Method),
				slog.String(logging.KeyPath, r.URL.Path),
				slog.String(logging.KeyError, fmt.Sprint(v)),
				slog.String(logging.KeyStack, string(debug.Stack())),
			)
			if rec.wroteHeader {
				rec.aborted = true
				panic(http.ErrAbortHandler)
			}
			writeProblem(rec, http.StatusInternalServerError)
		}()
		next.ServeHTTP(rec, r)
	})
}

// accessLog writes one line per request once it is handled: method, route pattern, path (never the query
// string, which may hold search terms), status, bytes and duration. API requests log at info (warn for a 5xx or an
// aborted response); health probes and UI files at debug, also when they fail, so they do not flood the log (a failing
// readiness check logs its own reason).
func accessLog(next http.Handler, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := asRecorder(w)
		defer func() {
			status := rec.status
			if !rec.wroteHeader {
				status = http.StatusOK // net/http's answer for a handler that wrote nothing
			}
			level := slog.LevelDebug
			if strings.HasPrefix(r.URL.Path, "/api/") {
				level = slog.LevelInfo
				if status >= http.StatusInternalServerError || rec.aborted {
					level = slog.LevelWarn
				}
			}
			attrs := []slog.Attr{
				slog.String(logging.KeyMethod, r.Method),
				slog.String(logging.KeyRoute, r.Pattern),
				slog.String(logging.KeyPath, r.URL.Path),
				slog.Int(logging.KeyStatus, status),
				slog.Int64(logging.KeyBytes, rec.bytes),
				slog.Int64(logging.KeyDurationMS, time.Since(start).Milliseconds()),
			}
			if rec.aborted {
				attrs = append(attrs, slog.Bool("aborted", true))
			}
			// r.Pattern is set by the ServeMux on this same request; empty when nothing matched.
			log.LogAttrs(r.Context(), level, "http request", attrs...)
		}()
		next.ServeHTTP(rec, r)
	})
}

// recorder remembers a response's status and size for the access log. Unwrap lets http.ResponseController reach
// the underlying writer (flushing, deadlines).
type recorder struct {
	http.ResponseWriter
	status      int
	bytes       int64
	wroteHeader bool
	// aborted: a panic after the response had started; the connection was dropped.
	aborted bool
}

// asRecorder returns w as a recorder, wrapping it unless an outer middleware already did.
func asRecorder(w http.ResponseWriter) *recorder {
	if rec, ok := w.(*recorder); ok {
		return rec
	}
	return &recorder{ResponseWriter: w}
}

func (r *recorder) WriteHeader(status int) {
	if !r.wroteHeader {
		r.status, r.wroteHeader = status, true
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(b []byte) (int, error) {
	if !r.wroteHeader {
		r.status, r.wroteHeader = http.StatusOK, true
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// writeProblem writes an RFC 9457 problem without detail (ADR-0009), like httpapi.WriteProblem, which this package
// cannot use without depending on the generated API.
func writeProblem(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	// The header is sent: a failed write means the client went away, and there is nothing left to do.
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "about:blank", "title": http.StatusText(status), "status": status,
	})
}
