package ports

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/intelcron/intelcron/internal/intel/app/command"
	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// HTTP implements the intel operations of the generated StrictServerInterface.
type HTTP struct {
	QueryObservables query.ListQueryObservables
	Mark             command.MarkFalsePositives
	Unmark           command.UnmarkFalsePositives
	OrgObservables   query.ListOrgObservables
	Sightings        query.GetObservableSightings
	ViewObservables  query.ListViewObservables
	ViewSummary      query.GetViewSummary
	ViewTrend        query.GetViewTrend
	ExportQuery      query.ExportQueryObservables
	ExportView       query.ExportViewObservables
	ExportOrg        query.ExportOrgObservables
	AssetMatches     query.AssetMatches
}

// Display labels for the facets (docs/PRODUCT.md: Observable; the Observables tab's Last seen filter).
var (
	typeLabels = map[domain.ObservableType]string{
		domain.IP:     "IP",
		domain.Domain: "Domain",
		domain.URL:    "URL",
		domain.Hash:   "Hash",
		domain.ASN:    "ASN",
		domain.Port:   "Port/service",
	}
	lastSeenLabels = map[string]string{
		domain.LastSeen24h:   "Last 24 hours",
		domain.LastSeen7d:    "1–7 days ago",
		domain.LastSeen30d:   "7–30 days ago",
		domain.LastSeenOlder: "Over 30 days ago",
	}
)

// ListQueryObservables handles GET /api/v1/queries/{queryId}/observables.
func (h HTTP) ListQueryObservables(
	ctx context.Context,
	req gen.ListQueryObservablesRequestObject,
) (gen.ListQueryObservablesResponseObject, error) {
	p := req.Params
	r := query.ObservableListRequest{
		AllTypes: p.Show != nil && *p.Show == gen.ListQueryObservablesParamsShowAll,
		Types:    deref(p.Type), LastSeen: deref(p.LastSeen), Q: deref(p.Q), Sort: deref(p.Sort),
	}
	if p.Fp != nil {
		r.FP = string(*p.Fp)
	}
	if p.Asset != nil {
		r.Asset = string(*p.Asset)
	}
	r.Page, r.PageSize = pageOf(p.Page), pageOf(p.PageSize)
	res, err := h.QueryObservables.Handle(ctx, req.QueryID.String(), r)
	if pr, ok := invalid(err); ok {
		return gen.ListQueryObservables400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.ListQueryObservables404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Query."),
		), nil
	case err != nil:
		return nil, err
	}
	out := gen.ListQueryObservables200JSONResponse{
		Page:           res.Page,
		PageSize:       res.PageSize,
		Total:          res.Total,
		FalsePositives: res.FalsePositives,
		AssetMatches:   res.AssetMatches,
		Items:          make([]gen.QueryObservable, len(res.Items)),
	}
	for i, observable := range res.Items {
		out.Items[i] = gen.QueryObservable{
			Type:          gen.ObservableType(observable.Type),
			Value:         observable.Value,
			FirstSeen:     observable.FirstSeen.UTC(),
			LastSeen:      observable.LastSeen.UTC(),
			TimesSeen:     observable.TimesSeen,
			FalsePositive: toMark(observable.FalsePositive),
			MatchesAsset:  observable.MatchesAsset,
		}
	}
	out.Facets.Types = typeFacets(res.Facets.Types)
	out.Facets.LastSeen = []gen.FacetValue{}
	for _, b := range domain.LastSeenBuckets {
		if n := res.Facets.LastSeen[b]; n > 0 {
			out.Facets.LastSeen = append(
				out.Facets.LastSeen,
				gen.FacetValue{Value: b, Label: lastSeenLabels[b], Count: n},
			)
		}
	}
	return out, nil
}

