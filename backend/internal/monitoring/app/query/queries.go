// Package query holds the monitoring context's read use cases.
package query

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// Page sizes for UI table lists (ADR-0009).
const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

// Sorts the Queries overview offers (UI URL format, ADR-0009).
var Sorts = []string{"createdAt.desc", "createdAt.asc", "name.asc", "name.desc"}

// Filter selects and orders Queries; empty slices mean "any".
type Filter struct {
	Connectors, Authors, Labels, Statuses, Folders []string
	Search, Sort                                   string
	Page, PageSize                                 int
}

// FacetValue is a value in use with how many Queries have it.
type FacetValue struct {
	Value string
	Label string // display text, e.g. the author's name
	Count int
}

// Facets are the filter options across the whole Organization.
type Facets struct {
	Connectors, Authors, Labels, Statuses []FacetValue
}

// QueryPage is one page of Queries plus the filter options.
type QueryPage struct {
	Items          []domain.Query
	Page, PageSize int
	Total          int
	Facets         Facets
}

// QueryRef is a Query in brief, for the Folder tree and for other contexts that list Queries (the Observables export).
type QueryRef struct {
	ID, Name, Connector, FolderID string
	Status                        domain.Status
	Labels                        []string
	// AuthorID, Confidence and TLP are not set for deleted Queries.
	AuthorID   string
	Confidence domain.Confidence
	TLP        domain.TLP
	// TrackedTypes are not set for deleted Queries.
	TrackedTypes []string
}

// Store is the persistence the reads need (implemented by adapters/postgres).
type Store interface {
	ListQueries(ctx context.Context, orgID string, f Filter) ([]domain.Query, int, error)
	FacetCounts(ctx context.Context, orgID string) (map[string]map[string]int, error)
	Query(ctx context.Context, orgID, id string) (domain.Query, error) // domain.ErrNotFound
	Folders(ctx context.Context, orgID string) ([]domain.Folder, error)
	QueryRefs(ctx context.Context, orgID string) ([]QueryRef, error)
}

// UserNames gives authors' display names (the identity context, through its app layer).
type UserNames interface {
	UserNames(ctx context.Context, orgID string, ids []string) (map[string]string, error)
}

// ListQueries lists the Organization's Queries for the overview. Every signed-in user sees all Queries.
type ListQueries struct {
	Store Store
	Users UserNames
}

// Handle checks the filter, then returns the page with author names and facets.
func (q ListQueries) Handle(ctx context.Context, f Filter) (QueryPage, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return QueryPage{}, err
	}
	if f.Page == 0 {
		f.Page = 1
	}
	if f.PageSize == 0 {
		f.PageSize = DefaultPageSize
	}
	if f.Sort == "" {
		f.Sort = Sorts[0]
	}
	switch {
	case f.Page < 1:
		return QueryPage{}, domain.InvalidFieldError{Field: "/page", Reason: "Page starts at 1."}
	case f.PageSize < 1 || f.PageSize > MaxPageSize:
		return QueryPage{}, domain.InvalidFieldError{
			Field:  "/pageSize",
			Reason: fmt.Sprintf("Use a page size from 1 to %d.", MaxPageSize),
		}
	case !slices.Contains(Sorts, f.Sort):
		return QueryPage{}, domain.InvalidFieldError{Field: "/sort", Reason: fmt.Sprintf("Sort by one of %v.", Sorts)}
	}
	items, total, err := q.Store.ListQueries(ctx, p.OrgID, f)
	if err != nil {
		return QueryPage{}, err
	}
	counts, err := q.Store.FacetCounts(ctx, p.OrgID)
	if err != nil {
		return QueryPage{}, err
	}
	authorIDs := []string{}
	for id := range counts["author"] {
		authorIDs = append(authorIDs, id)
	}
	for _, it := range items {
		authorIDs = append(authorIDs, it.AuthorID)
	}
	names, err := q.Users.UserNames(ctx, p.OrgID, authorIDs)
	if err != nil {
		return QueryPage{}, err
	}
	for i := range items {
		items[i].AuthorName = names[items[i].AuthorID]
		withNextRun(&items[i], time.Now())
	}
	label := func(facet string) func(string) string {
		if facet == "author" {
			return func(v string) string { return names[v] }
		}
		return func(v string) string { return v }
	}
	return QueryPage{
		Items: items, Page: f.Page, PageSize: f.PageSize, Total: total,
		Facets: Facets{
			Connectors: facet(counts["connector"], label("connector")),
			Authors:    facet(counts["author"], label("author")),
			Labels:     facet(counts["label"], label("label")),
			Statuses:   facet(counts["status"], label("status")),
		},
	}, nil
}

