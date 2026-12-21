package ports

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

const assetsForbidden = "Only Analysts and Admins manage Assets."

// ListAssets handles GET /api/v1/assets.
func (h HTTP) ListAssets(ctx context.Context, req gen.ListAssetsRequestObject) (gen.ListAssetsResponseObject, error) {
	p := req.Params
	f := assetFilter(gen.ExportAssetsParams{
		Type: p.Type, Organization: p.Organization, Label: p.Label, Silenced: p.Silenced, Q: p.Q, Sort: p.Sort,
	})
	f.Page, f.PageSize = sentOrUnset(p.Page), sentOrUnset(p.PageSize)
	page, err := h.Assets.Handle(ctx, f)
	if pr, ok := invalid(err); ok {
		return gen.ListAssets400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	if err != nil {
		return nil, err
	}
	out := gen.ListAssets200JSONResponse{
		Items:           make([]gen.Asset, len(page.Items)),
		Page:            page.Page,
		PageSize:        page.PageSize,
		Total:           page.Total,
		MatchingPending: page.MatchingPending,
	}
	for i, a := range page.Items {
		out.Items[i] = toAsset(a, page.Names)
		out.Items[i].Matches = &page.Items[i].Matches
	}
	out.Facets.Types = toFacets(page.Types, assetTypeLabel)
	out.Facets.Organizations = toFacets(page.Organizations, nil)
	out.Facets.Labels = toFacets(page.Labels, nil)
	out.Facets.Silenced = toFacets(page.Silenced, func(v string) string {
		if v == "true" {
			return "Silenced"
		}
		return "Not silenced"
	})
	return out, nil
}

// assetFilter is the filter, search and sort of an Asset list or export (the same query parameters).
func assetFilter(p gen.ExportAssetsParams) domain.AssetFilter {
	f := domain.AssetFilter{Organizations: []string{}, Labels: splitList(p.Label), Silenced: p.Silenced}
	for _, t := range splitList(p.Type) {
		f.Types = append(f.Types, domain.AssetType(t))
	}
	if p.Organization != nil {
		f.Organizations = *p.Organization
	}
	if p.Q != nil {
		f.Search = *p.Q
	}
	if p.Sort != nil {
		f.Sort = *p.Sort
	}
	return f
}

// CreateAsset handles POST /api/v1/assets.
func (h HTTP) CreateAsset(
	ctx context.Context,
	req gen.CreateAssetRequestObject,
) (gen.CreateAssetResponseObject, error) {
	if req.Body == nil {
		return gen.CreateAsset400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the Asset."),
			),
		}, nil
	}
	b := req.Body
	a := domain.Asset{Type: domain.AssetType(b.Type), Value: b.Value, Organization: b.Organization}
	if b.Description != nil {
		a.Description = *b.Description
	}
	if b.Labels != nil {
		a.Labels = *b.Labels
	}
	if b.Silenced != nil {
		a.Silenced = *b.Silenced
	}
	a, err := h.NewAsset.Handle(ctx, a)
	if pr, ok := invalid(err); ok {
		return gen.CreateAsset400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	switch {
	case errors.Is(err, auth.ErrForbidden):
		return gen.CreateAsset403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, assetsForbidden),
		), nil
	case errors.Is(err, domain.ErrAssetExists):
		return gen.CreateAsset409ApplicationProblemPlusJSONResponse(
			conflict("/value", "This Asset already exists."),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.CreateAsset201JSONResponse(toAsset(a, h.assetNames(ctx, a))), nil
}

// UpdateAsset handles PATCH /api/v1/assets/{assetId}.
func (h HTTP) UpdateAsset(
	ctx context.Context,
	req gen.UpdateAssetRequestObject,
) (gen.UpdateAssetResponseObject, error) {
	if req.Body == nil {
		return gen.UpdateAsset400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the changes."),
			),
		}, nil
	}
	b := req.Body
	change := domain.AssetChange{
		Value:        b.Value,
		Organization: b.Organization,
		Description:  b.Description,
		Labels:       b.Labels,
		Silenced:     b.Silenced,
	}
	if b.Type != nil {
		t := domain.AssetType(*b.Type)
		change.Type = &t
	}
	a, err := h.ChangeAsset.Handle(ctx, req.AssetID.String(), change)
	if pr, ok := invalid(err); ok {
		return gen.UpdateAsset400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	switch {
	case errors.Is(err, auth.ErrForbidden):
		return gen.UpdateAsset403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, assetsForbidden),
		), nil
	case errors.Is(err, domain.ErrNotFound):
		return gen.UpdateAsset404ApplicationProblemPlusJSONResponse(problem(http.StatusNotFound, "No such Asset.")), nil
	case errors.Is(err, domain.ErrAssetExists):
		return gen.UpdateAsset409ApplicationProblemPlusJSONResponse(
			conflict("/value", "Another Asset already has this value."),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.UpdateAsset200JSONResponse(toAsset(a, h.assetNames(ctx, a))), nil
}

