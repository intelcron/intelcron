package ports

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/intelcron/intelcron/internal/monitoring/app/query"
	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// ListUnifiedViews handles GET /api/v1/unified-views.
func (h HTTP) ListUnifiedViews(
	ctx context.Context,
	req gen.ListUnifiedViewsRequestObject,
) (gen.ListUnifiedViewsResponseObject, error) {
	p := req.Params
	f := query.ViewFilter{Connectors: csv(p.Connector), Authors: csv(p.Author), Search: deref(p.Q)}
	if p.Page != nil {
		f.Page = *p.Page
		if f.Page == 0 {
			f.Page = -1
		}
	}
	if p.PageSize != nil {
		f.PageSize = *p.PageSize
		if f.PageSize == 0 {
			f.PageSize = -1
		}
	}
	res, err := h.Views.Handle(ctx, f)
	if pr, ok := invalidField(err); ok {
		return gen.ListUnifiedViews400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if err != nil {
		return nil, err
	}
	out := gen.ListUnifiedViews200JSONResponse{
		Page:     res.Page,
		PageSize: res.PageSize,
		Total:    res.Total,
		Items:    make([]gen.UnifiedView, len(res.Items)),
	}
	for i, v := range res.Items {
		out.Items[i] = toView(v)
	}
	out.Facets.Connectors, out.Facets.Authors = facets(res.Facets.Connectors), facets(res.Facets.Authors)
	return out, nil
}

// CreateUnifiedView handles POST /api/v1/unified-views.
func (h HTTP) CreateUnifiedView(
	ctx context.Context,
	req gen.CreateUnifiedViewRequestObject,
) (gen.CreateUnifiedViewResponseObject, error) {
	if req.Body == nil {
		return gen.CreateUnifiedView400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the Unified view."),
			),
		}, nil
	}
	v := domain.NewUnifiedView{Name: req.Body.Name}
	if req.Body.Description != nil {
		v.Description = *req.Body.Description
	}
	for _, id := range req.Body.QueryIds {
		v.QueryIDs = append(v.QueryIDs, id.String())
	}
	if req.Body.FolderID != nil {
		v.FolderID = req.Body.FolderID.String()
	}
	id, err := h.NewView.Handle(ctx, v)
	if pr, ok := invalidField(err); ok {
		return gen.CreateUnifiedView400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if errors.Is(err, auth.ErrForbidden) {
		return gen.CreateUnifiedView403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, "Only Analysts and Admins create Unified views."),
		), nil
	}
	if err != nil {
		return nil, err
	}
	full, err := h.View.Handle(ctx, id) // with its members and the author's name
	if err != nil {
		return nil, err
	}
	return gen.CreateUnifiedView201JSONResponse(toView(full)), nil
}

// GetUnifiedView handles GET /api/v1/unified-views/{viewId}.
func (h HTTP) GetUnifiedView(
	ctx context.Context,
	req gen.GetUnifiedViewRequestObject,
) (gen.GetUnifiedViewResponseObject, error) {
	v, err := h.View.Handle(ctx, req.ViewID.String())
	if errors.Is(err, domain.ErrNotFound) {
		return gen.GetUnifiedView404ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusNotFound, "No such Unified view."),
			),
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.GetUnifiedView200JSONResponse{
		Body:    toView(v),
		Headers: gen.GetUnifiedView200ResponseHeaders{ETag: viewETag(v)},
	}, nil
}