// facet orders values by count (high first), then by label.
func facet(counts map[string]int, label func(string) string) []FacetValue {
	out := make([]FacetValue, 0, len(counts))
	for v, n := range counts {
		out = append(out, FacetValue{Value: v, Label: label(v), Count: n})
	}
	slices.SortFunc(out, func(a, b FacetValue) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		if a.Label < b.Label {
			return -1
		}
		if a.Label > b.Label {
			return 1
		}
		return 0
	})
	return out
}

// GetQuery returns one Query of the Organization.
type GetQuery struct {
	Store Store
	Users UserNames
}

// Handle requires a signed-in user. Errors: domain.ErrNotFound.
func (q GetQuery) Handle(ctx context.Context, id string) (domain.Query, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return domain.Query{}, err
	}
	query, err := q.Store.Query(ctx, p.OrgID, id)
	if err != nil {
		return domain.Query{}, err
	}
	names, err := q.Users.UserNames(ctx, p.OrgID, []string{query.AuthorID})
	if err != nil {
		return domain.Query{}, err
	}
	query.AuthorName = names[query.AuthorID]
	withNextRun(&query, time.Now())
	return query, nil
}

// withNextRun shows when an active Query runs next: the scheduler's time, or (before the scheduler has seen
// a new Query) its next Schedule time. Paused Queries have none.
func withNextRun(q *domain.Query, now time.Time) {
	switch {
	case q.Status != domain.Active:
		q.NextRunAt = nil
	case q.NextRunAt == nil:
		q.NextRunAt = domain.NextRunTime(q.Schedule, q.ID, now)
	}
}

// QueryTree returns the Organization's Folders and every Query in brief: the "My queries" tree, a tree view
// of the Queries overview (docs/PRODUCT.md: Folder).
type QueryTree struct{ Store Store }

// Handle requires a signed-in user.
func (q QueryTree) Handle(ctx context.Context) ([]domain.Folder, []QueryRef, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, nil, err
	}
	folders, err := q.Store.Folders(ctx, p.OrgID)
	if err != nil {
		return nil, nil, err
	}
	refs, err := q.Store.QueryRefs(ctx, p.OrgID)
	return folders, refs, err
}

// ConnectorQueryCount is how many Queries a Connector has, and how many of them are Active.
type ConnectorQueryCount struct{ Total, Active int }

// CountQueriesByConnector counts the Organization's Queries per Connector for the Connectors page (deleted
// Queries left out). Any signed-in user may read it.
type CountQueriesByConnector struct{ Store Store }

// Handle returns Connector id → counts; Connectors without Queries are missing.
func (q CountQueriesByConnector) Handle(ctx context.Context) (map[string]ConnectorQueryCount, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	refs, err := q.Store.QueryRefs(ctx, p.OrgID)
	if err != nil {
		return nil, err
	}
	out := map[string]ConnectorQueryCount{}
	for _, r := range refs {
		c := out[r.Connector]
		c.Total++
		if r.Status == domain.Active {
			c.Active++
		}
		out[r.Connector] = c
	}
	return out, nil
}

// SchedulePreview is a Schedule's Runs per month (30 days) and next Run times, for the quota estimate. Spread: the
// times depend on the Query (an H, ADR-0018); without a Query id there are then no next Run times, as they are
// picked when the Query is saved.
type SchedulePreview struct {
	RunsPerMonth int
	Next         []time.Time
	Spread       bool
}

// PreviewSchedule checks a Schedule and previews it.
type PreviewSchedule struct{ Now func() time.Time }

// Handle requires a signed-in user; queryID is the Query being edited, or empty for a new one. It only picks the
// Schedule's H values (no Query is read). Errors: domain.InvalidScheduleError.
func (q PreviewSchedule) Handle(ctx context.Context, s domain.Schedule, queryID string) (SchedulePreview, error) {
	if _, err := auth.Require(ctx); err != nil {
		return SchedulePreview{}, err
	}
	s = s.Normalize()
	c, err := s.Cron(queryID)
	if err != nil {
		return SchedulePreview{}, err
	}
	now := q.Now()
	p := SchedulePreview{RunsPerMonth: c.RunsIn(now, 30), Spread: s.Spread()}
	if !p.Spread || queryID != "" {
		p.Next = c.Next(now, 3)
	}
	return p, nil
}

