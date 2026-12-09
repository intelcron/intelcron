// Package httpx is the HTTP plumbing every Connector package shares (ADR-0015): the HTTP client with its timeout and
// debug line per call (ADR-0016), how transport failures and Retry-After headers become collection's platform
// errors, and bounded reading of answers. It holds no platform code: each Connector package keeps its own requests,
// status mapping and Result formats.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/platform/logging"
)

// Timeouts for one platform call: a search may take up to 30 seconds (ADR-0009, Test search), a key check 10. Each
// call sets its own with context.WithTimeout; the HTTP client's SearchTimeout is only a backstop.
const (
	SearchTimeout   = 30 * time.Second
	KeyCheckTimeout = 10 * time.Second
)

// Bounds on answers other than search pages (each Connector bounds its own pages).
const (
	MaxKeyCheckBytes = 1 << 20
	MaxErrorBytes    = 64 << 10
)

// MaxSamples is how many Results of a page get a sample line in a Test search.
const MaxSamples = 10

// ErrTooLarge reports that an answer is larger than its bound.
var ErrTooLarge = errors.New("answer too large")

// NewClient returns the HTTP client for one Connector: SearchTimeout as a backstop, and a debug line per call to log
// (nil: none), with connector as its connector field.
func NewClient(log *slog.Logger, connector domain.ConnectorID) *http.Client {
	transport := http.DefaultTransport
	if log != nil {
		transport = loggedTransport{next: transport, log: log, connector: string(connector)}
	}
	return &http.Client{Timeout: SearchTimeout, Transport: transport}
}

// logPathKey is the context key of WithLogPath.
type logPathKey struct{}

// WithLogPath returns ctx with path as the path the debug line of a platform call shows instead of the request's, for
// a path that holds the API key (VirusTotal's /users/{key}/…).
func WithLogPath(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, logPathKey{}, path)
}

// loggedTransport logs one debug line per platform call (ADR-0016): method, host, path (WithLogPath's when set),
// status and duration, with the fields of the request's context (query_id, run_id, …). Never the query string, which
// holds search terms and, for Shodan, the API key; never headers or bodies.
type loggedTransport struct {
	next      http.RoundTripper
	log       *slog.Logger
	connector string
}

// RoundTrip implements http.RoundTripper.
func (t loggedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	if !t.log.Enabled(ctx, slog.LevelDebug) {
		return t.next.RoundTrip(req) //nolint:wrapcheck // a transport passes errors on as they are
	}
	start := time.Now()
	resp, err := t.next.RoundTrip(req)
	path := req.URL.Path
	if p, ok := ctx.Value(logPathKey{}).(string); ok {
		path = p
	}
	attrs := []slog.Attr{
		slog.String(logging.KeyConnector, t.connector),
		slog.String(logging.KeyMethod, req.Method),
		slog.String("host", req.URL.Host),
		slog.String(logging.KeyPath, path),
		slog.Int64(logging.KeyDurationMS, time.Since(start).Milliseconds()),
	}
	if err != nil {
		// err may hold the URL (with the key, for Shodan): log only what kind of failure it was.
		attrs = append(attrs, slog.String(logging.KeyError, failureKind(err)))
	} else {
		attrs = append(attrs, slog.Int(logging.KeyStatus, resp.StatusCode))
	}
	t.log.LogAttrs(ctx, slog.LevelDebug, "platform call", attrs...)
	return resp, err //nolint:wrapcheck // a transport passes errors on as they are
}

// failureKind names a transport failure without its text.
func failureKind(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case isTimeout(err):
		return "timeout"
	}
	return "unreachable"
}

func isTimeout(err error) bool {
	var timeout interface{ Timeout() bool }
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout())
}

// TransportError turns a failure to send a request or read its answer into collection's errors: context.Canceled
// when the caller gave up, domain.ErrPlatformTimeout on a timeout, else domain.ErrPlatformUnreachable naming the
// platform. ErrTooLarge becomes "answer too large". The original error is dropped on purpose: net/http's errors hold
// the request URL, which may hold the API key or the search terms.
func TransportError(err error, platform string) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case isTimeout(err):
		return domain.ErrPlatformTimeout
	case errors.Is(err, ErrTooLarge):
		return fmt.Errorf("%w: %s's answer is too large", domain.ErrPlatformUnreachable, platform)
	}
	return fmt.Errorf("%w: could not reach %s", domain.ErrPlatformUnreachable, platform)
}

// AnswerError classifies a failure while decoding an answer's JSON: an answer that is not the JSON expected (broken,
// cut off, wrong types) is "unexpected answer from platform"; a failure to read it (timeout, cancel, too large, a
// dropped connection) is what TransportError says.
func AnswerError(err error, platform string) error {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	if errors.As(err, &syntax) || errors.As(err, &typ) || errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: unexpected answer from %s", domain.ErrPlatformUnreachable, platform)
	}
	return TransportError(err, platform)
}

// RetryAfter reads how long a platform asks to wait from the first of headers that holds a positive number of
// seconds; 0 when none does (missing, not a number, or not positive: retry as usual).
func RetryAfter(h http.Header, headers ...string) time.Duration {
	for _, name := range headers {
		if secs, err := strconv.Atoi(strings.TrimSpace(h.Get(name))); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return 0
}

// LimitReader returns r bounded to limit bytes: reading past the bound fails with ErrTooLarge instead of ending the
// answer early, so a cut-off page is never taken for a broken or complete one.
func LimitReader(r io.Reader, limit int64) io.Reader {
	return &limitReader{r: r, left: limit}
}

type limitReader struct {
	r    io.Reader
	left int64
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.left < 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) > l.left+1 {
		p = p[:l.left+1] // one byte past the bound shows whether there is more
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	if l.left < 0 {
		return n - 1, ErrTooLarge
	}
	return n, err //nolint:wrapcheck // a reader passes io.EOF and read errors on as they are
}

// ReadAll reads r up to limit bytes, failing with ErrTooLarge past it.
func ReadAll(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(LimitReader(r, limit))
	if err != nil {
		return nil, fmt.Errorf("read answer: %w", err)
	}
	return b, nil
}

// Thousands formats n with commas: 12500 → "12,500".
func Thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}
