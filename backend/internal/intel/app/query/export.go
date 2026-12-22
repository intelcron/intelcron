package query

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// ExportRow is one Observable as one Query saw it: the store's part of an export line.
type ExportRow struct {
	Type                domain.ObservableType
	Value, QueryID      string
	FirstSeen, LastSeen time.Time
	// TimesSeen is in how many of the Query's complete Runs it was seen.
	TimesSeen int
	// FalsePositive: marked for the Organization or by this Query.
	FalsePositive bool
}

// ExportLine is one line of an Observables export (docs/PRODUCT.md: Observable export): an Observable, when one Query
// first and last saw it and in how many Runs, whether it is a False positive there, and that Query's name, author,
// Labels, Confidence and TLP marking.
type ExportLine struct {
	Type                domain.ObservableType
	Value               string
	FirstSeen, LastSeen time.Time
	TimesSeen           int
	FalsePositive       bool
	Query               QueryInfo
	Author              string
}

// ExportStore reads the rows of Observables exports in the lists' sort order, after the lists' filters (adapters/
// clickhouse). The Count methods count the rows an export would have; the Export methods call row for at most limit of
// them.
type ExportStore interface {
	CountQueryExport(ctx context.Context, orgID, queryID string, f domain.ObservableListFilter) (int, error)
	ExportQuery(
		ctx context.Context,
		orgID, queryID string,
		f domain.ObservableListFilter,
		limit int,
		row func(ExportRow) error,
	) error
	CountViewExport(
		ctx context.Context,
		orgID string,
		members []domain.ViewMember,
		f domain.ViewObservableFilter,
	) (int, error)
	ExportView(
		ctx context.Context,
		orgID string,
		members []domain.ViewMember,
		f domain.ViewObservableFilter,
		limit int,
		row func(ExportRow) error,
	) error
	// CountOrgExport and ExportOrg count and read only the sightings of these Queries (the ones not deleted); an
	// Observable's rows follow their order.
	CountOrgExport(ctx context.Context, orgID string, f domain.OrgObservableFilter, queryIDs []string) (int, error)
	ExportOrg(
		ctx context.Context,
		orgID string,
		f domain.OrgObservableFilter,
		queryIDs []string,
		limit int,
		row func(ExportRow) error,
	) error
}

// Export is a checked Observables export, ready to be written: the Handle methods check the request and count the rows
// before anything is sent, so a refusal can still be a normal error response.
type Export struct {
	// Name is the Query's or Unified view's name, for the file name; empty for the Observables overview.
	Name string
	// Rows is how many lines were counted (at most domain.ExportMaxRows); Lines gives at most this many, as it skips
	// Queries deleted since the count.
	Rows int
	read func(ctx context.Context, row func(ExportRow) error) error
	// queries and authors describe the Queries the rows may refer to.
	queries map[string]QueryInfo
	authors map[string]string
}

// Lines reads the export and calls line for each line, in order; it stops at the first error.
func (e Export) Lines(ctx context.Context, line func(ExportLine) error) error {
	if e.Rows == 0 {
		return nil
	}
	return e.read(ctx, func(r ExportRow) error {
		q, ok := e.queries[r.QueryID]
		if !ok {
			return nil // deleted since the count: its rows are left out, as in the overview
		}
		return line(ExportLine{
			Type: r.Type, Value: r.Value, FirstSeen: r.FirstSeen, LastSeen: r.LastSeen,
			TimesSeen: r.TimesSeen, FalsePositive: r.FalsePositive,
			Query: q, Author: e.authors[q.AuthorID],
		})
	})
}

// exportSpec is what an export use case found: the file's name, the row count, the Queries the rows may refer to and
// how to read the rows.
type exportSpec struct {
	Name    string
	Rows    int
	Queries []QueryInfo
	Read    func(ctx context.Context, row func(ExportRow) error) error
}

// exportOf checks the row count and looks up the authors' names of the Queries.
func exportOf(ctx context.Context, names UserNames, orgID string, spec exportSpec) (Export, error) {
	rows := spec.Rows
	if rows > domain.ExportMaxRows {
		return Export{}, domain.ExportTooLargeError{Rows: rows}
	}
	out := Export{
		Name: spec.Name, Rows: rows, read: spec.Read, queries: map[string]QueryInfo{}, authors: map[string]string{},
	}
	var ids []string
	for _, q := range spec.Queries {
		out.queries[q.ID] = q
		if q.AuthorID != "" {
			ids = append(ids, q.AuthorID)
		}
	}
	if rows == 0 || len(ids) == 0 || names == nil {
		return out, nil
	}
	var err error
	if out.authors, err = names.UserNames(ctx, orgID, ids); err != nil {
		return Export{}, err
	}
	return out, nil
}

// ExportQueryObservables exports a Query's Observables with its Observables tab's filters and sort, one line each.
// Every signed-in user may export what they may read.
type ExportQueryObservables struct {
	Queries   Queries
	Directory QueryDirectory
	Store     ExportStore
	Names     UserNames
	Now       func() time.Time
}