// RunsStore reads Runs.
type RunsStore interface {
	ListRuns(ctx context.Context, orgID, queryID string, limit, offset int) ([]domain.Run, int, error)
}

// RunPage is one page of a Query's Runs, newest first.
type RunPage struct {
	Items          []domain.Run
	Page, PageSize int
	Total          int
}

// ListRuns lists a Query's Runs for its Runs tab. Every signed-in user may read them.
type ListRuns struct {
	Queries Store
	Runs    RunsStore
	// FalsePositives counts the marked Observables each Run saw first (intel's app layer); nil leaves New Observables
	// raw.
	FalsePositives FalsePositivesByRun
}

// FalsePositivesByRun gives, per Run id and Observable type, the False positives the Run saw first.
type FalsePositivesByRun interface {
	ByRun(ctx context.Context, queryID string) (map[string]map[string]int, error)
}

// Handle returns domain.ErrNotFound when the Query is not in the Organization.
func (q ListRuns) Handle(ctx context.Context, queryID string, page, pageSize int) (RunPage, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return RunPage{}, err
	}
	if page == 0 {
		page = 1
	}
	if pageSize == 0 {
		pageSize = DefaultPageSize
	}
	if page < 1 || pageSize < 1 || pageSize > MaxPageSize {
		return RunPage{}, domain.InvalidFieldError{
			Field:  "/pageSize",
			Reason: fmt.Sprintf("Use page 1 or higher and a page size from 1 to %d.", MaxPageSize),
		}
	}
	query, err := q.Queries.Query(ctx, p.OrgID, queryID)
	if err != nil {
		return RunPage{}, err
	}
	items, total, err := q.Runs.ListRuns(ctx, p.OrgID, queryID, pageSize, (page-1)*pageSize)
	if err != nil {
		return RunPage{}, err
	}
	var marked map[string]map[string]int
	if q.FalsePositives != nil {
		if marked, err = q.FalsePositives.ByRun(ctx, queryID); err != nil {
			return RunPage{}, err
		}
	}
	// New Observables follow the Query's current Tracked Observable types, without False positives.
	for i := range items {
		if items[i].Status == domain.RunSucceeded {
			items[i].NewObservables = domain.NewObservables(
				withoutMarked(items[i].NewByType, marked[items[i].ID]),
				query.TrackedTypes,
			)
		}
	}
	return RunPage{Items: items, Page: page, PageSize: pageSize, Total: total}, nil
}

// EventReader reads a Query's Events with their exposure change (adapters/postgres).
type EventReader interface {
	ListEvents(ctx context.Context, orgID, queryID string) ([]domain.Event, error)
}

// ListEvents lists a Query's Events by date. Every signed-in user may read them.
type ListEvents struct {
	Queries Store
	Events  EventReader
}

// Handle returns domain.ErrNotFound when the Query is not in the Organization.
func (l ListEvents) Handle(ctx context.Context, queryID string) ([]domain.Event, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	q, err := l.Queries.Query(ctx, p.OrgID, queryID)
	if err != nil {
		return nil, err
	}
	return l.Events.ListEvents(ctx, p.OrgID, q.ID)
}

// withoutMarked subtracts the marked Observables per type from a Run's new Observables.
func withoutMarked(newByType, marked map[string]int) map[string]int {
	if len(marked) == 0 {
		return newByType
	}
	out := make(map[string]int, len(newByType))
	for t, n := range newByType {
		out[t] = max(0, n-marked[t])
	}
	return out
}

// DeletedStore reads deleted Queries (adapters/postgres).
type DeletedStore interface {
	DeletedQueryRefs(ctx context.Context, orgID string) ([]QueryRef, error)
	QueryIsDeleted(ctx context.Context, id string) (bool, error)
}

// DeletedQueries lists the Organization's deleted Queries in brief: the Observables overview's side panel still shows
// them, faded and without a link (docs/PRODUCT.md: Query). Every signed-in user may read it.
type DeletedQueries struct{ Store DeletedStore }

// Handle requires a signed-in user.
func (d DeletedQueries) Handle(ctx context.Context) ([]QueryRef, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	return d.Store.DeletedQueryRefs(ctx, p.OrgID)
}

// QueryDeleted tells background work (the extract step) whether a Query was deleted. No user: it is only wired
// into jobs, never into the HTTP API.
type QueryDeleted struct{ Store DeletedStore }

// Handle returns false for an unknown Query.
func (d QueryDeleted) Handle(ctx context.Context, id string) (bool, error) {
	return d.Store.QueryIsDeleted(ctx, id)
}