// DeleteAsset handles DELETE /api/v1/assets/{assetId}.
func (h HTTP) DeleteAsset(
	ctx context.Context,
	req gen.DeleteAssetRequestObject,
) (gen.DeleteAssetResponseObject, error) {
	err := h.RemoveAsset.Handle(ctx, req.AssetID.String())
	switch {
	case errors.Is(err, auth.ErrForbidden):
		return gen.DeleteAsset403ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusForbidden, assetsForbidden),
			),
		}, nil
	case errors.Is(err, domain.ErrNotFound):
		return gen.DeleteAsset404ApplicationProblemPlusJSONResponse(problem(http.StatusNotFound, "No such Asset.")), nil
	case err != nil:
		return nil, err
	}
	return gen.DeleteAsset204Response{}, nil
}

// BulkAssets handles POST /api/v1/assets/bulk.
func (h HTTP) BulkAssets(ctx context.Context, req gen.BulkAssetsRequestObject) (gen.BulkAssetsResponseObject, error) {
	if req.Body == nil {
		return gen.BulkAssets400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the action and the Assets."),
			),
		}, nil
	}
	ids := make([]string, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = id.String()
	}
	n, err := h.AssetsBulk.Handle(ctx, domain.AssetBulkAction(req.Body.Action), ids)
	if pr, ok := invalid(err); ok {
		return gen.BulkAssets400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	switch {
	case errors.Is(err, auth.ErrForbidden):
		return gen.BulkAssets403ApplicationProblemPlusJSONResponse(problem(http.StatusForbidden, assetsForbidden)), nil
	case err != nil:
		return nil, err
	}
	return gen.BulkAssets200JSONResponse{Affected: n}, nil
}

// assetNames gives the display names of who created and changed a, for a response with one Asset; an unknown id
// shows as empty.
func (h HTTP) assetNames(ctx context.Context, a domain.Asset) map[string]string {
	p, err := auth.Require(ctx)
	if err != nil {
		return map[string]string{}
	}
	names, err := h.Assets.Users.UserNames(ctx, p.OrgID, []string{a.CreatedBy, a.UpdatedBy})
	if err != nil {
		return map[string]string{}
	}
	return names
}

func toAsset(a domain.Asset, names map[string]string) gen.Asset {
	return gen.Asset{
		ID:           uuid.MustParse(a.ID),
		Type:         gen.AssetType(a.Type),
		Value:        a.Value,
		Organization: a.Organization,
		Description:  a.Description,
		Labels:       a.Labels,
		Silenced:     a.Silenced,
		CreatedBy:    gen.UserRef{ID: uuid.MustParse(a.CreatedBy), DisplayName: names[a.CreatedBy]},
		CreatedAt:    a.CreatedAt.UTC(),
		UpdatedBy:    gen.UserRef{ID: uuid.MustParse(a.UpdatedBy), DisplayName: names[a.UpdatedBy]},
		UpdatedAt:    a.UpdatedAt.UTC(),
	}
}

func toFacets(in []domain.AssetFacet, label func(string) string) []gen.FacetValue {
	out := make([]gen.FacetValue, len(in))
	for i, f := range in {
		l := f.Value
		if label != nil {
			l = label(f.Value)
		}
		out[i] = gen.FacetValue{Value: f.Value, Label: l, Count: f.Count}
	}
	return out
}

func assetTypeLabel(t string) string {
	switch domain.AssetType(t) {
	case domain.AssetIP:
		return "IP"
	case domain.AssetIPRange:
		return "IP range"
	case domain.AssetDomain:
		return "Domain"
	}
	return t
}

// splitList splits a comma-separated filter parameter, dropping empty parts.
func splitList(s *string) []string {
	out := []string{}
	if s == nil {
		return out
	}
	for part := range strings.SplitSeq(*s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
