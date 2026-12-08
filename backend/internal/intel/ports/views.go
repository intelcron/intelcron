package ports

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// foundLabelsView label the Found by facet of a Unified view's Observables.
var foundLabelsView = map[string]string{domain.FoundSeveral: "Several Queries", domain.FoundOne: "Only one Query"}

// ListViewObservables handles GET /api/v1/unified-views/{viewId}/observables.
func (h HTTP) ListViewObservables(
	ctx context.Context,
	req gen.ListViewObservablesRequestObject,
) (gen.ListViewObservablesResponseObject, error) {
	p := req.Params
	r := query.ViewObservableRequest{
		AllTypes:   p.Show != nil && *p.Show == gen.ListViewObservablesParamsShowAll,
		Types:      deref(p.Type),
		Connectors: deref(p.Connector),
		Found:      deref(p.Found),
		Q:          deref(p.Q),
		Sort:       deref(p.Sort),
	}
	if p.Fp != nil {
		r.FP = string(*p.Fp)
	}
	if p.Page != nil {
		r.Page = *p.Page
		if r.Page == 0 {
			r.Page = -1
		}
	}
	if p.PageSize != nil {
		r.PageSize = *p.PageSize
		if r.PageSize == 0 {
			r.PageSize = -1
		}
	}
	res, err := h.ViewObservables.Handle(ctx, req.ViewID.String(), r)
	var invalid domain.InvalidFieldError
	switch {
	case errors.As(err, &invalid):
		pr := problem(http.StatusBadRequest, invalid.Reason)
		pr.Errors = &[]struct {
			Detail  string `json:"detail"`
			Pointer string `json:"pointer"`
		}{{Pointer: invalid.Field, Detail: invalid.Reason}}
		return gen.ListViewObservables400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(pr),
		}, nil
	case errors.Is(err, domain.ErrNotFound):
		return gen.ListViewObservables404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Unified view."),
		), nil
	case err != nil:
		return nil, err
	}
	members := map[string]gen.ViewObservableQuery{}
	for _, m := range res.Members {
		ref := gen.ViewObservableQuery{Name: m.Name, Connector: gen.ConnectorID(m.Connector)}
		ref.ID, _ = uuid.Parse(m.QueryID)
		members[m.QueryID] = ref
	}
	out := gen.ListViewObservables200JSONResponse{
		Page:           res.Page,
		PageSize:       res.PageSize,
		Total:          res.Total,
		FalsePositives: res.FalsePositives,
		Items:          make([]gen.ViewObservable, len(res.Items)),
	}
	for i, observable := range res.Items {
		item := gen.ViewObservable{
			Type:          gen.ObservableType(observable.Type),
			Value:         observable.Value,
			FirstSeen:     observable.FirstSeen.UTC(),
			LastSeen:      observable.LastSeen.UTC(),
			FalsePositive: observable.FalsePositive,
			FirstFoundBy:  members[observable.FirstFoundBy],
			FoundBy:       []gen.ViewObservableQuery{},
		}
		for _, m := range res.Members { // in the members' order (by name)
			for _, id := range observable.FoundBy {
				if id == m.QueryID {
					item.FoundBy = append(item.FoundBy, members[id])
				}
			}
		}
		out.Items[i] = item
	}
	out.Facets.Types = []gen.FacetValue{}
	for _, t := range domain.ObservableTypes {
		if n := res.Facets.Types[t]; n > 0 {
			out.Facets.Types = append(
				out.Facets.Types,
				gen.FacetValue{Value: string(t), Label: typeLabels[t], Count: n},
			)
		}
	}
	out.Facets.Connectors = []gen.FacetValue{}
	for _, c := range domain.Connectors {
		if n := res.Facets.Connectors[c]; n > 0 {
			out.Facets.Connectors = append(
				out.Facets.Connectors,
				gen.FacetValue{Value: c, Label: connectorLabels[c], Count: n},
			)
		}
	}
	out.Facets.Found = []gen.FacetValue{}
	for _, f := range []string{domain.FoundSeveral, domain.FoundOne} {
		if n := res.Facets.Found[f]; n > 0 {
			out.Facets.Found = append(out.Facets.Found, gen.FacetValue{Value: f, Label: foundLabelsView[f], Count: n})
		}
	}
	return out, nil
}

// GetViewSummary handles GET /api/v1/unified-views/{viewId}/summary.
func (h HTTP) GetViewSummary(
	ctx context.Context,
	req gen.GetViewSummaryRequestObject,
) (gen.GetViewSummaryResponseObject, error) {
	res, err := h.ViewSummary.Handle(ctx, req.ViewID.String())
	if errors.Is(err, domain.ErrNotFound) {
		return gen.GetViewSummary404ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusNotFound, "No such Unified view."),
			),
		}, nil
	}
	if err != nil {
		return nil, err
	}
	out := gen.GetViewSummary200JSONResponse{
		Distinct:         res.Distinct,
		OverlapPct:       res.OverlapPct,
		NewObservables7D: res.New7d,
	}
	out.Members = make([]struct {
		Found  int                     `json:"found"`
		Query  gen.ViewObservableQuery `json:"query"`
		Unique int                     `json:"unique"`
	}, len(res.Members))
	for i, m := range res.Members {
		out.Members[i].Found, out.Members[i].Unique = m.Found, m.Unique
		out.Members[i].Query = gen.ViewObservableQuery{
			Name:      m.Member.Name,
			Connector: gen.ConnectorID(m.Member.Connector),
		}
		out.Members[i].Query.ID, _ = uuid.Parse(m.Member.QueryID)
	}
	return out, nil
}

// GetViewTrend handles GET /api/v1/unified-views/{viewId}/trend.
func (h HTTP) GetViewTrend(
	ctx context.Context,
	req gen.GetViewTrendRequestObject,
) (gen.GetViewTrendResponseObject, error) {
	days, err := h.ViewTrend.Handle(ctx, req.ViewID.String(), req.Params.From.String(), req.Params.To.String())
	var invalid domain.InvalidFieldError
	switch {
	case errors.As(err, &invalid):
		pr := problem(http.StatusBadRequest, invalid.Reason)
		pr.Errors = &[]struct {
			Detail  string `json:"detail"`
			Pointer string `json:"pointer"`
		}{{Pointer: invalid.Field, Detail: invalid.Reason}}
		return gen.GetViewTrend400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(pr),
		}, nil
	case errors.Is(err, domain.ErrNotFound):
		return gen.GetViewTrend404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Unified view."),
		), nil
	case err != nil:
		return nil, err
	}
	out := gen.GetViewTrend200JSONResponse{Days: make([]struct {
		Date     openapi_types.Date `json:"date"`
		Distinct int                `json:"distinct"`
		New      int                `json:"new"`
	}, len(days))}
	for i, d := range days {
		t, _ := time.Parse(time.DateOnly, d.Date)
		out.Days[i].Date = openapi_types.Date{Time: t}
		out.Days[i].Distinct, out.Days[i].New = d.Distinct, d.New
	}
	return out, nil
}
