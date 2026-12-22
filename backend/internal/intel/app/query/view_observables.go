package query

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// Views tells intel about a Unified view of the signed-in user's Organization (monitoring's app layer, ADR-0007);
// domain.ErrNotFound when there is none.
type Views interface {
	View(ctx context.Context, viewID string) (domain.ViewFacts, error)
}

// ViewObservableRow is one distinct Observable of a Unified view.
type ViewObservableRow struct {
	Type                domain.ObservableType
	Value               string
	FirstSeen, LastSeen time.Time
	// FoundBy are the member Query ids that found it; FirstFoundBy the one with the earliest first seen.
	FoundBy       []string
	FirstFoundBy  string
	FalsePositive bool
	// MatchesAsset: it matches an Asset (ADR-0021).
	MatchesAsset bool
}

// ViewObservableFacets count a view's Observables per type, per Connector of the members that found them, and per Found
// by.
type ViewObservableFacets struct {
	Types      map[domain.ObservableType]int
	Connectors map[string]int
	Found      map[string]int
}

// ViewCounts are a view's distinct Observables (its Tracked Observable types, without False positives) and how many of
// them more than one member found.
type ViewCounts struct{ Distinct, Shared int }

// ViewObservableStore reads Unified views' Observables from the members' Observable state (adapters/clickhouse,
// ADR-0013).
type ViewObservableStore interface {
	ListViewObservables(
		ctx context.Context,
		orgID string,
		members []domain.ViewMember,
		f domain.ViewObservableFilter,
	) ([]ViewObservableRow, int, error)
	// ViewObservableFacets counts the Observables of these types after the fp filter, and the False positives among
	// them.
	ViewObservableFacets(
		ctx context.Context,
		orgID string,
		members []domain.ViewMember,
		types []domain.ObservableType,
		fp domain.FPFilter,
	) (ViewObservableFacets, int, error)
	// ViewObservableCounts returns ViewCounts per view id, in one read for all of them.
	ViewObservableCounts(ctx context.Context, orgID string, views []domain.ViewFacts) (map[string]ViewCounts, error)
	// ViewSummary returns a view's totals within these types; New counts the Observables new in the view since `since`.
	ViewSummary(
		ctx context.Context,
		orgID string,
		members []domain.ViewMember,
		types []domain.ObservableType,
		since time.Time,
	) (ViewTotals, error)
	// ViewTrend returns the days in [from, to) with data.
	ViewTrend(
		ctx context.Context,
		orgID string,
		members []domain.ViewMember,
		types []domain.ObservableType,
		from, to time.Time,
	) ([]ViewDay, error)
}

// ViewTotals are a view's key numbers (without False positives) and, per member Query id, what it found.
type ViewTotals struct {
	Distinct, Shared, New int
	PerMember             map[string]MemberTotals
}

// MemberTotals counts the distinct Observables a member found (Found) and how many of those no other member found
// (Unique).
type MemberTotals struct{ Found, Unique int }

// ViewDay is one UTC day (YYYY-MM-DD) of a view's trend.
type ViewDay struct {
	Date          string
	Distinct, New int
}

// ViewObservableRequest is the view's Observables tab request, as in its URL.
type ViewObservableRequest struct {
	AllTypes                                     bool
	Types, Connectors, Found, FP, Asset, Q, Sort string
	Page, PageSize                               int
}

// ViewObservablePage is one page of a view's Observables, with the view's members (for the names) and facets.
type ViewObservablePage struct {
	Items                 []ViewObservableRow
	Members               []domain.ViewMember
	Page, PageSize, Total int
	FalsePositives        int
	// AssetMatches counts the Observables among the shown types that match an Asset, after the fp filter only.
	AssetMatches int
	Facets       ViewObservableFacets
}

// ListViewObservables lists a Unified view's distinct Observables for its Observables tab. Every signed-in user may
// read them.
type ListViewObservables struct {
	Views Views
	Store ViewObservableStore
	// Assets marks the Observables on the page that match an Asset (nil: none do).
	Assets AssetMatchReader
}

