package command

import (
	"context"
	"errors"
	"time"

	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// Searcher runs the first page of a search on one platform (adapters per Connector).
type Searcher interface {
	// Search returns one page of Results: the first for an empty cursor, else the page that cursor (a previous
	// page's Next) points at.
	Search(ctx context.Context, key, query, cursor string) (domain.SearchPage, error)
}

// RateLimiter is the rate limit per Connector shared by all processes (adapters/postgres.Limiter).
type RateLimiter interface {
	Wait(ctx context.Context, connector domain.ConnectorID, maxWait time.Duration) error
	Throttled(ctx context.Context, connector domain.ConnectorID, pause time.Duration) error
	Succeeded(ctx context.Context, connector domain.ConnectorID) error
}

// ObservableCounter counts unique Observables per type in a page of Results (the intel context, through its app layer).
type ObservableCounter interface {
	CountObservables(schema string, results [][]byte) (map[string]int, error)
}

// TestSearchStore remembers Idempotency-Keys (no Results: a Test search stores nothing).
type TestSearchStore interface {
	// ClaimTestSearch returns false when the key was used in the last 24 hours.
	ClaimTestSearch(ctx context.Context, orgID, userID, idempotencyKey string) (bool, error)
}

// UsageStore records when a Connector's platform was last called for an Organization (the Connectors page's
// "Last used"): by a Run's fetch or a Test search.
type UsageStore interface {
	MarkConnectorUsed(ctx context.Context, orgID string, connector domain.ConnectorID, at time.Time) error
}

// Clock returns the current time.
type Clock func() time.Time

// TestSearchResult is what a Test search shows; nothing of it is stored (docs/PRODUCT.md: Test search).
type TestSearchResult struct {
	Total int
	// QuotaUsed is measured with the platform before and after (nil when it cannot say).
	QuotaUsed        *int
	QuotaEstimate    int
	Duration         time.Duration
	ObservableCounts map[string]int
	Samples          []domain.ResultSample
	KeyUse           query.KeyUse
}

// TestSearch runs a one-off, unsaved search on a Connector (docs/PRODUCT.md, ADR-0009): synchronous, through
// the shared rate limit, with the searching user's key, within Timeout.
type TestSearch struct {
	Store     TestSearchStore
	Usage     UsageStore
	Keys      query.ResolveAPIKey
	Limiter   RateLimiter
	Searchers map[domain.ConnectorID]Searcher
	// Checkers read the platform's quota before and after (optional per Connector).
	Checkers    map[domain.ConnectorID]query.KeyChecker
	Observables ObservableCounter
	Now         Clock
	// Timeout bounds the whole search including waiting for the rate limit (default 30 s).
	Timeout time.Duration
}

// throttlePause is how long every caller pauses after a 429 without Retry-After, or a timeout.
const throttlePause = 5 * time.Second

// Handle requires an Analyst or Admin. Errors: auth errors, domain.ErrUnknownConnector,
// domain.ErrSearchNotSupported, domain.InvalidQueryError, domain.ErrIdempotencyKey, domain.ErrDuplicateRequest,
// the key resolver's errors, domain.RateLimitBusyError, domain.ErrKeyRejected, domain.ErrQuotaExhausted,
// domain.QueryRejectedError, domain.ErrPlatformTimeout, domain.ErrPlatformUnreachable.
func (c TestSearch) Handle(
	ctx context.Context,
	id domain.ConnectorID,
	raw, idempotencyKey string,
) (TestSearchResult, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return TestSearchResult{}, err
	}
	if _, ok := domain.FindConnector(id); !ok {
		return TestSearchResult{}, domain.ErrUnknownConnector
	}
	searcher, ok := c.Searchers[id]
	if !ok {
		return TestSearchResult{}, domain.ErrSearchNotSupported
	}
	q, err := domain.CheckQuery(raw)
	if err != nil {
		return TestSearchResult{}, err
	}
	if idempotencyKey == "" || len(idempotencyKey) > domain.MaxIdempotencyKeyLength {
		return TestSearchResult{}, domain.ErrIdempotencyKey
	}
	key, err := c.Keys.Handle(ctx, p.OrgID, p.UserID, id)
	if err != nil {
		return TestSearchResult{}, err
	}
	fresh, err := c.Store.ClaimTestSearch(ctx, p.OrgID, p.UserID, idempotencyKey)
	if err != nil {
		return TestSearchResult{}, err
	}
	if !fresh {
		return TestSearchResult{}, domain.ErrDuplicateRequest
	}

	timeout := c.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := c.Now()
	var before *domain.QuotaUsage
	if !domain.CountsPages(id) { // no key check needed to count a page
		before = c.quota(ctx, id, key.Key, timeout)
	}

	if err := c.Limiter.Wait(ctx, id, timeout/2); err != nil {
		return TestSearchResult{}, waitError(err)
	}
	if err := c.Usage.MarkConnectorUsed(ctx, p.OrgID, id, c.Now()); err != nil {
		return TestSearchResult{}, err
	}
	page, err := searcher.Search(ctx, key.Key, q, "")
	var throttled domain.PlatformThrottledError
	switch {
	case errors.As(err, &throttled):
		pause := max(throttled.RetryAfter, throttlePause)
		_ = c.Limiter.Throttled(context.WithoutCancel(ctx), id, pause)
		return TestSearchResult{}, domain.RateLimitBusyError{RetryAfter: pause}
	case errors.Is(err, domain.ErrPlatformTimeout):
		_ = c.Limiter.Throttled(context.WithoutCancel(ctx), id, throttlePause)
		return TestSearchResult{}, err
	case err != nil:
		return TestSearchResult{}, err
	}
	_ = c.Limiter.Succeeded(ctx, id)
	duration := c.Now().Sub(start)

	counts, err := c.Observables.CountObservables(page.Schema, page.Results)
	if err != nil {
		return TestSearchResult{}, err
	}
	res := TestSearchResult{
		Total: page.Total, QuotaEstimate: domain.TestSearchCost(id), Duration: duration,
		ObservableCounts: counts, Samples: page.Samples, KeyUse: key.Use,
	}
	if domain.CountsPages(id) {
		used := 1 // one page
		res.QuotaUsed = &used
	} else if after := c.quota(ctx, id, key.Key, timeout); before != nil && after != nil {
		used := max(0, after.Used-before.Used)
		res.QuotaUsed = &used
	}
	return res, nil
}

// quota reads the platform's usage when a checker exists, through the rate limit; nil when it cannot say.
func (c TestSearch) quota(
	ctx context.Context,
	id domain.ConnectorID,
	key string,
	timeout time.Duration,
) *domain.QuotaUsage {
	checker, ok := c.Checkers[id]
	if !ok || c.Limiter.Wait(ctx, id, timeout/4) != nil {
		return nil
	}
	check, err := checker.CheckKey(ctx, key)
	if err != nil || !check.Valid {
		return nil
	}
	return check.Quota
}

func waitError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return domain.ErrPlatformTimeout
	}
	return err
}
