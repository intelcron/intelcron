package command_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

type fakeLimiter struct{ waits, throttled, ok int }

func (l *fakeLimiter) Wait(context.Context, domain.ConnectorID, time.Duration) error {
	l.waits++
	return nil
}

func (l *fakeLimiter) Throttled(context.Context, domain.ConnectorID, time.Duration) error {
	l.throttled++
	return nil
}

func (l *fakeLimiter) Succeeded(context.Context, domain.ConnectorID) error {
	l.ok++
	return nil
}

type fakeSearcher struct {
	err   error
	calls int
}

func (s *fakeSearcher) Search(context.Context, string, string, string) (domain.SearchPage, error) {
	s.calls++
	if s.err != nil {
		return domain.SearchPage{}, s.err
	}
	return domain.SearchPage{Total: 1234, Schema: "shodan.host-search.v1", Results: [][]byte{[]byte(`{}`)},
		Samples: []domain.ResultSample{{Indicator: "198.51.100.7", Context: "443/tcp"}}}, nil
}

// creditsChecker reports one more credit used on each call.
type creditsChecker struct{ used int }

func (c *creditsChecker) CheckKey(context.Context, string) (domain.KeyCheck, error) {
	c.used++
	return domain.KeyCheck{Valid: true, Quota: &domain.QuotaUsage{Used: c.used, Limit: 100}}, nil
}

type fakeObservables struct{}

func (fakeObservables) CountObservables(schema string, results [][]byte) (map[string]int, error) {
	if schema != "shodan.host-search.v1" || len(results) != 1 {
		return nil, errors.New("unexpected input")
	}
	return map[string]int{"ip": 1, "port": 1}, nil
}

type claims map[string]bool

func (c claims) ClaimTestSearch(_ context.Context, _, user, key string) (bool, error) {
	if c[user+"|"+key] {
		return false, nil
	}
	c[user+"|"+key] = true
	return true, nil
}

// usage records which Organization used which Connector (MarkConnectorUsed).
type usage []string

func (u *usage) MarkConnectorUsed(_ context.Context, orgID string, connector domain.ConnectorID, _ time.Time) error {
	*u = append(*u, orgID+"|"+string(connector))
	return nil
}

func newTestSearch(s *fakeSearcher, l *fakeLimiter) command.TestSearch {
	return command.TestSearch{
		Store: claims{},
		Usage: &usage{},
		Keys: query.ResolveAPIKey{
			Store: newStore(),
			Env:   func(k string) string { return map[string]string{"SHODAN_API_KEY": "env-key-1234"}[k] },
		},
		Limiter:     l,
		Searchers:   map[domain.ConnectorID]command.Searcher{domain.Shodan: s},
		Checkers:    map[domain.ConnectorID]query.KeyChecker{domain.Shodan: &creditsChecker{}},
		Observables: fakeObservables{},
		Now:         time.Now,
	}
}

func TestTestSearch(t *testing.T) {
	s, l := &fakeSearcher{}, &fakeLimiter{}
	ts := newTestSearch(s, l)
	ana := as(auth.RoleAnalyst, "ana")

	res, err := ts.Handle(ana, domain.Shodan, `  http.title:"Danfoss"  `, "req-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1234 || res.QuotaUsed == nil || *res.QuotaUsed != 1 || res.QuotaEstimate != 1 ||
		res.ObservableCounts["ip"] != 1 ||
		len(res.Samples) != 1 ||
		res.KeyUse != query.UseEnv {
		t.Errorf("result %+v", res)
	}
	if used := *ts.Usage.(*usage); len(used) != 1 || used[0] != "org|shodan" {
		t.Errorf("a Test search marks its Connector as used: %v", used)
	}
	if l.waits != 3 || l.ok != 1 {
		t.Errorf(
			"every platform call goes through the rate limit (credits, search, credits): waits=%d ok=%d",
			l.waits,
			l.ok,
		)
	}

	if _, err = ts.Handle(ana, domain.Shodan, "port:22", "req-1"); !errors.Is(err, domain.ErrDuplicateRequest) ||
		s.calls != 1 {
		t.Errorf("same Idempotency-Key: %v (searches %d)", err, s.calls)
	}
	if _, err = ts.Handle(ana, domain.Shodan, "port:22", ""); !errors.Is(err, domain.ErrIdempotencyKey) {
		t.Errorf("no Idempotency-Key: %v", err)
	}
	var invalid domain.InvalidQueryError
	if _, err = ts.Handle(ana, domain.Shodan, "   ", "req-2"); !errors.As(err, &invalid) {
		t.Errorf("empty query: %v", err)
	}
	if _, err = ts.Handle(as(auth.RoleViewer, "vic"), domain.Shodan, "port:22", "req-3"); !errors.Is(
		err,
		auth.ErrForbidden,
	) {
		t.Errorf("Viewer: %v", err)
	}
	if _, err = ts.Handle(ana, domain.Censys, "port:22", "req-4"); !errors.Is(err, domain.ErrSearchNotSupported) {
		t.Errorf("Censys: %v", err)
	}

	s.err = domain.PlatformThrottledError{RetryAfter: 9 * time.Second}
	var busy domain.RateLimitBusyError
	if _, err = ts.Handle(
		ana,
		domain.Shodan,
		"port:22",
		"req-5",
	); !errors.As(err, &busy) || busy.RetryAfter != 9*time.Second ||
		l.throttled != 1 {
		t.Errorf("429 from Shodan: %v (throttled %d)", err, l.throttled)
	}
	s.err = domain.QueryRejectedError{Message: "Invalid search query"}
	var rejected domain.QueryRejectedError
	if _, err = ts.Handle(ana, domain.Shodan, "port:", "req-6"); !errors.As(err, &rejected) {
		t.Errorf("bad query: %v", err)
	}
}

// censysEnv sets Censys's Organization key in its environment variables (from the catalog).
func censysEnv(name string) string {
	if c, _ := domain.FindConnector(domain.Censys); slices.Contains(c.EnvVars, name) {
		return "env-key-5678"
	}
	return ""
}

// countingChecker counts its calls; a Connector that counts pages needs none.
type countingChecker struct{ calls int }

func (c *countingChecker) CheckKey(context.Context, string) (domain.KeyCheck, error) {
	c.calls++
	return domain.KeyCheck{Valid: true, Balance: &domain.CreditBalance{Left: 500}}, nil
}

// On Censys a Test search used one credit, its one page, counted without asking Censys (domain.CountsPages).
func TestTestSearchCountsPages(t *testing.T) {
	s, l := &fakeSearcher{}, &fakeLimiter{}
	ts := newTestSearch(s, l)
	checker := &countingChecker{}
	ts.Searchers = map[domain.ConnectorID]command.Searcher{domain.Censys: s}
	ts.Checkers = map[domain.ConnectorID]query.KeyChecker{domain.Censys: checker}
	ts.Keys.Env = censysEnv

	res, err := ts.Handle(as(auth.RoleAnalyst, "ana"), domain.Censys, "services.port: 102", "req-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.QuotaUsed == nil || *res.QuotaUsed != 1 || checker.calls != 0 {
		t.Errorf("quota used %v with %d key checks, want 1 credit and none", res.QuotaUsed, checker.calls)
	}
}