// Handle returns domain.ErrNotFound for a view outside the Organization, domain.InvalidFieldError for bad input.
func (l ListViewObservables) Handle(
	ctx context.Context,
	viewID string,
	r ViewObservableRequest,
) (ViewObservablePage, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return ViewObservablePage{}, err
	}
	if r.Page, r.PageSize, err = checkPage(r.Page, r.PageSize); err != nil {
		return ViewObservablePage{}, err
	}
	f, types, err := viewListFilter(r)
	if err != nil {
		return ViewObservablePage{}, err
	}
	f.Limit, f.Offset = r.PageSize, (r.Page-1)*r.PageSize
	view, err := l.Views.View(ctx, viewID)
	if err != nil {
		return ViewObservablePage{}, err
	}
	out := ViewObservablePage{
		Members:  view.Members,
		Page:     r.Page,
		PageSize: r.PageSize,
		Facets: ViewObservableFacets{
			Types:      map[domain.ObservableType]int{},
			Connectors: map[string]int{},
			Found:      map[string]int{},
		},
	}
	if len(view.Members) == 0 {
		return out, nil
	}
	var shown []domain.ObservableType
	shown, f.Types = viewTypes(view, r.AllTypes, types)
	if len(shown) == 0 {
		return out, nil
	}
	if out.Facets, out.FalsePositives, err = l.Store.ViewObservableFacets(
		ctx,
		p.OrgID,
		view.Members,
		shown,
		f.FP,
	); err != nil {
		return ViewObservablePage{}, err
	}
	matching := domain.ViewObservableFilter{Types: shown, FP: f.FP, AssetMatch: true, SortField: f.SortField}
	if _, out.AssetMatches, err = l.Store.ListViewObservables(ctx, p.OrgID, view.Members, matching); err != nil {
		return ViewObservablePage{}, err // Limit 0: count only
	}
	if len(f.Types) == 0 {
		return out, nil
	}
	out.Items, out.Total, err = l.Store.ListViewObservables(ctx, p.OrgID, view.Members, f)
	if err != nil {
		return ViewObservablePage{}, err
	}
	// Only an Observable whose type a member that found it tracks can match an Asset (ADR-0021).
	keys := keySet(domain.MemberTrackedKeys(view.Members))
	onPage := make([]domain.Observable, 0, len(out.Items))
	for _, it := range out.Items {
		if domain.TrackedByAny(keys, it.FoundBy, it.Type) {
			onPage = append(onPage, domain.Observable{Type: it.Type, Value: it.Value})
		}
	}
	matched, err := matchedOnPage(ctx, l.Assets, p.OrgID, onPage)
	if err != nil {
		return ViewObservablePage{}, err
	}
	for i, it := range out.Items {
		out.Items[i].MatchesAsset = matched[domain.Key(it.Type, it.Value)]
	}
	return out, nil
}

// viewListFilter checks the view's Observables tab filters (not its page); the Types are left to viewTypes.
func viewListFilter(r ViewObservableRequest) (domain.ViewObservableFilter, []domain.ObservableType, error) {
	var f domain.ViewObservableFilter
	types, err := domain.ParseObservableTypes(r.Types, "/type")
	if err != nil {
		return f, nil, err
	}
	if f.Connectors, err = domain.ParseConnectors(r.Connectors); err != nil {
		return f, nil, err
	}
	if f.Found, err = domain.ParseViewFound(r.Found); err != nil {
		return f, nil, err
	}
	if f.FP, err = domain.ParseFPFilter(r.FP); err != nil {
		return f, nil, err
	}
	if f.AssetMatch, err = domain.ParseAssetFilter(r.Asset); err != nil {
		return f, nil, err
	}
	if f.SortField, f.Descending, err = domain.ParseOrgSort(r.Sort); err != nil {
		return f, nil, err
	}
	if f.Search = strings.TrimSpace(r.Q); len(f.Search) > 200 {
		return f, nil, domain.InvalidFieldError{Field: "/q", Reason: "Search for at most 200 characters."}
	}
	return f, types, nil
}

// viewTypes returns the types shown by the tracked/all choice (the facets count within them) and those listed: the
// chosen types among the shown ones, or all shown ones when none are chosen.
func viewTypes(
	view domain.ViewFacts,
	all bool,
	chosen []domain.ObservableType,
) (shown, listed []domain.ObservableType) {
	shown = domain.ObservableTypes
	if !all {
		shown = view.TrackedTypes()
	}
	if len(chosen) == 0 {
		return shown, shown
	}
	for _, t := range chosen {
		if slices.Contains(shown, t) {
			listed = append(listed, t)
		}
	}
	return shown, listed
}

