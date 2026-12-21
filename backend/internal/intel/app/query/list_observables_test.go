package query_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

type fakeQueries map[string][]string

func (f fakeQueries) Query(_ context.Context, id string) (domain.QueryFacts, error) {
	t, ok := f[id]
	if !ok {
		return domain.QueryFacts{}, domain.ErrNotFound
	}
	return domain.QueryFacts{ID: id, TrackedTypes: t}, nil
}

// fakeMarks: 198.51.100.7 is marked for Query q, and for another Query; it records the Observables asked about.
type fakeMarks struct{ asked *[]domain.Observable }

func (f fakeMarks) CurrentMarks(_ context.Context, _ string, observables []domain.Observable) ([]domain.Mark, error) {
	if f.asked != nil {
		*f.asked = append(*f.asked, observables...)
	}
	observable := domain.Observable{Type: domain.IP, Value: "198.51.100.7"}
	return []domain.Mark{
		{Scope: domain.ScopeQuery, QueryID: "other", Observable: observable, Reason: "cdn"},
		{Scope: domain.ScopeQuery, QueryID: "q", Observable: observable, Reason: "honeypot"},
	}, nil
}

type fakeStore struct {
	listed     *domain.ObservableListFilter
	counted    *domain.ObservableListFilter // the count of Observables matching an Asset
	facetTypes []domain.ObservableType
	facetFP    domain.FPFilter
	org, query string
}

func (s *fakeStore) ListQueryObservables(
	_ context.Context,
	orgID, queryID string,
	f domain.ObservableListFilter,
) ([]query.ObservableRow, int, error) {
	if f.Limit == 0 {
		s.counted = &f
		return nil, 3, nil
	}
	s.listed, s.org, s.query = &f, orgID, queryID
	return []query.ObservableRow{{Type: domain.IP, Value: "198.51.100.7", TimesSeen: 2}}, 1, nil
}

func (s *fakeStore) QueryObservableFacets(
	_ context.Context,
	_, _ string,
	types []domain.ObservableType,
	_ time.Time,
	fp domain.FPFilter,
) (query.ObservableFacets, error) {
	if fp != domain.FPOnly {
		s.facetTypes, s.facetFP = types, fp
	}
	return query.ObservableFacets{
		Types:    map[domain.ObservableType]int{domain.IP: 1},
		LastSeen: map[string]int{"24h": 1},
	}, nil
}

