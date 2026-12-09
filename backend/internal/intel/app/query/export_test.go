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

// fakeExports counts `rows` rows and yields them in order; it records what it was asked.
type fakeExports struct {
	rows      []query.ExportRow
	count     int
	queryIDs  []string
	queryF    domain.ObservableListFilter
	viewF     domain.ViewObservableFilter
	orgF      domain.OrgObservableFilter
	exported  bool
	countRead bool
}

func (f *fakeExports) yield(row func(query.ExportRow) error) error {
	f.exported = true
	for _, r := range f.rows {
		if err := row(r); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeExports) CountQueryExport(
	_ context.Context,
	_, _ string,
	filter domain.ObservableListFilter,
) (int, error) {
	f.countRead, f.queryF = true, filter
	return f.count, nil
}

func (f *fakeExports) ExportQuery(
	_ context.Context,
	_, _ string,
	_ domain.ObservableListFilter,
	_ int,
	row func(query.ExportRow) error,
) error {
	return f.yield(row)
}

func (f *fakeExports) CountViewExport(
	_ context.Context,
	_ string,
	_ []domain.ViewMember,
	filter domain.ViewObservableFilter,
) (int, error) {
	f.countRead, f.viewF = true, filter
	return f.count, nil
}

func (f *fakeExports) ExportView(
	_ context.Context,
	_ string,
	_ []domain.ViewMember,
	_ domain.ViewObservableFilter,
	_ int,
	row func(query.ExportRow) error,
) error {
	return f.yield(row)
}

func (f *fakeExports) CountOrgExport(
	_ context.Context,
	_ string,
	filter domain.OrgObservableFilter,
	ids []string,
) (int, error) {
	f.countRead, f.orgF, f.queryIDs = true, filter, ids
	return f.count, nil
}

func (f *fakeExports) ExportOrg(
	_ context.Context,
	_ string,
	_ domain.OrgObservableFilter,
	_ []string,
	_ int,
	row func(query.ExportRow) error,
) error {
	return f.yield(row)
}

type fakeDirectory []query.QueryInfo

func (d fakeDirectory) Queries(context.Context) ([]query.QueryInfo, error) { return d, nil }

func (fakeDirectory) DeletedQueries(context.Context) ([]query.QueryInfo, error) { return nil, nil }

type fakeNames map[string]string

func (n fakeNames) UserNames(_ context.Context, _ string, _ []string) (map[string]string, error) {
	return n, nil
}

type fakeViews map[string]domain.ViewFacts

func (v fakeViews) View(_ context.Context, id string) (domain.ViewFacts, error) {
	view, ok := v[id]
	if !ok {
		return domain.ViewFacts{}, domain.ErrNotFound
	}
	return view, nil
}

var exportDirectory = fakeDirectory{
	{
		ID:         "s7",
		Name:       "S7",
		Connector:  "shodan",
		Labels:     []string{"OT"},
		AuthorID:   "ana",
		Confidence: "high",
		TLP:        "red",
	},
	{ID: "danfoss", Name: "danfoss", Connector: "censys", AuthorID: "ada", Confidence: "medium", TLP: "amber"},
}

func viewerContext(t *testing.T) context.Context {
	t.Helper()
	return auth.WithPrincipal(t.Context(), auth.Principal{UserID: "u", OrgID: "org", Role: auth.RoleViewer})
}

func lines(t *testing.T, e query.Export) []query.ExportLine {
	t.Helper()
	var out []query.ExportLine
	if err := e.Lines(t.Context(), func(l query.ExportLine) error {
		out = append(out, l)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExportQueryObservables(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	store := &fakeExports{count: 1, rows: []query.ExportRow{
		{
			Type: domain.IP, Value: "198.51.100.7", QueryID: "s7", FirstSeen: at, LastSeen: at, TimesSeen: 3,
			FalsePositive: true,
		},
	}}
	e := query.ExportQueryObservables{
		Queries:   fakeQueries{"s7": {"ip", "port"}},
		Directory: exportDirectory,
		Store:     store,
		Names:     fakeNames{"ana": "Ana"},
		Now:       time.Now,
	}
	// A Viewer may export what they may read.
	got, err := e.Handle(
		viewerContext(t),
		"s7",
		query.ObservableListRequest{Types: "ip,domain", Sort: "observable.asc"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "S7" || got.Rows != 1 || !slices.Equal(store.queryF.Types, []domain.ObservableType{domain.IP}) ||
		store.queryF.SortField != "observable" || store.queryF.FP != domain.FPHide {
		t.Errorf("export %+v, filter %+v (types within the tracked ones)", got, store.queryF)
	}
	l := lines(t, got)
	if len(l) != 1 || l[0].Query.Name != "S7" || l[0].Author != "Ana" || l[0].Query.TLP != "red" ||
		!l[0].FirstSeen.Equal(at) || l[0].TimesSeen != 3 || !l[0].FalsePositive {
		t.Errorf("lines: %+v", l)
	}

	if _, err := e.Handle(
		viewerContext(t),
		"nope",
		query.ObservableListRequest{},
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Errorf("unknown Query: %v", err)
	}
	if _, err := e.Handle(t.Context(), "s7", query.ObservableListRequest{}); !errors.Is(
		err,
		auth.ErrUnauthenticated,
	) {
		t.Errorf("signed out: %v", err)
	}
	var invalid domain.InvalidFieldError
	if _, err := e.Handle(
		viewerContext(t),
		"s7",
		query.ObservableListRequest{Sort: "nope"},
	); !errors.As(
		err,
		&invalid,
	) ||
		invalid.Field != "/sort" {
		t.Errorf("bad sort: %v", err)
	}
}

func TestExportRefusesMoreThanTheCap(t *testing.T) {
	store := &fakeExports{count: domain.ExportMaxRows + 1}
	e := query.ExportOrgObservables{Queries: exportDirectory, Store: store, Now: time.Now}
	_, err := e.Handle(viewerContext(t), query.OrgObservableRequest{})
	var tooLarge domain.ExportTooLargeError
	if !errors.As(err, &tooLarge) || tooLarge.Rows != domain.ExportMaxRows+1 || store.exported {
		t.Fatalf("over the cap: %v (exported %v)", err, store.exported)
	}
	if tooLarge.Error() != "This export has 100001 rows; the limit is 100000. Narrow the filters and try again." {
		t.Errorf("message: %q", tooLarge.Error())
	}
	store.count = domain.ExportMaxRows
	if got, err := e.Handle(
		viewerContext(t),
		query.OrgObservableRequest{},
	); err != nil ||
		got.Rows != domain.ExportMaxRows {
		t.Errorf("at the cap: %+v %v", got, err)
	}
}

func TestExportOrgObservables(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	store := &fakeExports{count: 3, rows: []query.ExportRow{
		{Type: domain.IP, Value: "198.51.100.7", QueryID: "danfoss", FirstSeen: at, LastSeen: at},
		{Type: domain.IP, Value: "198.51.100.7", QueryID: "deleted-meanwhile", FirstSeen: at, LastSeen: at},
		{Type: domain.IP, Value: "198.51.100.7", QueryID: "s7", FirstSeen: at, LastSeen: at},
	}}
	e := query.ExportOrgObservables{
		Queries: exportDirectory, Store: store, Names: fakeNames{"ana": "Ana", "ada": "Ada"}, Now: time.Now,
	}
	got, err := e.Handle(viewerContext(t), query.OrgObservableRequest{Labels: "OT", FP: "only"})
	if err != nil {
		t.Fatal(err)
	}
	// The Queries in name order (case-insensitive), so an Observable's rows follow it; the Label filter as Query ids.
	if !slices.Equal(store.queryIDs, []string{"danfoss", "s7"}) || len(store.orgF.QueriesAny) != 1 ||
		!slices.Equal(store.orgF.QueriesAny[0], []string{"s7"}) || store.orgF.FP != domain.FPOnly || got.Name != "" {
		t.Errorf("asked %v %+v, export %+v", store.queryIDs, store.orgF, got)
	}
	l := lines(t, got)
	if len(l) != 2 || l[0].Author != "Ada" || l[1].Author != "Ana" {
		t.Errorf("lines (a Query deleted since the count left out): %+v", l)
	}

	// A Connector no Query has: nothing to read.
	store = &fakeExports{}
	e.Store = store
	if got, err := e.Handle(viewerContext(t), query.OrgObservableRequest{Connectors: "urlscan"}); err != nil ||
		got.Rows != 0 || store.countRead || len(lines(t, got)) != 0 {
		t.Errorf("no matching Query: %+v %v (count read %v)", got, err, store.countRead)
	}
	if _, err := e.Handle(viewerContext(t), query.OrgObservableRequest{Q: "plc"}); err == nil {
		t.Error("search without exactly one type: want an error")
	}
}

func TestExportViewObservables(t *testing.T) {
	store := &fakeExports{count: 2, rows: []query.ExportRow{
		{Type: domain.IP, Value: "192.0.2.2", QueryID: "danfoss"},
		{Type: domain.IP, Value: "192.0.2.2", QueryID: "s7"},
	}}
	e := query.ExportViewObservables{
		Views: fakeViews{"v": {ID: "v", Name: "Siemens", Members: []domain.ViewMember{
			{QueryID: "s7", TrackedTypes: []string{"ip"}}, {QueryID: "danfoss", TrackedTypes: []string{"port"}},
		}}},
		Directory: exportDirectory,
		Store:     store,
	}
	got, err := e.Handle(viewerContext(t), "v", query.ViewObservableRequest{Found: "several", Connectors: "shodan"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Siemens" || !slices.Equal(store.viewF.Types, []domain.ObservableType{domain.IP, domain.Port}) ||
		!slices.Equal(store.viewF.Found, []string{"several"}) || len(lines(t, got)) != 2 {
		t.Errorf("export %+v, filter %+v", got, store.viewF)
	}
	if _, err := e.Handle(
		viewerContext(t),
		"nope",
		query.ViewObservableRequest{},
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Errorf("unknown view: %v", err)
	}
}
