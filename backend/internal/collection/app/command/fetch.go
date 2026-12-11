package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
)

// FetchTarget is what a Run fetch needs (from the monitoring context, which owns Runs).
type FetchTarget struct {
	RunID, OrgID, QueryID, AuthorID, Connector, QueryString string
	QueryActive                                             bool
	MaxResults, PagesDone, Results                          int
	// Cursor is the next page's cursor after an interrupted fetch (empty before the first page).
	Cursor string
}

// FetchResult and FetchFailure report the end of a fetch to the monitoring context.
type (
	// FetchResult is a fetch that got every page.
	FetchResult struct {
		PagesDone, Results int
		TotalAvailable     *int
		Capped             bool
		QuotaUsed          int
	}
	// FetchFailure is a fetch that stopped at a page that kept failing.
	FetchFailure struct {
		Partial    bool
		FailedPage int
		Reason     string
		QuotaUsed  int
	}
)

// ErrRunNotFetchable reports that the Run is past fetching (finished, failed or skipped); nothing to do.
var ErrRunNotFetchable = errors.New("run is not queued or fetching")

// Runs moves a Run through fetching (the monitoring context's app layer, ADR-0007).
type Runs interface {
	StartFetch(ctx context.Context, runID string) (FetchTarget, error) // ErrRunNotFetchable
	Checkpoint(ctx context.Context, runID string, pagesDone, results int, cursor string) error
	FinishFetch(ctx context.Context, runID string, r FetchResult) error
	FailRun(ctx context.Context, runID string, f FetchFailure) error
	SkipRun(ctx context.Context, runID, reason string) error
}

// RawPage is one fetched page as stored in raw_results.
type RawPage struct {
	OrgID, QueryID, RunID, Connector, Schema string
	Page                                     int
	FetchedAt                                time.Time
	Results                                  [][]byte
}

// RawResultsStore stores raw Results, one insert per page (adapters/clickhouse).
type RawResultsStore interface {
	InsertPage(ctx context.Context, p RawPage) error
}

// Retry settings for one page (docs/design/run-pipeline.md §2).
const (
	pageAttempts   = 5
	firstBackoff   = time.Second
	maxLimiterWait = 2 * time.Minute
)

// A fetch's deadline grows with the pages its Max results can take (FetchTimeout): every page waits for its slot in
// the shared rate limit (one call a second on most platforms, shared with other Runs), so 1,000 pages take well over
// River's 10-minute job timeout, which is off for fetch_run (ports.FetchRunWorker).
const (
	fetchTimeoutBase    = 10 * time.Minute
	fetchTimeoutPerPage = 15 * time.Second
	resultsPerPage      = 100
)

// FetchTimeout is how long one fetch of a Run with maxResults may take before the Run fails: 10 minutes plus 15
// seconds per page of 100 Results (about 4 hours 20 minutes at 100,000).
func FetchTimeout(maxResults int) time.Duration {
	pages := (max(maxResults, 1) + resultsPerPage - 1) / resultsPerPage
	return fetchTimeoutBase + time.Duration(pages)*fetchTimeoutPerPage
}

// FetchRun fetches a queued Run's pages (docs/design/run-pipeline.md §2): through the shared rate limit, with
// the author's API key, one ClickHouse insert and one checkpoint per page, up to the Query's Max results. A
// page that keeps failing after its retries ends the Run as failed (partial when earlier pages arrived); an
// interrupted fetch continues after its last checkpointed page.
type FetchRun struct {
	Runs      Runs
	Raw       RawResultsStore
	Usage     UsageStore
	Keys      query.ResolveAPIKey
	Limiter   RateLimiter
	Searchers map[domain.ConnectorID]Searcher
	// Checkers read the platform's quota before and after (optional per Connector).
	Checkers map[domain.ConnectorID]query.KeyChecker
	Now      Clock
	// Sleep waits between attempts (tests pass a no-op).
	Sleep func(ctx context.Context, d time.Duration) error
}

