package command_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
)

// fakeRuns records what the fetch reports about the Run.
type fakeRuns struct {
	target      command.FetchTarget
	checkpoints []int
	cursors     []string
	finished    *command.FetchResult
	failed      *command.FetchFailure
	skipped     string
}

func (r *fakeRuns) StartFetch(context.Context, string) (command.FetchTarget, error) {
	return r.target, nil
}
func (r *fakeRuns) Checkpoint(_ context.Context, _ string, pages, _ int, cursor string) error {
	r.checkpoints = append(r.checkpoints, pages)
	r.cursors = append(r.cursors, cursor)
	return nil
}
func (r *fakeRuns) FinishFetch(_ context.Context, _ string, f command.FetchResult) error {
	r.finished = &f
	return nil
}
func (r *fakeRuns) FailRun(_ context.Context, _ string, f command.FetchFailure) error {
	r.failed = &f
	return nil
}
func (r *fakeRuns) SkipRun(_ context.Context, _, reason string) error {
	r.skipped = reason
	return nil
}

type fakeRaw struct{ pages []int }

func (f *fakeRaw) InsertPage(_ context.Context, p command.RawPage) error {
	f.pages = append(f.pages, len(p.Results))
	return nil
}

// pagedSearcher serves `total` Results in pages of 100, with a cursor "p<n>" to page n (empty = page 1);
// errs[page] fails that page (each attempt pops one).
type pagedSearcher struct {
	total int
	errs  map[int][]error
	calls []int
}

func (s *pagedSearcher) Search(_ context.Context, _, _, cursor string) (domain.SearchPage, error) {
	page := 1
	if cursor != "" {
		page, _ = strconv.Atoi(strings.TrimPrefix(cursor, "p"))
	}
	s.calls = append(s.calls, page)
	if q := s.errs[page]; len(q) > 0 {
		s.errs[page] = q[1:]
		return domain.SearchPage{}, q[0]
	}
	n := min(100, max(0, s.total-(page-1)*100))
	rows := make([][]byte, n)
	for i := range rows {
		rows[i] = []byte(`{}`)
	}
	next := ""
	if page*100 < s.total {
		next = "p" + strconv.Itoa(page+1)
	}
	return domain.SearchPage{Total: s.total, Schema: "shodan.host-search.v1", Results: rows, Next: next}, nil
}

// cappedTotal reports a total no higher than the Results already served, as urlscan's capped total can.
type cappedTotal struct{ s *pagedSearcher }

func (c cappedTotal) Search(ctx context.Context, key, q, cursor string) (domain.SearchPage, error) {
	p, err := c.s.Search(ctx, key, q, cursor)
	p.Total = len(p.Results)
	return p, err
}

func newFetch(runs *fakeRuns, raw *fakeRaw, s *pagedSearcher, l *fakeLimiter) command.FetchRun {
	return command.FetchRun{
		Runs:  runs,
		Raw:   raw,
		Usage: &usage{},
		Keys: query.ResolveAPIKey{
			Store: newStore(),
			Env:   func(k string) string { return map[string]string{"SHODAN_API_KEY": "env-key-1234"}[k] },
		},
		Limiter:   l,
		Searchers: map[domain.ConnectorID]command.Searcher{domain.Shodan: s},
		Now:       time.Now,
		Sleep:     func(context.Context, time.Duration) error { return nil },
	}
}

func target(maxResults, pagesDone, results int) command.FetchTarget {
	return command.FetchTarget{
		RunID:       "r",
		OrgID:       "org",
		QueryID:     "q",
		AuthorID:    "ana",
		Connector:   "shodan",
		QueryString: "port:102",
		QueryActive: true,
		MaxResults:  maxResults,
		PagesDone:   pagesDone,
		Results:     results,
	}
}

