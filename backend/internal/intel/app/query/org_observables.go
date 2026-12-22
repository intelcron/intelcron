package query

import (
	"context"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// QueryInfo is what the Observables overview and exports need to know about a Query (from monitoring, ADR-0007).
type QueryInfo struct {
	ID, Name, Connector string
	Labels              []string
	// AuthorID, Confidence (low, medium, high) and TLP (clear, green, amber, amber-strict, red) are empty for deleted
	// Queries.
	AuthorID, Confidence, TLP string
	// TrackedTypes are its Tracked Observable types (empty for deleted Queries).
	TrackedTypes []string
}

// trackedKeysOf are the domain.TrackedKeys of these Queries.
func trackedKeysOf(queries []QueryInfo) []string {
	tracked := make(map[string][]string, len(queries))
	for _, q := range queries {
		tracked[q.ID] = q.TrackedTypes
	}
	return domain.TrackedKeys(tracked)
}

// QueryDirectory lists the signed-in user's Organization's Queries (monitoring's app layer).
type QueryDirectory interface {
	// Queries lists the Queries that are not deleted.
	Queries(ctx context.Context) ([]QueryInfo, error)
	// DeletedQueries lists the deleted ones (docs/PRODUCT.md: Query), which only the side panel still shows.
	DeletedQueries(ctx context.Context) ([]QueryInfo, error)
}

// OrgObservableRow is one unique Observable of the Organization.
type OrgObservableRow struct {
	Type                domain.ObservableType
	Value               string
	Queries             int
	FirstSeen, LastSeen time.Time
	// FalsePositive: marked for the Organization, or by every Query that found it.
	FalsePositive bool
	// MatchesAsset: it matches an Asset (ADR-0021).
	MatchesAsset bool
}

// OrgObservableFacets count all Observables of the Organization per type, Found in bucket, Last observed bucket, and
// per Connector and Label (an Observable counts for each Connector / Label of the Queries that found it).
type OrgObservableFacets struct {
	Types              map[domain.ObservableType]int
	Found, LastSeen    map[string]int
	Connectors, Labels map[string]int
}

// QuerySighting is one Query's view of an Observable.
type QuerySighting struct {
	QueryID             string
	FirstSeen, LastSeen time.Time
	TimesSeen           int
	// LastRef is the Result the Query last saw the Observable in (domain.QueryObservableState.LastRef).
	LastRef string
}

// OrgObservableStore reads the Organization's unique Observables (adapters/clickhouse).
type OrgObservableStore interface {
	ListOrgObservables(ctx context.Context, orgID string, f domain.OrgObservableFilter) ([]OrgObservableRow, int, error)
	// OrgObservableFacets counts all Observables; connectors and labels map a Connector or Label to its Query ids.
	OrgObservableFacets(
		ctx context.Context,
		orgID string,
		now time.Time,
		connectors, labels map[string][]string,
		fp domain.FPFilter,
	) (OrgObservableFacets, error)
	// OrgFalsePositives counts the Organization's False positive Observables.
	OrgFalsePositives(ctx context.Context, orgID string) (int, error)
	// OrgAssetMatches counts the Organization's Observables that match an Asset, after the fp filter.
	// Only Observables whose type a Query that found them tracks count (trackedKeys: domain.TrackedKeys).
	OrgAssetMatches(ctx context.Context, orgID string, fp domain.FPFilter, trackedKeys []string) (int, error)
	// OrgObservable returns an Observable's first and last seen and the Queries that found it (found false when none).
	OrgObservable(
		ctx context.Context,
		orgID string,
		t domain.ObservableType,
		value string,
	) (row OrgObservableRow, queryIDs []string, found bool, err error)
	QuerySightings(
		ctx context.Context,
		orgID string,
		queryIDs []string,
		t domain.ObservableType,
		value string,
	) ([]QuerySighting, error)
}

// OrgObservableRequest is the Observables overview's request, as in its URL.
type OrgObservableRequest struct {
	Types, Connectors, Found, LastSeen, Labels, Q, Sort, FP, Asset string
	Page, PageSize                                                 int
}

// OrgObservablePage is one page of the Organization's Observables with facets over all of them.
type OrgObservablePage struct {
	Items                 []OrgObservableRow
	Page, PageSize, Total int
	// FalsePositives counts the Organization's False positives, whatever the fp filter.
	FalsePositives int
	// AssetMatches counts the Observables that match an Asset, after the fp filter only.
	AssetMatches int
	Facets       OrgObservableFacets
}

// ListOrgObservables lists the Organization's unique Observables for the Observables overview. Every signed-in user may
// read them.
type ListOrgObservables struct {
	Queries QueryDirectory
	Store   OrgObservableStore
	// Assets marks the Observables on the page that match an Asset (nil: none do).
	Assets AssetMatchReader
	Now    func() time.Time
}

// Handle returns domain.InvalidFieldError for bad input.
func (l ListOrgObservables) Handle(ctx context.Context, r OrgObservableRequest) (OrgObservablePage, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return OrgObservablePage{}, err
	}
	if r.Page, r.PageSize, err = checkPage(r.Page, r.PageSize); err != nil {
		return OrgObservablePage{}, err
	}
	f, connectors, labels, err := orgListFilter(r, l.Now())
	if err != nil {
		return OrgObservablePage{}, err
	}
	f.Limit, f.Offset = r.PageSize, (r.Page-1)*r.PageSize
	queries, err := l.Queries.Queries(ctx)
	if err != nil {
		return OrgObservablePage{}, err
	}
	byConnector, byLabel := queryGroups(queries)
	f.TrackedKeys = trackedKeysOf(queries)
	var listNothing bool
	f.QueriesAny, listNothing = queriesAny(connectors, labels, byConnector, byLabel)

	// Without filters (other than False positives) the total is the sum of the type facets, which count the same
	// Observables: no separate count.
	f.SkipTotal = len(f.Types) == 0 && len(f.LastSeen) == 0 && len(f.Found) == 0 && len(f.QueriesAny) == 0 &&
		f.Search == "" && !f.AssetMatch

	// The facets, the False positive count and the page are independent reads: run them at once.
	out := OrgObservablePage{Page: r.Page, PageSize: r.PageSize}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		out.Facets, err = l.Store.OrgObservableFacets(gctx, p.OrgID, f.Now, byConnector, byLabel, f.FP)
		return err
	})
	g.Go(func() (err error) {
		out.FalsePositives, err = l.Store.OrgFalsePositives(gctx, p.OrgID)
		return err
	})
	g.Go(func() (err error) {
		out.AssetMatches, err = l.Store.OrgAssetMatches(gctx, p.OrgID, f.FP, f.TrackedKeys)
		return err
	})
	if !listNothing {
		g.Go(func() (err error) {
			out.Items, out.Total, err = l.Store.ListOrgObservables(gctx, p.OrgID, f)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return OrgObservablePage{}, err
	}
	if f.SkipTotal {
		out.Total = 0
		for _, n := range out.Facets.Types {
			out.Total += n
		}
	}
	onPage := make([]domain.Observable, len(out.Items))
	for i, it := range out.Items {
		onPage[i] = domain.Observable{Type: it.Type, Value: it.Value}
	}
	matched, err := matchedOnPageTracked(ctx, l.Assets, p.OrgID, onPage, f.TrackedKeys)
	if err != nil {
		return OrgObservablePage{}, err
	}
	for i, it := range out.Items {
		out.Items[i].MatchesAsset = matched[domain.Key(it.Type, it.Value)]
	}
	return out, nil
}

// orgListFilter checks the Observables overview's filters (not its page); it returns the chosen Connectors and Labels,
// which queriesAny turns into Query ids.
func orgListFilter(
	r OrgObservableRequest,
	now time.Time,
) (f domain.OrgObservableFilter, connectors, labels []string, err error) {
	f.Now = now
	if f.Types, err = domain.ParseObservableTypes(r.Types, "/type"); err != nil {
		return f, nil, nil, err
	}
	if f.LastSeen, err = domain.ParseLastSeen(r.LastSeen); err != nil {
		return f, nil, nil, err
	}
	if f.Found, err = domain.ParseFound(r.Found); err != nil {
		return f, nil, nil, err
	}
	if connectors, err = domain.ParseConnectors(r.Connectors); err != nil {
		return f, nil, nil, err
	}
	if f.SortField, f.Descending, err = domain.ParseOrgSort(r.Sort); err != nil {
		return f, nil, nil, err
	}
	if f.Search = strings.TrimSpace(r.Q); len(f.Search) > 200 {
		return f, nil, nil, domain.InvalidFieldError{Field: "/q", Reason: "Search for at most 200 characters."}
	}
	// A search looks in exactly one type, so ClickHouse reads only that type's part of the sort key (org_id, type,
	// value).
	if f.Search != "" && len(f.Types) != 1 {
		return f, nil, nil, domain.InvalidFieldError{
			Field:  "/type",
			Reason: "Choose exactly one Observable type to search in.",
		}
	}
	if f.AssetMatch, err = domain.ParseAssetFilter(r.Asset); err != nil {
		return f, nil, nil, err
	}
	if f.FP, err = domain.ParseFPFilter(r.FP); err != nil {
		return f, nil, nil, err
	}
	return f, connectors, domain.ParseLabels(r.Labels), nil
}

// queryGroups maps each Connector and each Label to the ids of the Queries that have it.
func queryGroups(queries []QueryInfo) (byConnector, byLabel map[string][]string) {
	byConnector, byLabel = map[string][]string{}, map[string][]string{}
	for _, q := range queries {
		byConnector[q.Connector] = append(byConnector[q.Connector], q.ID)
		for _, lb := range q.Labels {
			byLabel[lb] = append(byLabel[lb], q.ID)
		}
	}
	return byConnector, byLabel
}

// queriesAny turns the chosen Connectors and Labels into one set of Query ids each (an Observable must be found by one
// Query of every set). none is true when a chosen Connector or Label has no Query: then no Observable matches.
func queriesAny(connectors, labels []string, byConnector, byLabel map[string][]string) (sets [][]string, none bool) {
	for _, group := range []struct {
		chosen []string
		ids    map[string][]string
	}{{connectors, byConnector}, {labels, byLabel}} {
		if len(group.chosen) == 0 {
			continue
		}
		var ids []string
		for _, c := range group.chosen {
			for _, id := range group.ids[c] {
				if !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
		}
		if len(ids) == 0 {
			none = true
		}
		sets = append(sets, ids)
	}
	return sets, none
}

// ObservableSightings is an Observable with the Queries that found it.
type ObservableSightings struct {
	Observable OrgObservableRow
	// OrgMark is the Organization-wide False positive mark, if any.
	OrgMark *domain.Mark
	Queries []QuerySightingInfo
	// PlatformLinks are its pages on the enabled Connectors' platforms that have one, whichever Queries found it.
	PlatformLinks []PlatformLink
	// Assets are the Assets it matches (ADR-0021).
	Assets []domain.MatchingAsset
}

// PlatformLink is an Observable's page on one Connector's platform.
type PlatformLink struct{ Connector, URL string }

// QuerySightingInfo is a sighting with the Query's name and Connector.
type QuerySightingInfo struct {
	QuerySighting
	Name, Connector string
	// Mark is the Query's own False positive mark, if any.
	Mark *domain.Mark
	// Deleted: shown faded and without a link; it does not count for the Observable (docs/PRODUCT.md: Query).
	Deleted bool
}

// PlatformLinks gives the address of an Observable's page on a Connector's platform (the Connector packages' links,
// wired in cmd: ADR-0015); "" when the platform has no page for it. ref is the Result a Query of that platform last
// saw it in; "" for the platform's general page for the Observable.
type PlatformLinks interface {
	ObservableURL(connector string, t domain.ObservableType, value, ref string) string
}

// EnabledConnectors lists the Connectors an Organization has enabled, in display order (the collection context,
// through its app layer).
type EnabledConnectors interface {
	EnabledConnectors(ctx context.Context, orgID string) ([]string, error)
}

// GetObservableSightings shows where one Observable was seen (the Observables overview's side panel). Every signed-in
// user may read it.
type GetObservableSightings struct {
	Queries QueryDirectory
	Store   OrgObservableStore
	Marks   MarkReader
	Names   UserNames
	// Links and Connectors may be nil: no platform links.
	Links      PlatformLinks
	Connectors EnabledConnectors
	// Assets may be nil: no matching Assets.
	Assets ObservableAssets
}

// Handle returns domain.ErrNotFound when no Query of the Organization found the Observable.
func (g GetObservableSightings) Handle(
	ctx context.Context,
	t domain.ObservableType,
	value string,
) (ObservableSightings, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return ObservableSightings{}, err
	}
	if !slices.Contains(domain.ObservableTypes, t) {
		return ObservableSightings{}, domain.InvalidFieldError{Field: "/type", Reason: "Unknown Observable type."}
	}
	row, ids, found, err := g.Store.OrgObservable(ctx, p.OrgID, t, value)
	if err != nil {
		return ObservableSightings{}, err
	}
	if !found {
		return ObservableSightings{}, domain.ErrNotFound
	}
	queries, err := g.Queries.Queries(ctx)
	if err != nil {
		return ObservableSightings{}, err
	}
	deleted, err := g.Queries.DeletedQueries(ctx)
	if err != nil {
		return ObservableSightings{}, err
	}
	info := map[string]QueryInfo{}
	for _, q := range queries {
		info[q.ID] = q
	}
	gone := map[string]bool{}
	row.Queries = 0
	for _, id := range ids {
		if _, ok := info[id]; ok {
			row.Queries++ // not deleted; a deleted one may still be listed until its removal job ran
		}
	}
	for _, q := range deleted {
		info[q.ID], gone[q.ID] = q, true
		if !slices.Contains(ids, q.ID) {
			ids = append(ids, q.ID) // their Observable rows no longer list them: look them up per Query
		}
	}
	sightings, err := g.Store.QuerySightings(ctx, p.OrgID, ids, t, value)
	if err != nil {
		return ObservableSightings{}, err
	}
	mine, err := g.Marks.CurrentMarks(ctx, p.OrgID, []domain.Observable{{Type: t, Value: value}})
	if err != nil {
		return ObservableSightings{}, err
	}
	if mine, err = withNames(ctx, g.Names, p.OrgID, mine); err != nil {
		return ObservableSightings{}, err
	}
	byQuery := map[string]domain.Mark{}
	out := ObservableSightings{Observable: row}
	for _, m := range mine {
		if m.Scope == domain.ScopeOrg {
			out.OrgMark = &m
		} else {
			byQuery[m.QueryID] = m
		}
	}
	for _, s := range sightings {
		if q, ok := info[s.QueryID]; ok {
			item := QuerySightingInfo{QuerySighting: s, Name: q.Name, Connector: q.Connector, Deleted: gone[s.QueryID]}
			if m, ok := byQuery[s.QueryID]; ok {
				item.Mark = &m
			}
			out.Queries = append(out.Queries, item)
		}
	}
	// As in the overview: every Query that found it and is not deleted marked it.
	allMarked, counted := true, 0
	for _, q := range out.Queries {
		if !q.Deleted {
			counted++
			allMarked = allMarked && q.Mark != nil
		}
	}
	allMarked = allMarked && counted > 0
	out.Observable.FalsePositive = out.OrgMark != nil || allMarked
	slices.SortFunc(out.Queries, func(a, b QuerySightingInfo) int { return b.LastSeen.Compare(a.LastSeen) })
	if out.PlatformLinks, err = g.platformLinks(ctx, p.OrgID, t, value); err != nil {
		return ObservableSightings{}, err
	}
	// Only when a Query that found it (not deleted) tracks its type does it match an Asset (ADR-0021).
	tracked := false
	for _, s := range out.Queries {
		tracked = tracked || (!s.Deleted && slices.Contains(info[s.QueryID].TrackedTypes, string(t)))
	}
	if g.Assets != nil && tracked {
		if out.Assets, err = g.Assets.MatchingAssets(
			ctx,
			p.OrgID,
			domain.Observable{Type: t, Value: value},
		); err != nil {
			return ObservableSightings{}, err
		}
	}
	return out, nil
}

// platformLinks returns the Observable's general page on each enabled Connector's platform that has one (no ref:
// the same link whoever found it; docs/PRODUCT.md: Observable).
func (g GetObservableSightings) platformLinks(
	ctx context.Context,
	orgID string,
	t domain.ObservableType,
	value string,
) ([]PlatformLink, error) {
	if g.Links == nil || g.Connectors == nil {
		return nil, nil
	}
	enabled, err := g.Connectors.EnabledConnectors(ctx, orgID)
	if err != nil {
		return nil, err
	}
	var out []PlatformLink
	for _, c := range enabled {
		if u := g.Links.ObservableURL(c, t, value, ""); u != "" {
			out = append(out, PlatformLink{Connector: c, URL: u})
		}
	}
	return out, nil
}
