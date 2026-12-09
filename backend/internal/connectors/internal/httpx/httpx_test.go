package httpx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/platform/logging"
)

func TestLimitReader(t *testing.T) {
	for _, c := range []struct {
		name    string
		body    string
		limit   int64
		want    string
		tooLarg bool
	}{
		{"under the bound", "abc", 4, "abc", false},
		{"exactly the bound", "abcd", 4, "abcd", false},
		{"one byte over", "abcde", 4, "", true},
		{"far over", strings.Repeat("x", 10_000), 100, "", true},
	} {
		got, err := ReadAll(strings.NewReader(c.body), c.limit)
		if c.tooLarg != errors.Is(err, ErrTooLarge) || (!c.tooLarg && string(got) != c.want) {
			t.Errorf("%s: %q, %v", c.name, got, err)
		}
	}
	// Small reads still see the bound.
	r := LimitReader(strings.NewReader("abcdef"), 3)
	buf := make([]byte, 1)
	var got []byte
	var err error
	for err == nil {
		var n int
		n, err = r.Read(buf)
		got = append(got, buf[:n]...)
	}
	if !errors.Is(err, ErrTooLarge) || string(got) != "abc" {
		t.Errorf("byte by byte: %q, %v", got, err)
	}
}

func TestTransportError(t *testing.T) {
	deadline, cancel := context.WithTimeout(t.Context(), time.Nanosecond)
	defer cancel()
	<-deadline.Done()
	for _, c := range []struct {
		name string
		err  error
		want error
		text string
	}{
		{"canceled", context.Canceled, context.Canceled, ""},
		{"deadline", deadline.Err(), domain.ErrPlatformTimeout, ""},
		{"client timeout", timeoutError{}, domain.ErrPlatformTimeout, ""},
		{"too large", ErrTooLarge, domain.ErrPlatformUnreachable, "Shodan's answer is too large"},
		{"refused", errors.New(`Get "https://api.shodan.io/?key=secret": refused`), domain.ErrPlatformUnreachable,
			"could not reach Shodan"},
	} {
		got := TransportError(c.err, "Shodan")
		if !errors.Is(got, c.want) || !strings.Contains(got.Error(), c.text) ||
			strings.Contains(got.Error(), "secret") {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

type timeoutError struct{}

func (timeoutError) Error() string { return "i/o timeout" }
func (timeoutError) Timeout() bool { return true }

func TestRetryAfter(t *testing.T) {
	h := http.Header{}
	h.Set("Retry-After", "-3")
	h.Set("X-Rate-Limit-Reset-After", " 7 ")
	if got := RetryAfter(h, "Retry-After", "X-Rate-Limit-Reset-After"); got != 7*time.Second {
		t.Errorf("a negative Retry-After falls through to the next header: %v", got)
	}
	if got := RetryAfter(http.Header{"Retry-After": {"soon"}}, "Retry-After"); got != 0 {
		t.Errorf("not a number: %v", got)
	}
}

func TestClientLogsEachCallWithoutTheQueryString(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	defer srv.Close()
	var buf bytes.Buffer
	c := NewClient(logging.New(&buf, slog.LevelDebug, "json"), domain.Shodan)
	ctx := logging.With(t.Context(), slog.String(logging.KeyRunID, "r-1"))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/shodan/host/search?key=secret&query=x", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	line := buf.String()
	for _, want := range []string{`"msg":"platform call"`, `"connector":"shodan"`, `"path":"/shodan/host/search"`,
		`"status":418`, `"run_id":"r-1"`} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %s in %s", want, line)
		}
	}
	if strings.Contains(line, "secret") || strings.Contains(line, "query=") {
		t.Errorf("the query string was logged: %s", line)
	}

	// At info, nothing is logged.
	buf.Reset()
	c = NewClient(logging.New(&buf, slog.LevelInfo, "json"), domain.Shodan)
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	if resp, err := c.Do(req); err == nil {
		_ = resp.Body.Close()
	}
	if buf.Len() != 0 {
		t.Errorf("logged at info: %s", &buf)
	}
}

func TestClientLogsWithLogPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	var buf bytes.Buffer
	c := NewClient(logging.New(&buf, slog.LevelDebug, "json"), domain.VirusTotal)
	ctx := WithLogPath(t.Context(), "/users/{key}/overall_quotas")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/users/secret-key/overall_quotas", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if line := buf.String(); strings.Contains(line, "secret-key") ||
		!strings.Contains(line, `"path":"/users/{key}/overall_quotas"`) {
		t.Errorf("logged path: %s", line)
	}
}

func TestThousands(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 12500: "12,500", -1234567: "-1,234,567"} {
		if got := Thousands(n); got != want {
			t.Errorf("Thousands(%d) = %q, want %q", n, got, want)
		}
	}
}