func TestFetchRun(t *testing.T) {
	// 250 Results, Max results 1,000: three pages (the last one short), not capped.
	runs, raw, s := &fakeRuns{target: target(1000, 0, 0)}, &fakeRaw{}, &pagedSearcher{total: 250}
	fetch := newFetch(runs, raw, s, &fakeLimiter{})
	if err := fetch.Handle(context.Background(), "r"); err != nil {
		t.Fatal(err)
	}
	if used := *fetch.Usage.(*usage); len(used) != 1 || used[0] != "org|shodan" {
		t.Errorf("a fetch marks its Connector as used once: %v", used)
	}
	done := runs.finished
	if done == nil || done.Results != 250 || done.PagesDone != 3 || done.Capped || *done.TotalAvailable != 250 ||
		done.QuotaUsed != 3 {
		t.Errorf("all pages: %+v", runs.finished)
	}
	if len(raw.pages) != 3 || raw.pages[2] != 50 {
		t.Errorf("one insert per page: %v", raw.pages)
	}
	if strings.Join(runs.cursors, ",") != "p2,p3," {
		t.Errorf("each checkpoint keeps the next page's cursor: %q", runs.cursors)
	}

	// 5,000 available, Max results 150: two pages, the second cut to 50, capped.
	runs, raw, s = &fakeRuns{target: target(150, 0, 0)}, &fakeRaw{}, &pagedSearcher{total: 5000}
	_ = newFetch(runs, raw, s, &fakeLimiter{}).Handle(context.Background(), "r")
	done = runs.finished
	if done == nil || done.Results != 150 || done.PagesDone != 2 || !done.Capped || len(s.calls) != 2 ||
		raw.pages[1] != 50 {
		t.Errorf("capped: %+v calls %v pages %v", runs.finished, s.calls, raw.pages)
	}

	// Resuming after a crash: pages 1–2 were stored; it fetches from the saved cursor (page 3) on.
	resume := target(1000, 2, 200)
	resume.Cursor = "p3"
	runs, raw, s = &fakeRuns{target: resume}, &fakeRaw{}, &pagedSearcher{total: 250}
	_ = newFetch(runs, raw, s, &fakeLimiter{}).Handle(context.Background(), "r")
	if len(s.calls) != 1 || s.calls[0] != 3 || runs.finished == nil || runs.finished.Results != 250 ||
		runs.finished.PagesDone != 3 {
		t.Errorf("resume: calls %v, %+v", s.calls, runs.finished)
	}

	// Interrupted after the last page's checkpoint (no cursor left): nothing more to fetch.
	runs, s = &fakeRuns{target: target(1000, 3, 250)}, &pagedSearcher{total: 250}
	_ = newFetch(runs, &fakeRaw{}, s, &fakeLimiter{}).Handle(context.Background(), "r")
	if len(s.calls) != 0 || runs.finished == nil || runs.finished.Results != 250 || runs.finished.Capped {
		t.Errorf("resume after the last page: calls %v, %+v", s.calls, runs.finished)
	}

	// A platform with a capped total (urlscan: 10,000) still marks the Run capped when a next page remains.
	runs, s = &fakeRuns{target: target(100, 0, 0)}, &pagedSearcher{total: 100_000}
	capped := newFetch(runs, &fakeRaw{}, s, &fakeLimiter{})
	capped.Searchers[domain.Shodan] = cappedTotal{s}
	_ = capped.Handle(context.Background(), "r")
	if runs.finished == nil || !runs.finished.Capped || runs.finished.Results != 100 {
		t.Errorf("capped by the cursor: %+v", runs.finished)
	}

	// A timeout and a 429 on page 2 are retried; the page then arrives.
	l := &fakeLimiter{}
	runs, raw, s = &fakeRuns{target: target(1000, 0, 0)}, &fakeRaw{}, &pagedSearcher{total: 250, errs: map[int][]error{
		2: {domain.ErrPlatformTimeout, domain.PlatformThrottledError{RetryAfter: time.Second}},
	}}
	_ = newFetch(runs, raw, s, l).Handle(context.Background(), "r")
	if runs.finished == nil || runs.finished.Results != 250 || l.throttled != 2 {
		t.Errorf("retried page: %+v throttled %d calls %v", runs.finished, l.throttled, s.calls)
	}

	// Page 2 keeps failing: the Run fails, partial, with the page and reason; never finished.
	runs, raw, s = &fakeRuns{target: target(1000, 0, 0)}, &fakeRaw{}, &pagedSearcher{total: 250, errs: map[int][]error{
		2: {
			domain.ErrPlatformUnreachable,
			domain.ErrPlatformUnreachable,
			domain.ErrPlatformUnreachable,
			domain.ErrPlatformUnreachable,
			domain.ErrPlatformUnreachable,
		},
	}}
	_ = newFetch(runs, raw, s, &fakeLimiter{}).Handle(context.Background(), "r")
	failure := runs.failed
	if failure == nil || !failure.Partial || failure.FailedPage != 2 || !strings.Contains(failure.Reason, "page 2") ||
		!strings.Contains(failure.Reason, "5 attempts") ||
		runs.finished != nil {
		t.Errorf("failing page: %+v", runs.failed)
	}

	// A rejected query fails at once on page 1 (not partial, no retries).
	runs, raw, s = &fakeRuns{
		target: target(1000, 0, 0),
	}, &fakeRaw{}, &pagedSearcher{
		total: 250,
		errs:  map[int][]error{1: {domain.QueryRejectedError{Message: "Invalid search query"}}},
	}
	_ = newFetch(runs, raw, s, &fakeLimiter{}).Handle(context.Background(), "r")
	failure = runs.failed
	if failure == nil || failure.Partial || len(s.calls) != 1 ||
		!strings.Contains(failure.Reason, "Invalid search query") {
		t.Errorf("rejected query: %+v calls %v", runs.failed, s.calls)
	}

	// Paused Query and disabled Connector: skipped, nothing fetched.
	paused := target(1000, 0, 0)
	paused.QueryActive = false
	runs, s = &fakeRuns{target: paused}, &pagedSearcher{total: 250}
	_ = newFetch(runs, &fakeRaw{}, s, &fakeLimiter{}).Handle(context.Background(), "r")
	if runs.skipped == "" || len(s.calls) != 0 {
		t.Errorf("paused: %q calls %v", runs.skipped, s.calls)
	}
	runs, s = &fakeRuns{target: target(1000, 0, 0)}, &pagedSearcher{total: 250}
	fetch = newFetch(runs, &fakeRaw{}, s, &fakeLimiter{})
	store := newStore()
	store.enabled[domain.Shodan] = false
	fetch.Keys.Store = store
	_ = fetch.Handle(context.Background(), "r")
	if !strings.Contains(runs.skipped, "disabled") || len(s.calls) != 0 {
		t.Errorf("disabled Connector: %q", runs.skipped)
	}

	// No API key: failed with the reason.
	runs = &fakeRuns{target: target(1000, 0, 0)}
	fetch = newFetch(runs, &fakeRaw{}, &pagedSearcher{}, &fakeLimiter{})
	fetch.Keys.Env = func(string) string { return "" }
	_ = fetch.Handle(context.Background(), "r")
	if runs.failed == nil || !strings.Contains(runs.failed.Reason, "no API key") {
		t.Errorf("no key: %+v", runs.failed)
	}
}