// Handle fetches runID. It returns an error only for infrastructure failures (the job is retried and
// continues after the last checkpoint); outcomes for the Run itself are recorded on the Run.
func (c FetchRun) Handle(ctx context.Context, runID string) error {
	t, err := c.Runs.StartFetch(ctx, runID)
	if errors.Is(err, ErrRunNotFetchable) {
		return nil
	}
	if err != nil {
		return err
	}
	if !t.QueryActive {
		return c.Runs.SkipRun(ctx, runID, "The Query is paused.")
	}
	connector := domain.ConnectorID(t.Connector)
	searcher, ok := c.Searchers[connector]
	if !ok {
		return c.Runs.FailRun(
			ctx,
			runID,
			FetchFailure{
				FailedPage: t.PagesDone + 1,
				Reason:     "Running Queries on this Connector is not available yet.",
			},
		)
	}
	key, err := c.Keys.Handle(ctx, t.OrgID, t.AuthorID, connector)
	switch {
	case errors.Is(err, domain.ErrConnectorOff):
		return c.Runs.SkipRun(ctx, runID, "The Connector is disabled.")
	case errors.Is(err, domain.ErrNoAPIKey), errors.Is(err, domain.ErrKeyStorageOff):
		return c.Runs.FailRun(ctx, runID, FetchFailure{FailedPage: t.PagesDone + 1, Reason: err.Error()})
	case err != nil:
		return err
	}
	if err := c.Usage.MarkConnectorUsed(ctx, t.OrgID, connector, c.Now()); err != nil {
		return err
	}
	var before *domain.QuotaUsage
	if !domain.CountsPages(connector) { // no key check needed to count pages
		before = c.quota(ctx, connector, key.Key)
	}

	limit := FetchTimeout(t.MaxResults)
	fetchCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// timedOut fails the Run at page once its deadline passed; the Run is recorded with ctx, which has none.
	timedOut := func(page int) error {
		return c.Runs.FailRun(ctx, runID, FetchFailure{
			Partial:    page > 1,
			FailedPage: page,
			Reason: fmt.Sprintf(
				"page %d: the fetch took longer than its limit of %s",
				page,
				limit.Round(time.Minute),
			),
			QuotaUsed: c.used(ctx, connector, key.Key, before, page-1),
		})
	}

	results, done, cursor := t.Results, t.PagesDone, t.Cursor
	var total *int
	capped := false
	// After an interrupted fetch, an empty cursor means its last checkpoint was the last page.
	for page := done + 1; results < t.MaxResults && (done == 0 || cursor != ""); page++ {
		p, err := c.fetchPage(fetchCtx, searcher, connector, key.Key, t.QueryString, cursor)
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			return context.Canceled // shutting down: retried later, continues after the checkpoint
		}
		if err != nil && errors.Is(fetchCtx.Err(), context.DeadlineExceeded) {
			return timedOut(page)
		}
		if err != nil {
			return c.Runs.FailRun(ctx, runID, FetchFailure{
				Partial: page > 1, FailedPage: page, Reason: fmt.Sprintf("page %d: %s", page, describe(err)),
				QuotaUsed: c.used(ctx, connector, key.Key, before, page-1),
			})
		}
		if total == nil {
			n := p.Total
			total = &n
		}
		rows := p.Results
		if room := t.MaxResults - results; len(rows) > room {
			rows, capped = rows[:room], true
		}
		if len(rows) > 0 {
			if err := c.Raw.InsertPage(fetchCtx, RawPage{
				OrgID: t.OrgID, QueryID: t.QueryID, RunID: runID, Connector: t.Connector, Schema: p.Schema,
				Page: page, FetchedAt: c.Now(), Results: rows,
			}); err != nil {
				if errors.Is(fetchCtx.Err(), context.DeadlineExceeded) {
					return timedOut(page)
				}
				return err
			}
		}
		results += len(rows)
		if err := c.Runs.Checkpoint(fetchCtx, runID, page, results, p.Next); err != nil {
			if errors.Is(fetchCtx.Err(), context.DeadlineExceeded) {
				return timedOut(page) // the page is stored but not checkpointed: the extractor skips a repeat
			}
			return err
		}
		done, cursor = page, p.Next
	}
	if (total != nil && *total > results) || (cursor != "" && results >= t.MaxResults) {
		capped = true // more Results than Max results (urlscan's total is capped, so the cursor tells too)
	}
	return c.Runs.FinishFetch(ctx, runID, FetchResult{
		PagesDone: done, Results: results, TotalAvailable: total, Capped: capped,
		QuotaUsed: c.used(ctx, connector, key.Key, before, done),
	})
}