// UpdateUnifiedView handles PATCH /api/v1/unified-views/{viewId}: rename, change the description or move to another
// Folder.
func (h HTTP) UpdateUnifiedView(
	ctx context.Context,
	req gen.UpdateUnifiedViewRequestObject,
) (gen.UpdateUnifiedViewResponseObject, error) {
	if req.Params.IfMatch == nil || strings.TrimSpace(*req.Params.IfMatch) == "" {
		return gen.UpdateUnifiedView428ApplicationProblemPlusJSONResponse(
			problem(http.StatusPreconditionRequired, "Send If-Match with the Unified view's ETag."),
		), nil
	}
	if req.Body == nil {
		return gen.UpdateUnifiedView400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the changes."),
			),
		}, nil
	}
	err := h.EditView.Handle(
		ctx,
		req.ViewID.String(),
		versionOf(*req.Params.IfMatch),
		domain.ViewChange{Name: req.Body.Name, Description: req.Body.Description, FolderID: req.Body.FolderID},
	)
	if pr, ok := invalidField(err); ok {
		return gen.UpdateUnifiedView400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.UpdateUnifiedView404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Unified view."),
		), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.UpdateUnifiedView403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, viewForbidden),
		), nil
	case errors.Is(err, domain.ErrVersionMismatch):
		return gen.UpdateUnifiedView412ApplicationProblemPlusJSONResponse(
			problem(
				http.StatusPreconditionFailed,
				"This Unified view was changed meanwhile. Reload to see the latest version.",
			),
		), nil
	case err != nil:
		return nil, err
	}
	v, err := h.View.Handle(ctx, req.ViewID.String())
	if err != nil {
		return nil, err
	}
	return gen.UpdateUnifiedView200JSONResponse{
		Body:    toView(v),
		Headers: gen.UpdateUnifiedView200ResponseHeaders{ETag: viewETag(v)},
	}, nil
}

// AddViewMembers handles POST /api/v1/unified-views/{viewId}/members.
func (h HTTP) AddViewMembers(
	ctx context.Context,
	req gen.AddViewMembersRequestObject,
) (gen.AddViewMembersResponseObject, error) {
	if req.Body == nil {
		return gen.AddViewMembers400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the Queries to add."),
			),
		}, nil
	}
	ids := make([]string, len(req.Body.QueryIds))
	for i, id := range req.Body.QueryIds {
		ids[i] = id.String()
	}
	err := h.AddMembers.Handle(ctx, req.ViewID.String(), ids)
	if pr, ok := invalidField(err); ok {
		return gen.AddViewMembers400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.AddViewMembers404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Unified view."),
		), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.AddViewMembers403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, viewForbidden),
		), nil
	case err != nil:
		return nil, err
	}
	v, err := h.View.Handle(ctx, req.ViewID.String())
	if err != nil {
		return nil, err
	}
	return gen.AddViewMembers200JSONResponse{
		Body:    toView(v),
		Headers: gen.AddViewMembers200ResponseHeaders{ETag: viewETag(v)},
	}, nil
}

// RemoveViewMember handles DELETE /api/v1/unified-views/{viewId}/members/{queryId}.
func (h HTTP) RemoveViewMember(
	ctx context.Context,
	req gen.RemoveViewMemberRequestObject,
) (gen.RemoveViewMemberResponseObject, error) {
	err := h.RemoveMember.Handle(ctx, req.ViewID.String(), req.QueryID.String())
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.RemoveViewMember404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Unified view, or the Query is not in it."),
		), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.RemoveViewMember403ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusForbidden, viewForbidden),
			),
		}, nil
	case errors.Is(err, domain.ErrTooFewMembers):
		return gen.RemoveViewMember409ApplicationProblemPlusJSONResponse(
			problem(http.StatusConflict, "A Unified view needs at least 2 Queries. Add another Query first."),
		), nil
	case err != nil:
		return nil, err
	}
	v, err := h.View.Handle(ctx, req.ViewID.String())
	if err != nil {
		return nil, err
	}
	return gen.RemoveViewMember200JSONResponse{
		Body:    toView(v),
		Headers: gen.RemoveViewMember200ResponseHeaders{ETag: viewETag(v)},
	}, nil
}

// DeleteUnifiedView handles DELETE /api/v1/unified-views/{viewId}.
func (h HTTP) DeleteUnifiedView(
	ctx context.Context,
	req gen.DeleteUnifiedViewRequestObject,
) (gen.DeleteUnifiedViewResponseObject, error) {
	err := h.DeleteView.Handle(ctx, req.ViewID.String())
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.DeleteUnifiedView404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Unified view."),
		), nil
	case errors.Is(err, auth.ErrForbidden):
		return gen.DeleteUnifiedView403ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusForbidden, viewForbidden),
			),
		}, nil
	case err != nil:
		return nil, err
	}
	return gen.DeleteUnifiedView204Response{}, nil
}