// On Censys a Run used one credit per page, counted without asking Censys (domain.CountsPages): an organization's
// balance also moves with everyone else's searches.
func TestFetchRunCountsPages(t *testing.T) {
	censys := target(1000, 0, 0)
	censys.Connector = "censys"
	runs, raw, s := &fakeRuns{target: censys}, &fakeRaw{}, &pagedSearcher{total: 250}
	fetch := newFetch(runs, raw, s, &fakeLimiter{})
	checker := &countingChecker{}
	fetch.Searchers = map[domain.ConnectorID]command.Searcher{domain.Censys: s}
	fetch.Checkers = map[domain.ConnectorID]query.KeyChecker{domain.Censys: checker}
	fetch.Keys.Env = censysEnv
	if err := fetch.Handle(context.Background(), "r"); err != nil {
		t.Fatal(err)
	}
	if done := runs.finished; done == nil || done.QuotaUsed != 3 || checker.calls != 0 {
		t.Errorf("Run %+v with %d key checks, want 3 credits and none", runs.finished, checker.calls)
	}
}

func TestFetchTimeout(t *testing.T) {
	for _, tc := range []struct {
		maxResults int
		want       time.Duration
	}{
		{1, 10*time.Minute + 15*time.Second},
		{100, 10*time.Minute + 15*time.Second},
		{101, 10*time.Minute + 30*time.Second},
		{100_000, 10*time.Minute + 1000*15*time.Second},
	} {
		if got := command.FetchTimeout(tc.maxResults); got != tc.want {
			t.Errorf("FetchTimeout(%d) = %s, want %s", tc.maxResults, got, tc.want)
		}
	}
}

// slowSearcher serves its first page at once, then waits until the fetch's deadline passes.
type slowSearcher struct{ inner *pagedSearcher }

func (s slowSearcher) Search(ctx context.Context, key, q, cursor string) (domain.SearchPage, error) {
	if cursor == "" {
		return s.inner.Search(ctx, key, q, cursor)
	}
	<-ctx.Done()
	return domain.SearchPage{}, ctx.Err()
}

func TestFetchRunDeadline(t *testing.T) {
	// The deadline passes on page 2 (here the caller's, which the fetch's own deadline never extends): the Run
	// fails, partial, with the reason; the job does not return an error, so River does not retry it.
	runs, s := &fakeRuns{target: target(1000, 0, 0)}, &pagedSearcher{total: 250}
	fetch := newFetch(runs, &fakeRaw{}, s, &fakeLimiter{})
	fetch.Searchers[domain.Shodan] = slowSearcher{s}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := fetch.Handle(ctx, "r"); err != nil {
		t.Fatal(err)
	}
	f := runs.failed
	if f == nil || !f.Partial || f.FailedPage != 2 || !strings.Contains(f.Reason, "took longer than its limit") ||
		runs.finished != nil {
		t.Errorf("deadline: failed %+v finished %+v", f, runs.finished)
	}
}