// ListOrgObservables handles GET /api/v1/observables.
func (h HTTP) ListOrgObservables(
	ctx context.Context,
	req gen.ListOrgObservablesRequestObject,
) (gen.ListOrgObservablesResponseObject, error) {
	p := req.Params
	r := query.OrgObservableRequest{
		Types: deref(p.Type), Connectors: deref(p.Connector), Found: deref(p.Found), LastSeen: deref(p.LastSeen),
		Labels: deref(p.Label), Q: deref(p.Q), Sort: deref(p.Sort), Page: pageOf(p.Page), PageSize: pageOf(p.PageSize),
	}
	if p.Fp != nil {
		r.FP = string(*p.Fp)
	}
	if p.Asset != nil {
		r.Asset = string(*p.Asset)
	}
	res, err := h.OrgObservables.Handle(ctx, r)
	if pr, ok := invalid(err); ok {
		return gen.ListOrgObservables400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if err != nil {
		return nil, err
	}
	out := gen.ListOrgObservables200JSONResponse{
		Page:           res.Page,
		PageSize:       res.PageSize,
		Total:          res.Total,
		FalsePositives: res.FalsePositives,
		AssetMatches:   res.AssetMatches,
		Items:          make([]gen.OrgObservable, len(res.Items)),
	}
	for i, observable := range res.Items {
		out.Items[i] = gen.OrgObservable{
			Type:          gen.ObservableType(observable.Type),
			Value:         observable.Value,
			Queries:       observable.Queries,
			FirstSeen:     observable.FirstSeen.UTC(),
			LastSeen:      observable.LastSeen.UTC(),
			FalsePositive: observable.FalsePositive,
			MatchesAsset:  observable.MatchesAsset,
		}
	}
	f := res.Facets
	out.Facets.Types = typeFacets(f.Types)
	out.Facets.Found = ordered(domain.FoundBuckets, f.Found, foundLabels)
	out.Facets.LastSeen = ordered(domain.LastSeenBuckets, f.LastSeen, lastSeenLabels)
	out.Facets.Connectors = ordered(domain.Connectors, f.Connectors, connectorLabels)
	labels := make([]string, 0, len(f.Labels))
	for l := range f.Labels {
		labels = append(labels, l)
	}
	slices.SortFunc(labels, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	out.Facets.Labels = ordered(labels, f.Labels, nil)
	return out, nil
}

// GetObservableSightings handles GET /api/v1/observable-sightings.
func (h HTTP) GetObservableSightings(
	ctx context.Context,
	req gen.GetObservableSightingsRequestObject,
) (gen.GetObservableSightingsResponseObject, error) {
	res, err := h.Sightings.Handle(ctx, domain.ObservableType(req.Params.Type), req.Params.Value)
	if pr, ok := invalid(err); ok {
		return gen.GetObservableSightings400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if errors.Is(err, domain.ErrNotFound) {
		return gen.GetObservableSightings404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No Query of your Organization found this Observable."),
		), nil
	}
	if err != nil {
		return nil, err
	}
	out := gen.GetObservableSightings200JSONResponse{
		Type:          gen.ObservableType(res.Observable.Type),
		Value:         res.Observable.Value,
		FirstSeen:     res.Observable.FirstSeen.UTC(),
		LastSeen:      res.Observable.LastSeen.UTC(),
		FalsePositive: toMark(res.OrgMark),
	}
	out.Queries = make([]struct {
		Connector     gen.ConnectorID        `json:"connector"`
		Deleted       bool                   `json:"deleted"`
		FalsePositive *gen.FalsePositiveMark `json:"falsePositive,omitempty"`
		FirstSeen     time.Time              `json:"firstSeen"`
		ID            openapi_types.UUID     `json:"id"`
		LastSeen      time.Time              `json:"lastSeen"`
		Name          string                 `json:"name"`
		TimesSeen     int                    `json:"timesSeen"`
	}, len(res.Queries))
	for i, q := range res.Queries {
		o := &out.Queries[i]
		o.ID = idOf(q.QueryID)
		o.Name, o.Connector, o.TimesSeen = q.Name, gen.ConnectorID(q.Connector), q.TimesSeen
		o.FirstSeen, o.LastSeen = q.FirstSeen.UTC(), q.LastSeen.UTC()
		o.FalsePositive = toMark(q.Mark)
		o.Deleted = q.Deleted
	}
	out.PlatformLinks = make([]struct {
		Connector gen.ConnectorID `json:"connector"`
		URL       string          `json:"url"`
	}, len(res.PlatformLinks))
	for i, l := range res.PlatformLinks {
		out.PlatformLinks[i].Connector, out.PlatformLinks[i].URL = gen.ConnectorID(l.Connector), l.URL
	}
	out.Assets = make([]gen.MatchingAsset, len(res.Assets))
	for i, a := range res.Assets {
		out.Assets[i] = gen.MatchingAsset{
			ID:           idOf(a.ID),
			Type:         gen.AssetType(a.Type),
			Value:        a.Value,
			Organization: a.Organization,
			Silenced:     a.Silenced,
		}
	}
	return out, nil
}

var (
	foundLabels = map[string]string{
		domain.Found1:       "1 Query",
		domain.Found2to3:    "2–3 Queries",
		domain.Found4OrMore: "4 or more Queries",
	}
	connectorLabels = map[string]string{
		"shodan":     "Shodan",
		"censys":     "Censys",
		"urlscan":    "urlscan",
		"virustotal": "VirusTotal",
	}
)

// typeFacets lists the Observable types with a count, in display order.
func typeFacets(counts map[domain.ObservableType]int) []gen.FacetValue {
	out := []gen.FacetValue{}
	for _, t := range domain.ObservableTypes {
		if n := counts[t]; n > 0 {
			out = append(out, gen.FacetValue{Value: string(t), Label: typeLabels[t], Count: n})
		}
	}
	return out
}

// ordered lists the values with a count, in the given order; labels default to the value.
func ordered(values []string, counts map[string]int, labels map[string]string) []gen.FacetValue {
	out := []gen.FacetValue{}
	for _, v := range values {
		if n := counts[v]; n > 0 {
			label := v
			if l, ok := labels[v]; ok {
				label = l
			}
			out = append(out, gen.FacetValue{Value: v, Label: label, Count: n})
		}
	}
	return out
}

// invalid turns a domain.InvalidFieldError into a 400 problem with a pointer (ADR-0009).
func invalid(err error) (gen.ProblemApplicationProblemPlusJSONResponse, bool) {
	var e domain.InvalidFieldError
	if !errors.As(err, &e) {
		return gen.ProblemApplicationProblemPlusJSONResponse{}, false
	}
	pr := problem(http.StatusBadRequest, e.Reason)
	pr.Errors = &[]struct {
		Detail  string `json:"detail"`
		Pointer string `json:"pointer"`
	}{{Pointer: e.Field, Detail: e.Reason}}
	return gen.ProblemApplicationProblemPlusJSONResponse(pr), true
}

// pageOf turns an optional page or page size into the use case's value (0 = default, -1 = invalid).
func pageOf(v *int) int {
	if v == nil {
		return 0
	}
	if *v == 0 {
		return -1
	}
	return *v
}

// MarkFalsePositives handles POST /api/v1/queries/{queryId}/false-positives.
func (h HTTP) MarkFalsePositives(
	ctx context.Context,
	req gen.MarkFalsePositivesRequestObject,
) (gen.MarkFalsePositivesResponseObject, error) {
	if req.Body == nil {
		return gen.MarkFalsePositives400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the Observables and a reason."),
			),
		}, nil
	}
	b := req.Body
	r := domain.MarkRequest{
		Observables: observablesOf(b.Observables),
		Reason:      domain.FPReason(b.Reason),
		Note:        deref(b.Note),
	}
	if b.Scope != nil {
		r.Scope = domain.FPScope(*b.Scope)
	}
	err := h.Mark.Handle(ctx, req.QueryID.String(), r)
	if pr, ok := invalid(err); ok {
		return gen.MarkFalsePositives400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.MarkFalsePositives404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Query."),
		), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.MarkFalsePositives403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only the Query's author or an Admin can mark its Observables."),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.MarkFalsePositives204Response{}, nil
}