// Handle returns domain.ErrNotFound for a Query outside the Organization, domain.InvalidFieldError for bad input and
// domain.ExportTooLargeError for too many rows. The page fields of r are ignored.
func (e ExportQueryObservables) Handle(ctx context.Context, queryID string, r ObservableListRequest) (Export, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return Export{}, err
	}
	f, types, err := queryListFilter(r, e.Now())
	if err != nil {
		return Export{}, err
	}
	facts, err := e.Queries.Query(ctx, queryID)
	if err != nil {
		return Export{}, err
	}
	all, err := e.Directory.Queries(ctx)
	if err != nil {
		return Export{}, err
	}
	var info []QueryInfo
	for _, q := range all {
		if q.ID == facts.ID {
			info = append(info, q)
		}
	}
	if len(info) == 0 {
		return Export{}, domain.ErrNotFound // deleted between the two reads
	}
	_, f.Types = queryTypes(facts.TrackedTypes, r.AllTypes, types)
	if f.AssetMatch {
		f.Types = TrackedOnly(f.Types, facts.TrackedTypes) // only tracked types match an Asset (ADR-0021)
	}
	rows := 0
	if len(f.Types) > 0 {
		if rows, err = e.Store.CountQueryExport(ctx, p.OrgID, facts.ID, f); err != nil {
			return Export{}, err
		}
	}
	return exportOf(ctx, e.Names, p.OrgID, exportSpec{Name: info[0].Name, Rows: rows, Queries: info,
		Read: func(ctx context.Context, row func(ExportRow) error) error {
			return e.Store.ExportQuery(ctx, p.OrgID, facts.ID, f, domain.ExportMaxRows, row)
		}})
}

// ExportViewObservables exports a Unified view's Observables with its Observables tab's filters and sort, one line
// per member Query that found each. Every signed-in user may export what they may read.
type ExportViewObservables struct {
	Views     Views
	Directory QueryDirectory
	Store     ExportStore
	Names     UserNames
}

// Handle returns domain.ErrNotFound for a view outside the Organization, domain.InvalidFieldError for bad input and
// domain.ExportTooLargeError for too many rows. The page fields of r are ignored.
func (e ExportViewObservables) Handle(ctx context.Context, viewID string, r ViewObservableRequest) (Export, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return Export{}, err
	}
	f, types, err := viewListFilter(r)
	if err != nil {
		return Export{}, err
	}
	view, err := e.Views.View(ctx, viewID)
	if err != nil {
		return Export{}, err
	}
	all, err := e.Directory.Queries(ctx)
	if err != nil {
		return Export{}, err
	}
	members := map[string]bool{}
	for _, m := range view.Members {
		members[m.QueryID] = true
	}
	var info []QueryInfo
	for _, q := range all {
		if members[q.ID] {
			info = append(info, q)
		}
	}
	_, f.Types = viewTypes(view, r.AllTypes, types)
	rows := 0
	if len(view.Members) > 0 && len(f.Types) > 0 {
		if rows, err = e.Store.CountViewExport(ctx, p.OrgID, view.Members, f); err != nil {
			return Export{}, err
		}
	}
	return exportOf(ctx, e.Names, p.OrgID, exportSpec{Name: view.Name, Rows: rows, Queries: info,
		Read: func(ctx context.Context, row func(ExportRow) error) error {
			return e.Store.ExportView(ctx, p.OrgID, view.Members, f, domain.ExportMaxRows, row)
		}})
}

// ExportOrgObservables exports the Organization's Observables with the Observables overview's filters and sort, one
// line per Query (not deleted) that found each. Every signed-in user may export.
type ExportOrgObservables struct {
	Queries QueryDirectory
	Store   ExportStore
	Names   UserNames
	Now     func() time.Time
}

// Handle returns domain.InvalidFieldError for bad input and domain.ExportTooLargeError for too many rows. The page
// fields of r are ignored.
func (e ExportOrgObservables) Handle(ctx context.Context, r OrgObservableRequest) (Export, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return Export{}, err
	}
	f, connectors, labels, err := orgListFilter(r, e.Now())
	if err != nil {
		return Export{}, err
	}
	queries, err := e.Queries.Queries(ctx)
	if err != nil {
		return Export{}, err
	}
	byConnector, byLabel := queryGroups(queries)
	f.TrackedKeys = trackedKeysOf(queries)
	var none bool
	if f.QueriesAny, none = queriesAny(connectors, labels, byConnector, byLabel); none || len(queries) == 0 {
		return exportOf(ctx, e.Names, p.OrgID, exportSpec{})
	}
	byName := slices.Clone(queries)
	slices.SortStableFunc(byName, func(a, b QueryInfo) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	ids := make([]string, len(byName))
	for i, q := range byName {
		ids[i] = q.ID
	}
	rows, err := e.Store.CountOrgExport(ctx, p.OrgID, f, ids)
	if err != nil {
		return Export{}, err
	}
	return exportOf(ctx, e.Names, p.OrgID, exportSpec{Rows: rows, Queries: queries,
		Read: func(ctx context.Context, row func(ExportRow) error) error {
			return e.Store.ExportOrg(ctx, p.OrgID, f, ids, domain.ExportMaxRows, row)
		}})
}