// ViewObservableCountsOf counts the distinct Observables and overlap of Unified views for the overview list (monitoring
// asks through an app interface). Every signed-in user may read them.
type ViewObservableCountsOf struct{ Store ViewObservableStore }

// Handle returns ViewCounts per view id (views without members are left out).
func (c ViewObservableCountsOf) Handle(ctx context.Context, views []domain.ViewFacts) (map[string]ViewCounts, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var withMembers []domain.ViewFacts
	for _, v := range views {
		if len(v.Members) > 0 {
			withMembers = append(withMembers, v)
		}
	}
	if len(withMembers) == 0 {
		return map[string]ViewCounts{}, nil
	}
	return c.Store.ViewObservableCounts(ctx, p.OrgID, withMembers)
}

// MemberContribution is what one member Query found in the view.
type MemberContribution struct {
	Member        domain.ViewMember
	Found, Unique int
}

// ViewSummary is a view's key numbers and who found what (within the members' Tracked Observable types together,
// without False positives).
type ViewSummary struct {
	Distinct, OverlapPct, New7d int
	Members                     []MemberContribution
}

// GetViewSummary shows a Unified view's key numbers. Every signed-in user may read them.
type GetViewSummary struct {
	Views Views
	Store ViewObservableStore
	Now   func() time.Time
}

// Handle returns domain.ErrNotFound for a view outside the Organization.
func (g GetViewSummary) Handle(ctx context.Context, viewID string) (ViewSummary, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return ViewSummary{}, err
	}
	view, err := g.Views.View(ctx, viewID)
	if err != nil {
		return ViewSummary{}, err
	}
	out := ViewSummary{Members: make([]MemberContribution, len(view.Members))}
	for i, m := range view.Members {
		out.Members[i].Member = m
	}
	types := view.TrackedTypes()
	if len(view.Members) == 0 || len(types) == 0 {
		return out, nil
	}
	totals, err := g.Store.ViewSummary(ctx, p.OrgID, view.Members, types, g.Now().Add(-7*24*time.Hour))
	if err != nil {
		return ViewSummary{}, err
	}
	out.Distinct, out.New7d = totals.Distinct, totals.New
	out.OverlapPct = domain.OverlapPct(totals.Distinct, totals.Shared)
	for i, m := range view.Members {
		t := totals.PerMember[m.QueryID]
		out.Members[i].Found, out.Members[i].Unique = t.Found, t.Unique
	}
	return out, nil
}

// MaxTrendDays is the longest range a view's trend covers in one request.
const MaxTrendDays = 400

// GetViewTrend shows a Unified view's distinct and new Observables per day. Every signed-in user may read it.
type GetViewTrend struct {
	Views Views
	Store ViewObservableStore
}

// Handle takes `from` and `to` as UTC days (YYYY-MM-DD, both inclusive). Errors: domain.ErrNotFound,
// domain.InvalidFieldError.
func (g GetViewTrend) Handle(ctx context.Context, viewID, from, to string) ([]ViewDay, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	start, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return nil, domain.InvalidFieldError{Field: "/from", Reason: "Use a date like 2026-11-01."}
	}
	end, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return nil, domain.InvalidFieldError{Field: "/to", Reason: "Use a date like 2026-11-30."}
	}
	end = end.AddDate(0, 0, 1) // inclusive
	if !end.After(start) || end.Sub(start) > MaxTrendDays*24*time.Hour {
		return nil, domain.InvalidFieldError{
			Field:  "/to",
			Reason: fmt.Sprintf("Use a range of 1 to %d days.", MaxTrendDays),
		}
	}
	view, err := g.Views.View(ctx, viewID)
	if err != nil {
		return nil, err
	}
	types := view.TrackedTypes()
	if len(view.Members) == 0 || len(types) == 0 {
		return []ViewDay{}, nil
	}
	return g.Store.ViewTrend(ctx, p.OrgID, view.Members, types, start, end)
}