// UnmarkFalsePositives handles POST /api/v1/queries/{queryId}/false-positives/remove.
func (h HTTP) UnmarkFalsePositives(
	ctx context.Context,
	req gen.UnmarkFalsePositivesRequestObject,
) (gen.UnmarkFalsePositivesResponseObject, error) {
	if req.Body == nil {
		return gen.UnmarkFalsePositives400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the Observables."),
			),
		}, nil
	}
	err := h.Unmark.Handle(ctx, req.QueryID.String(), observablesOf(req.Body.Observables))
	if pr, ok := invalid(err); ok {
		return gen.UnmarkFalsePositives400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.UnmarkFalsePositives404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Query."),
		), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.UnmarkFalsePositives403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only the Query's author or an Admin can remove its False positive marks."),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.UnmarkFalsePositives204Response{}, nil
}

func observablesOf(refs []gen.ObservableRef) []domain.Observable {
	out := make([]domain.Observable, len(refs))
	for i, r := range refs {
		out[i] = domain.Observable{Type: domain.ObservableType(r.Type), Value: r.Value}
	}
	return out
}

func toMark(m *domain.Mark) *gen.FalsePositiveMark {
	if m == nil {
		return nil
	}
	out := &gen.FalsePositiveMark{
		Scope:  gen.FalsePositiveScope(m.Scope),
		Reason: gen.FalsePositiveReason(m.Reason),
		At:     m.At.UTC(),
	}
	out.By.ID = idOf(m.By)
	out.By.DisplayName = m.ByName
	if m.Note != "" {
		n := m.Note
		out.Note = &n
	}
	if m.QueryID != "" {
		id := idOf(m.QueryID)
		out.QueryID = &id
	}
	return out
}

// idOf turns an id from the app layer into a UUID. The ids come from the databases as canonical UUIDs, so they
// always parse; an empty id (none) gives the zero UUID.
func idOf(s string) uuid.UUID {
	id, _ := uuid.Parse(s)
	return id
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func problem(status int, detail string) gen.Problem {
	return gen.Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: &detail}
}
