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

// Page sizes (ADR-0009).
const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

// Queries answers what intel needs about a Query from monitoring (ADR-0007), for the signed-in user:
// its Tracked Observable types, or domain.ErrNotFound when it is not in the Organization.
type Queries interface {
	Query(ctx context.Context, queryID string) (domain.QueryFacts, error)
}

// MarkReader reads who made False positive marks, when and their note (adapters/postgres, ADR-0012). Lists ask
// only for the Observables on one page; filtering and counting happen in ClickHouse.
type MarkReader interface {
	// CurrentMarks returns the current marks on these Observables, for any Query or the whole Organization.
	CurrentMarks(ctx context.Context, orgID string, observables []domain.Observable) ([]domain.Mark, error)
}

// UserNames gives display names for user ids (identity's app layer).
type UserNames interface {
	UserNames(ctx context.Context, orgID string, ids []string) (map[string]string, error)
}

// withNames fills in who made each mark.
func withNames(ctx context.Context, names UserNames, orgID string, marks []domain.Mark) ([]domain.Mark, error) {
	if names == nil || len(marks) == 0 {
		return marks, nil
	}
	ids := make([]string, 0, len(marks))
	for _, m := range marks {
		ids = append(ids, m.By)
	}
	got, err := names.UserNames(ctx, orgID, ids)
	if err != nil {
		return nil, err
	}
	for i := range marks {
		marks[i].ByName = got[marks[i].By]
	}
	return marks, nil
}

// ObservableRow is one unique Observable of a Query.
type ObservableRow struct {
	Type                domain.ObservableType
	Value               string
	FirstSeen, LastSeen time.Time
	TimesSeen           int
	// FalsePositive is the mark that applies on this Query, if any.
	FalsePositive *domain.Mark
	// MatchesAsset: it matches an Asset (ADR-0021).
	MatchesAsset bool
}

// ObservableFacets count a Query's Observables per type and per Last seen bucket.
type ObservableFacets struct {
	Types    map[domain.ObservableType]int
	LastSeen map[string]int
}

// ObservableStore reads a Query's unique Observables (adapters/clickhouse).
type ObservableStore interface {
	ListQueryObservables(
		ctx context.Context,
		orgID, queryID string,
		f domain.ObservableListFilter,
	) ([]ObservableRow, int, error)
	// QueryObservableFacets counts the Observables of the given types per type and per Last seen bucket, after the fp
	// filter.
	QueryObservableFacets(
		ctx context.Context,
		orgID, queryID string,
		types []domain.ObservableType,
		now time.Time,
		fp domain.FPFilter,
	) (ObservableFacets, error)
	// MarkedObservablesByRun counts, per Run and type, the Query's marked Observables (its own marks and the
	// Organization's) that the Run saw first.
	MarkedObservablesByRun(ctx context.Context, orgID, queryID string) (map[string]map[string]int, error)
}

// ObservableListRequest is the Observables tab's request, as in its URL.
type ObservableListRequest struct {
	AllTypes                            bool // show=all; else only the Tracked Observable types
	Types, LastSeen, Q, Sort, FP, Asset string
	Page, PageSize                      int
}

// ObservablePage is one page of a Query's Observables with facets over the tracked/all choice.
type ObservablePage struct {
	Items                 []ObservableRow
	Page, PageSize, Total int
	// FalsePositives counts the marked Observables among the shown types, whatever the fp filter.
	FalsePositives int
	// AssetMatches counts the Observables among the shown types that match an Asset, after the fp filter only.
	AssetMatches int
	Facets       ObservableFacets
}

// ListQueryObservables lists a Query's unique Observables for its Observables tab. Every signed-in user may read them.
type ListQueryObservables struct {
	Queries Queries
	Store   ObservableStore
	Marks   MarkReader
	Names   UserNames
	// Assets marks the Observables on the page that match an Asset (nil: none do).
	Assets AssetMatchReader
	Now    func() time.Time
}