func TestListQueryObservables(t *testing.T) {
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{UserID: "u", OrgID: "org", Role: auth.RoleViewer})
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	newList := func(s *fakeStore) query.ListQueryObservables {
		return query.ListQueryObservables{
			Queries: fakeQueries{"q": {"ip", "port"}},
			Store:   s,
			Marks:   fakeMarks{},
			Now:     func() time.Time { return now },
		}
	}

	// Default: tracked types only, newest first seen first, page 1 of 50; org from the session.
	s := &fakeStore{}
	page, err := newList(s).Handle(ctx, "q", query.ObservableListRequest{})
	if err != nil || page.Total != 1 || page.PageSize != 50 || s.org != "org" {
		t.Fatalf("default: %+v %v", page, err)
	}
	if f := s.listed; !slices.Equal(f.Types, []domain.ObservableType{domain.IP, domain.Port}) ||
		f.SortField != "firstSeen" ||
		!f.Descending ||
		f.Limit != 50 ||
		f.Offset != 0 ||
		!f.Now.Equal(now) {
		t.Errorf("default filter: %+v", f)
	}
	if !slices.Equal(s.facetTypes, []domain.ObservableType{domain.IP, domain.Port}) {
		t.Errorf("facets count within the tracked types: %v", s.facetTypes)
	}

	// show=all with a type filter, search, buckets, sort and page 3.
	s = &fakeStore{}
	_, err = newList(s).Handle(ctx, "q", query.ObservableListRequest{
		AllTypes: true,
		Types:    "domain,ip",
		LastSeen: "7d,older",
		Q:        " Example ",
		Sort:     "timesSeen.asc",
		Page:     3,
		PageSize: 20,
	})
	if f := s.listed; err != nil || !slices.Equal(f.Types, []domain.ObservableType{domain.Domain, domain.IP}) ||
		!slices.Equal(f.LastSeen, []string{"7d", "older"}) ||
		f.Search != "Example" ||
		f.SortField != "timesSeen" ||
		f.Descending ||
		f.Offset != 40 ||
		len(s.facetTypes) != 6 {
		t.Errorf("all types, filtered: %+v %v facets %v", s.listed, err, s.facetTypes)
	}

	// A type outside the tracked ones while showing tracked only: nothing listed, facets still there.
	s = &fakeStore{}
	page, err = newList(s).Handle(ctx, "q", query.ObservableListRequest{Types: "hash"})
	if err != nil || s.listed != nil || page.Total != 0 || page.Facets.Types[domain.IP] != 1 {
		t.Errorf("untracked type: %+v %v", page, err)
	}
	// The count of Observables matching an Asset: over the shown types, after the fp filter only.
	if c := s.counted; c == nil || !c.AssetMatch || c.FP != domain.FPHide || len(c.Types) != 2 ||
		page.AssetMatches != 3 {
		t.Errorf("asset matches: %+v %d", c, page.AssetMatches)
	}

	// The asset filter.
	s = &fakeStore{}
	if _, err = newList(s).Handle(ctx, "q", query.ObservableListRequest{Asset: "match"}); err != nil ||
		s.listed == nil || !s.listed.AssetMatch {
		t.Errorf("asset filter: %+v %v", s.listed, err)
	}

	// Bad input names the field; unknown Query is not found; no session is refused.
	for req, field := range map[query.ObservableListRequest]string{
		{Types: "ip,email"}: "/type",
		{LastSeen: "1y"}:    "/lastSeen",
		{Sort: "value.asc"}: "/sort",
		{Sort: "lastSeen"}:  "/sort",
		{PageSize: 500}:     "/pageSize",
		{Page: -1}:          "/pageSize",
		{Asset: "none"}:     "/asset",
	} {
		_, err := newList(&fakeStore{}).Handle(ctx, "q", req)
		var invalid domain.InvalidFieldError
		if !errors.As(err, &invalid) || invalid.Field != field {
			t.Errorf("%+v: %v, want %s", req, err, field)
		}
	}
	_, err = newList(&fakeStore{}).Handle(ctx, "other", query.ObservableListRequest{})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown Query: %v", err)
	}
	if _, err := newList(&fakeStore{}).Handle(t.Context(), "q", query.ObservableListRequest{}); err == nil {
		t.Error("no session: want an error")
	}
}

func (s *fakeStore) MarkedObservablesByRun(context.Context, string, string) (map[string]map[string]int, error) {
	return map[string]map[string]int{}, nil
}

func TestListQueryObservablesFalsePositives(t *testing.T) {
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{UserID: "u", OrgID: "org", Role: auth.RoleViewer})
	list := func(s *fakeStore) query.ListQueryObservables {
		return query.ListQueryObservables{
			Queries: fakeQueries{"q": {"ip", "port"}},
			Store:   s,
			Marks:   fakeMarks{},
			Now:     time.Now,
		}
	}
	// Default hide: ClickHouse filters the list and the facets; the marked Observables are counted. Who marked the rows
	// is looked up for the page only, and the row carries the mark that applies on this Query.
	s := &fakeStore{}
	var asked []domain.Observable
	l := list(s)
	l.Marks = fakeMarks{asked: &asked}
	page, err := l.Handle(ctx, "q", query.ObservableListRequest{})
	if err != nil || s.listed.FP != domain.FPHide || s.facetFP != domain.FPHide || page.FalsePositives != 1 {
		t.Fatalf("hide: %+v %+v %v", s.listed.FP, page, err)
	}
	if len(asked) != 1 || asked[0].Value != "198.51.100.7" {
		t.Errorf("details for the page's Observables only: %+v", asked)
	}
	if page.Items[0].FalsePositive == nil || page.Items[0].FalsePositive.Reason != "honeypot" {
		t.Errorf("the row carries its mark: %+v", page.Items[0])
	}
	for fp, want := range map[string]domain.FPFilter{"include": domain.FPInclude, "only": domain.FPOnly} {
		s := &fakeStore{}
		if _, err := list(s).Handle(ctx, "q", query.ObservableListRequest{FP: fp}); err != nil || s.listed.FP != want {
			t.Errorf("fp=%s: %+v %v", fp, s.listed, err)
		}
	}
	if _, err := list(&fakeStore{}).Handle(ctx, "q", query.ObservableListRequest{FP: "maybe"}); err == nil {
		t.Error("bad fp: want an error")
	}
}
