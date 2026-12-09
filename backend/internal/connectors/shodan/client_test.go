package shodan

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/collection/domain"
)

const testKey = "shodan-test-key-1234"

func TestCheckKey(t *testing.T) {
	status := http.StatusOK
	body := `{"plan":"dev","query_credits":85,"usage_limits":{"query_credits":100,"scan_credits":100}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api-info" || r.URL.Query().Get("key") != testKey {
			t.Errorf("request %s %s", r.URL.Path, r.URL.RawQuery)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	c := newClient(srv.URL, nil)

	check, err := c.CheckKey(t.Context(), testKey)
	if err != nil || !check.Valid || check.Plan != "dev" || check.Quota == nil || check.Quota.Used != 15 ||
		check.Quota.Limit != 100 {
		t.Fatalf("valid key: %+v %v", check, err)
	}

	// As a corporate plan answers (2026-12-09): a limit of -1, and searches leave query_credits as it is.
	body = `{"plan":"corp","query_credits":100000,"usage_limits":{"query_credits":-1}}`
	if check, _ = c.CheckKey(t.Context(), testKey); !check.Valid || check.Quota != nil || !check.Unlimited {
		t.Errorf("unlimited plan: no quota, unlimited: %+v", check)
	}

	status, body = http.StatusUnauthorized, `{"error":"Invalid API key"}`
	if check, err = c.CheckKey(t.Context(), testKey); err != nil || check.Valid || check.Detail == "" {
		t.Errorf("rejected key: %+v %v", check, err)
	}

	for _, s := range []int{http.StatusTooManyRequests, http.StatusInternalServerError} {
		status = s
		_, err = c.CheckKey(t.Context(), testKey)
		if !errors.Is(err, domain.ErrPlatformUnreachable) || strings.Contains(err.Error(), testKey) {
			t.Errorf("HTTP %d: %v", s, err)
		}
	}

	status, body = http.StatusOK, `not json`
	if _, err = c.CheckKey(t.Context(), testKey); !errors.Is(err, domain.ErrPlatformUnreachable) {
		t.Errorf("bad body: %v", err)
	}
}

// Network errors from net/http include the URL, which holds the key; the client must not pass them on.
func TestCheckKeyNeverLeaksTheKey(t *testing.T) {
	slow := httptest.NewServer(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }),
	)
	defer slow.Close()
	c := newClient(slow.URL, nil)
	c.httpClient.Timeout = 20 * time.Millisecond
	_, err := c.CheckKey(
		t.Context(),
		testKey,
	)
	if !errors.Is(err, domain.ErrPlatformUnreachable) || strings.Contains(err.Error(), testKey) ||
		!strings.Contains(err.Error(), "in time") {
		t.Errorf("timeout: %v", err)
	}
	closed := newClient("http://127.0.0.1:1", nil)
	_, err = closed.CheckKey(
		t.Context(),
		testKey,
	)
	if !errors.Is(err, domain.ErrPlatformUnreachable) ||
		strings.Contains(err.Error(), testKey) {
		t.Errorf("connection refused: %v", err)
	}
}

func TestCheckKeyCanceledStaysCanceled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, err := newClient(srv.URL, nil).CheckKey(ctx, testKey); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled key check: %v", err)
	}
}