// Handle returns domain.ErrNotFound for a Query outside the Organization, domain.InvalidFieldError for bad input.
func (l ListQueryObservables) Handle(
	ctx context.Context,
	queryID string,
	r ObservableListRequest,
) (ObservablePage, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return ObservablePage{}, err
	}
	if r.Page, r.PageSize, err = checkPage(r.Page, r.PageSize); err != nil {
		return ObservablePage{}, err
	}
	now := l.Now()
	f, types, err := queryListFilter(r, now)
	if err != nil {
		return ObservablePage{}, err
	}
	facts, err := l.Queries.Query(ctx, queryID)
	if err != nil {
		return ObservablePage{}, err
	}
	shown, listed := queryTypes(facts.TrackedTypes, r.AllTypes, types)
	fpMode := f.FP
	out := ObservablePage{
		Page:     r.Page,
		PageSize: r.PageSize,
		Facets:   ObservableFacets{Types: map[domain.ObservableType]int{}, LastSeen: map[string]int{}},
	}
	if len(shown) > 0 {
		if out.Facets, err = l.Store.QueryObservableFacets(ctx, p.OrgID, facts.ID, shown, now, fpMode); err != nil {
			return ObservablePage{}, err
		}
		marked := out.Facets
		if fpMode != domain.FPOnly {
			if marked, err = l.Store.QueryObservableFacets(
				ctx,
				p.OrgID,
				facts.ID,
				shown,
				now,
				domain.FPOnly,
			); err != nil {
				return ObservablePage{}, err
			}
		}
		for _, n := range marked.Types {
			out.FalsePositives += n
		}
		if matchable := TrackedOnly(shown, facts.TrackedTypes); len(matchable) > 0 {
			matching := domain.ObservableListFilter{
				Types: matchable, FP: fpMode, AssetMatch: true, Now: now, SortField: "firstSeen",
			}
			if _, out.AssetMatches, err = l.Store.ListQueryObservables(ctx, p.OrgID, facts.ID, matching); err != nil {
				return ObservablePage{}, err // Limit 0: count only
			}
		}
	}
	if f.AssetMatch {
		listed = TrackedOnly(listed, facts.TrackedTypes) // only tracked types match an Asset (ADR-0021)
	}
	if len(listed) == 0 {
		return out, nil
	}
	f.Types, f.Limit, f.Offset = listed, r.PageSize, (r.Page-1)*r.PageSize
	out.Items, out.Total, err = l.Store.ListQueryObservables(ctx, p.OrgID, facts.ID, f)
	if err != nil {
		return ObservablePage{}, err
	}
	if len(out.Items) == 0 {
		return out, nil
	}
	// Who marked the Observables on this page, when and why: one lookup by key for at most one page (ADR-0012).
	onPage := make([]domain.Observable, len(out.Items))
	for i, it := range out.Items {
		onPage[i] = domain.Observable{Type: it.Type, Value: it.Value}
	}
	marks, err := l.Marks.CurrentMarks(ctx, p.OrgID, onPage)
	if err != nil {
		return ObservablePage{}, err
	}
	matched, err := matchedOnPage(ctx, l.Assets, p.OrgID, trackedObservables(onPage, facts.TrackedTypes))
	if err != nil {
		return ObservablePage{}, err
	}
	for i, it := range out.Items {
		out.Items[i].MatchesAsset = matched[domain.Key(it.Type, it.Value)]
	}
	used := make([]domain.Mark, 0, len(marks))
	for _, m := range domain.ApplyingMarks(marks, facts.ID) {
		used = append(used, m)
	}
	if used, err = withNames(ctx, l.Names, p.OrgID, used); err != nil {
		return ObservablePage{}, err
	}
	named := map[string]domain.Mark{}
	for _, m := range used {
		named[domain.Key(m.Observable.Type, m.Observable.Value)] = m
	}
	for i := range out.Items {
		if m, ok := named[domain.Key(out.Items[i].Type, out.Items[i].Value)]; ok {
			out.Items[i].FalsePositive = &m
		}
	}
	return out, nil
}

// queryListFilter checks the Observables tab's filters (not its page); the Types are left to queryTypes.
func queryListFilter(
	r ObservableListRequest,
	now time.Time,
) (domain.ObservableListFilter, []domain.ObservableType, error) {
	f := domain.ObservableListFilter{Now: now}
	types, err := domain.ParseObservableTypes(r.Types, "/type")
	if err != nil {
		return f, nil, err
	}
	if f.LastSeen, err = domain.ParseLastSeen(r.LastSeen); err != nil {
		return f, nil, err
	}
	if f.SortField, f.Descending, err = domain.ParseObservableSort(r.Sort); err != nil {
		return f, nil, err
	}
	if f.Search = strings.TrimSpace(r.Q); len(f.Search) > 200 {
		return f, nil, domain.InvalidFieldError{Field: "/q", Reason: "Search for at most 200 characters."}
	}
	if f.FP, err = domain.ParseFPFilter(r.FP); err != nil {
		return f, nil, err
	}
	if f.AssetMatch, err = domain.ParseAssetFilter(r.Asset); err != nil {
		return f, nil, err
	}
	return f, types, nil
}

// queryTypes returns the types shown by the tracked/all choice (the facets count within them) and those listed: the
// chosen types among the shown ones, or all shown ones when none are chosen.
func queryTypes(
	tracked []string,
	all bool,
	chosen []domain.ObservableType,
) (shown, listed []domain.ObservableType) {
	shown = domain.ObservableTypes
	if !all {
		shown = nil
		for _, t := range domain.ObservableTypes {
			if slices.Contains(tracked, string(t)) {
				shown = append(shown, t)
			}
		}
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

// FalsePositivesByRun counts, per Run and Observable type, the marked Observables a Query's Runs saw first, so New
// Observables can leave them out (docs/PRODUCT.md: False positive). Every signed-in user may read it.
type FalsePositivesByRun struct {
	Queries Queries
	Store   ObservableStore
}

// Handle returns run id → Observable type → count (empty when nothing is marked).
func (f FalsePositivesByRun) Handle(ctx context.Context, queryID string) (map[string]map[string]int, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	facts, err := f.Queries.Query(ctx, queryID)
	if err != nil {
		return nil, err
	}
	return f.Store.MarkedObservablesByRun(ctx, p.OrgID, facts.ID)
}

// checkPage applies the defaults to a page request (page 1, DefaultPageSize) and checks it.
func checkPage(page, size int) (int, int, error) {
	if page == 0 {
		page = 1
	}
	if size == 0 {
		size = DefaultPageSize
	}
	if page < 1 || size < 1 || size > MaxPageSize {
		return 0, 0, domain.InvalidFieldError{
			Field:  "/pageSize",
			Reason: fmt.Sprintf("Use page 1 or higher and a page size from 1 to %d.", MaxPageSize),
		}
	}
	return page, size, nil
}