const viewForbidden = "Only the Unified view's author or an Admin can change it."

// viewETag is a Unified view's version as a strong HTTP entity tag.
func viewETag(v domain.UnifiedView) *string {
	e := `"` + v.Version() + `"`
	return &e
}

func toView(v domain.UnifiedView) gen.UnifiedView {
	out := gen.UnifiedView{
		Name:        v.Name,
		Description: v.Description,
		FolderID:    optionalID(v.FolderID),
		CreatedAt:   v.CreatedAt.UTC(),
		UpdatedAt:   v.UpdatedAt.UTC(),
		Members:     make([]gen.UnifiedViewMember, len(v.Members)),
		Connectors:  []gen.ConnectorID{},
	}
	out.ID, _ = uuid.Parse(v.ID)
	out.Author.ID, _ = uuid.Parse(v.AuthorID)
	out.Author.DisplayName = v.AuthorName
	for i, m := range v.Members {
		types := make([]gen.ObservableType, len(m.TrackedTypes))
		for j, t := range m.TrackedTypes {
			types[j] = gen.ObservableType(t)
		}
		out.Members[i] = gen.UnifiedViewMember{
			Name: m.Name, Connector: gen.ConnectorID(m.Connector), Status: gen.QueryStatus(m.Status),
			TrackedTypes: types, AddedAt: m.AddedAt.UTC(),
		}
		out.Members[i].ID, _ = uuid.Parse(m.QueryID)
	}
	for _, c := range v.Connectors() {
		out.Connectors = append(out.Connectors, gen.ConnectorID(c))
	}
	if v.ObservableCounts != nil {
		out.ObservableCounts = &struct {
			Distinct   int `json:"distinct"`
			OverlapPct int `json:"overlapPct"`
		}{Distinct: v.ObservableCounts.Distinct, OverlapPct: v.ObservableCounts.OverlapPct}
	}
	return out
}

// viewRefs is the tree's views part.
func viewRefs(refs []query.ViewRef) []struct {
	FolderID *openapi_types.UUID `json:"folderId"`
	ID       openapi_types.UUID  `json:"id"`
	Name     string              `json:"name"`
} {
	out := make([]struct {
		FolderID *openapi_types.UUID `json:"folderId"`
		ID       openapi_types.UUID  `json:"id"`
		Name     string              `json:"name"`
	}, len(refs))
	for i, r := range refs {
		out[i].ID, _ = uuid.Parse(r.ID)
		out[i].Name, out[i].FolderID = r.Name, optionalID(r.FolderID)
	}
	return out
}

// ListViewEvents handles GET /api/v1/unified-views/{viewId}/events.
func (h HTTP) ListViewEvents(
	ctx context.Context,
	req gen.ListViewEventsRequestObject,
) (gen.ListViewEventsResponseObject, error) {
	events, err := h.ViewEvents.Handle(ctx, req.ViewID.String())
	if errors.Is(err, domain.ErrNotFound) {
		return gen.ListViewEvents404ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusNotFound, "No such Unified view."),
			),
		}, nil
	}
	if err != nil {
		return nil, err
	}
	out := gen.ListViewEvents200JSONResponse{}
	out.Items = make([]struct {
		Event gen.Event               `json:"event"`
		Query gen.ViewObservableQuery `json:"query"`
	}, len(events))
	for i, e := range events {
		out.Items[i].Event = toEvent(e.Event)
		out.Items[i].Query = gen.ViewObservableQuery{
			Name:      e.Member.Name,
			Connector: gen.ConnectorID(e.Member.Connector),
		}
		out.Items[i].Query.ID, _ = uuid.Parse(e.Member.QueryID)
	}
	return out, nil
}