// fetchPage gets one page through the rate limit, retrying transient errors with growing waits.
func (c FetchRun) fetchPage(
	ctx context.Context,
	s Searcher,
	connector domain.ConnectorID,
	key, q, cursor string,
) (domain.SearchPage, error) {
	wait := firstBackoff
	var last error
	for attempt := 1; attempt <= pageAttempts; attempt++ {
		if attempt > 1 {
			if err := c.Sleep(ctx, wait); err != nil {
				return domain.SearchPage{}, err
			}
			wait *= 2
		}
		var busy domain.RateLimitBusyError
		if err := c.Limiter.Wait(ctx, connector, maxLimiterWait); errors.As(err, &busy) {
			last = err
			wait = max(wait, busy.RetryAfter)
			continue
		} else if err != nil {
			return domain.SearchPage{}, err
		}
		p, err := s.Search(ctx, key, q, cursor)
		var throttled domain.PlatformThrottledError
		switch {
		case err == nil:
			_ = c.Limiter.Succeeded(ctx, connector)
			return p, nil
		case errors.As(err, &throttled):
			pause := max(throttled.RetryAfter, throttlePause)
			_ = c.Limiter.Throttled(context.WithoutCancel(ctx), connector, pause)
			wait = max(wait, pause)
		case errors.Is(err, domain.ErrPlatformTimeout):
			_ = c.Limiter.Throttled(context.WithoutCancel(ctx), connector, throttlePause)
		case errors.Is(err, domain.ErrPlatformUnreachable):
		default:
			return domain.SearchPage{}, err // rejected key or query, or cancelled: no retry
		}
		last = err
	}
	return domain.SearchPage{}, fmt.Errorf("%w after %d attempts", last, pageAttempts)
}

// quota reads the platform's usage before a fetch (nil when it cannot say).
func (c FetchRun) quota(ctx context.Context, connector domain.ConnectorID, key string) *domain.QuotaUsage {
	checker, ok := c.Checkers[connector]
	if !ok || c.Limiter.Wait(ctx, connector, maxLimiterWait) != nil {
		return nil
	}
	check, err := checker.CheckKey(ctx, key)
	if err != nil || !check.Valid {
		return nil
	}
	return check.Quota
}

// used is the quota a fetch used: one unit per page fetched where IntelCron counts pages (domain.CountsPages) or the
// platform cannot say, else measured with the platform before and after.
func (c FetchRun) used(
	ctx context.Context,
	connector domain.ConnectorID,
	key string,
	before *domain.QuotaUsage,
	pages int,
) int {
	if before != nil {
		if after := c.quota(ctx, connector, key); after != nil {
			return max(0, after.Used-before.Used)
		}
	}
	return max(pages, 0)
}

// describe is the reason stored on a failed Run (no keys or URLs: the adapters never put them in errors).
func describe(err error) string {
	var rejected domain.QueryRejectedError
	switch {
	case errors.As(err, &rejected):
		return "the platform rejected the query: " + rejected.Message
	case errors.Is(err, domain.ErrKeyRejected):
		return "the platform rejected the API key"
	}
	return err.Error()
}
