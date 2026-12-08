package query

import (
	"context"
	"fmt"
	"slices"

	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// ViewFilter selects Unified views; empty slices mean "any".
type ViewFilter struct {
	Connectors, Authors []string
	Search              string
	Page, PageSize      int
}

// ViewFacets are the Unified views overview's filter options across the whole Organization.
type ViewFacets struct {
	Connectors, Authors []FacetValue
}

// ViewPage is one page of Unified views plus the filter options.
type ViewPage struct {
	Items          []domain.UnifiedView
	Page, PageSize int
	Total          int
	Facets         ViewFacets
}

// ViewRef is a Unified view in brief, for the sidebar tree.
type ViewRef struct {
	ID, Name, FolderID string
}

// ViewReader reads Unified views (adapters/postgres).
type ViewReader interface {
	// UnifiedView returns one view with its members; domain.ErrNotFound when there is none.
	UnifiedView(ctx context.Context, orgID, id string) (domain.UnifiedView, error)
	ListUnifiedViews(ctx context.Context, orgID string, f ViewFilter) ([]domain.UnifiedView, int, error)
	// ViewFacetCounts returns per facet ("connector", "author") the values in use and how many views have each.
	ViewFacetCounts(ctx context.Context, orgID string) (map[string]map[string]int, error)
	ViewRefs(ctx context.Context, orgID string) ([]ViewRef, error)
}

// GetUnifiedView shows one Unified view with its members. Every signed-in user may read it.
type GetUnifiedView struct {
	Store ViewReader
	Users UserNames
}

// Handle returns domain.ErrNotFound for a view outside the Organization.
func (g GetUnifiedView) Handle(ctx context.Context, id string) (domain.UnifiedView, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return domain.UnifiedView{}, err
	}
	v, err := g.Store.UnifiedView(ctx, p.OrgID, id)
	if err != nil {
		return domain.UnifiedView{}, err
	}
	names, err := g.Users.UserNames(ctx, p.OrgID, []string{v.AuthorID})
	if err != nil {
		return domain.UnifiedView{}, err
	}
	v.AuthorName = names[v.AuthorID]
	return v, nil
}

// ViewObservableCounter counts the distinct Observables and overlap of Unified views (the intel context's app layer,
// ADR-0007).
type ViewObservableCounter interface {
	ViewObservableCounts(
		ctx context.Context,
		views []domain.UnifiedView,
	) (map[string]domain.ViewObservableCounts, error)
}

// ListUnifiedViews lists the Organization's Unified views for the overview, newest first. Every signed-in user sees
// all of them.
type ListUnifiedViews struct {
	Store ViewReader
	Users UserNames
	// Counts, when set, adds each view's distinct Observables and overlap.
	Counts ViewObservableCounter
}

// Handle checks the filter, then returns the page with author names and facets.
func (l ListUnifiedViews) Handle(ctx context.Context, f ViewFilter) (ViewPage, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return ViewPage{}, err
	}
	if f.Page == 0 {
		f.Page = 1
	}
	if f.PageSize == 0 {
		f.PageSize = DefaultPageSize
	}
	switch {
	case f.Page < 1:
		return ViewPage{}, domain.InvalidFieldError{Field: "/page", Reason: "Page starts at 1."}
	case f.PageSize < 1 || f.PageSize > MaxPageSize:
		return ViewPage{}, domain.InvalidFieldError{
			Field:  "/pageSize",
			Reason: fmt.Sprintf("Use a page size from 1 to %d.", MaxPageSize),
		}
	}
	items, total, err := l.Store.ListUnifiedViews(ctx, p.OrgID, f)
	if err != nil {
		return ViewPage{}, err
	}
	counts, err := l.Store.ViewFacetCounts(ctx, p.OrgID)
	if err != nil {
		return ViewPage{}, err
	}
	authorIDs := []string{}
	for id := range counts["author"] {
		authorIDs = append(authorIDs, id)
	}
	for _, it := range items {
		authorIDs = append(authorIDs, it.AuthorID)
	}
	names, err := l.Users.UserNames(ctx, p.OrgID, authorIDs)
	if err != nil {
		return ViewPage{}, err
	}
	for i := range items {
		items[i].AuthorName = names[items[i].AuthorID]
	}
	if l.Counts != nil && len(items) > 0 {
		counts, err := l.Counts.ViewObservableCounts(ctx, items)
		if err != nil {
			return ViewPage{}, err
		}
		for i := range items {
			c := counts[items[i].ID]
			items[i].ObservableCounts = &c
		}
	}
	return ViewPage{
		Items: items, Page: f.Page, PageSize: f.PageSize, Total: total,
		Facets: ViewFacets{
			Connectors: facet(counts["connector"], func(v string) string { return v }),
			Authors:    facet(counts["author"], func(v string) string { return names[v] }),
		},
	}, nil
}

// ViewTree lists every Unified view in brief, for the sidebar tree (next to QueryTree).
type ViewTree struct{ Store ViewReader }

// Handle requires a signed-in user.
func (t ViewTree) Handle(ctx context.Context) ([]ViewRef, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	return t.Store.ViewRefs(ctx, p.OrgID)
}

// ViewEvent is an Event of a member Query of a Unified view.
type ViewEvent struct {
	Member domain.ViewMember
	Event  domain.Event
}

// ListViewEvents lists the Events of a Unified view's member Queries by date (Events belong to one Query; the view
// shows its members' Events on its trend). Every signed-in user may read them.
type ListViewEvents struct {
	Views  ViewReader
	Events EventReader
}

// Handle returns domain.ErrNotFound for a view outside the Organization.
func (l ListViewEvents) Handle(ctx context.Context, viewID string) ([]ViewEvent, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	v, err := l.Views.UnifiedView(ctx, p.OrgID, viewID)
	if err != nil {
		return nil, err
	}
	var out []ViewEvent
	for _, m := range v.Members { // at most 50
		events, err := l.Events.ListEvents(ctx, p.OrgID, m.QueryID)
		if err != nil {
			return nil, err
		}
		for _, e := range events {
			out = append(out, ViewEvent{Member: m, Event: e})
		}
	}
	slices.SortStableFunc(out, func(a, b ViewEvent) int { return a.Event.At.Compare(b.Event.At) })
	return out, nil
}
