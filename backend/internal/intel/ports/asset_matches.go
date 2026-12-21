package ports

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/httpapi"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// assetMatchHeader names the Assets tab's CSV columns (docs/PRODUCT.md: Asset), snake_case like the Observable
// export; types are the API's values (ip-range, url, …).
var assetMatchHeader = []string{"organization", "asset_type", "asset_value", "observable_type", "observable_value"}

// assetMatchList is the API page of an Assets tab.
func assetMatchList(res query.AssetMatchPage) gen.ObservableAssetMatchList {
	out := gen.ObservableAssetMatchList{
		Items:    make([]gen.ObservableAssetMatch, len(res.Items)),
		Page:     res.Page,
		PageSize: res.PageSize,
		Total:    res.Total,
		Assets:   res.Assets,
	}
	for i, m := range res.Items {
		out.Items[i] = gen.ObservableAssetMatch{
			ObservableType:  gen.ObservableType(m.Observable.Type),
			ObservableValue: m.Observable.Value,
			Asset: gen.MatchingAsset{
				ID:           idOf(m.Asset.ID),
				Type:         gen.AssetType(m.Asset.Type),
				Value:        m.Asset.Value,
				Organization: m.Asset.Organization,
				Silenced:     m.Asset.Silenced,
			},
		}
	}
	return out
}

// ListQueryAssetMatches handles GET /api/v1/queries/{queryId}/asset-matches.
func (h HTTP) ListQueryAssetMatches(
	ctx context.Context,
	req gen.ListQueryAssetMatchesRequestObject,
) (gen.ListQueryAssetMatchesResponseObject, error) {
	res, err := h.AssetMatches.List(ctx, req.QueryID.String(), "", pageOf(req.Params.Page), pageOf(req.Params.PageSize))
	if pr, ok := invalid(err); ok {
		return gen.ListQueryAssetMatches400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.ListQueryAssetMatches404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Query."),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.ListQueryAssetMatches200JSONResponse(assetMatchList(res)), nil
}

// ListViewAssetMatches handles GET /api/v1/unified-views/{viewId}/asset-matches.
func (h HTTP) ListViewAssetMatches(
	ctx context.Context,
	req gen.ListViewAssetMatchesRequestObject,
) (gen.ListViewAssetMatchesResponseObject, error) {
	res, err := h.AssetMatches.List(ctx, "", req.ViewID.String(), pageOf(req.Params.Page), pageOf(req.Params.PageSize))
	if pr, ok := invalid(err); ok {
		return gen.ListViewAssetMatches400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.ListViewAssetMatches404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Unified view."),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.ListViewAssetMatches200JSONResponse(assetMatchList(res)), nil
}

// ExportQueryAssetMatches handles GET /api/v1/queries/{queryId}/asset-matches/export.
func (h HTTP) ExportQueryAssetMatches(
	ctx context.Context,
	req gen.ExportQueryAssetMatchesRequestObject,
) (gen.ExportQueryAssetMatchesResponseObject, error) {
	res, err := h.AssetMatches.Export(ctx, req.QueryID.String(), "")
	if pr, ok := tooLarge(err); ok {
		return gen.ExportQueryAssetMatches422ApplicationProblemPlusJSONResponse{
			ExportTooLargeApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.ExportQueryAssetMatches404ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusNotFound, "No such Query."),
			),
		}, nil
	case err != nil:
		return nil, err
	}
	return gen.ExportQueryAssetMatches200TextCsvResponse{AssetMatchCsvTextCsvResponse: assetMatchCsv(ctx, res)}, nil
}

// ExportViewAssetMatches handles GET /api/v1/unified-views/{viewId}/asset-matches/export.
func (h HTTP) ExportViewAssetMatches(
	ctx context.Context,
	req gen.ExportViewAssetMatchesRequestObject,
) (gen.ExportViewAssetMatchesResponseObject, error) {
	res, err := h.AssetMatches.Export(ctx, "", req.ViewID.String())
	if pr, ok := tooLarge(err); ok {
		return gen.ExportViewAssetMatches422ApplicationProblemPlusJSONResponse{
			ExportTooLargeApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.ExportViewAssetMatches404ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusNotFound, "No such Unified view."),
			),
		}, nil
	case err != nil:
		return nil, err
	}
	return gen.ExportViewAssetMatches200TextCsvResponse{AssetMatchCsvTextCsvResponse: assetMatchCsv(ctx, res)}, nil
}

// assetMatchCsv is the 200 answer for an Assets tab export, named intelcron-asset-matches-<name>-YYYYMMDD-HHMM.csv.
func assetMatchCsv(ctx context.Context, e query.AssetMatchExport) gen.AssetMatchCsvTextCsvResponse {
	name := strings.Replace(fileName(e.Name, time.Now()), "intelcron-observables-", "intelcron-asset-matches-", 1)
	disposition := `attachment; filename="` + name + `"`
	return gen.AssetMatchCsvTextCsvResponse{
		Body:    assetMatchBody{ctx: ctx, export: e},
		Headers: gen.AssetMatchCsvResponseHeaders{ContentDisposition: &disposition},
	}
}

// assetMatchBody writes an Assets tab export as CSV straight to the response, like csvBody.
type assetMatchBody struct {
	ctx    context.Context //nolint:containedctx // the request's context, for the read that WriteTo starts
	export query.AssetMatchExport
}

// Read is never used: io.Copy prefers WriteTo.
func (assetMatchBody) Read([]byte) (int, error) { return 0, errUseWriteTo }

// WriteTo writes the header and every line; an error wraps httpapi.ErrResponseStarted, as in csvBody.
func (b assetMatchBody) WriteTo(w io.Writer) (int64, error) {
	cw := &countingWriter{w: w}
	out := csv.NewWriter(cw)
	err := out.Write(assetMatchHeader)
	if err == nil {
		err = b.export.Lines(b.ctx, func(m query.ObservableAssetMatch) error {
			return out.Write([]string{
				cell(m.Asset.Organization),
				m.Asset.Type,
				cell(m.Asset.Value),
				string(m.Observable.Type),
				cell(m.Observable.Value),
			})
		})
	}
	out.Flush()
	if err == nil {
		err = out.Error()
	}
	if err != nil {
		return cw.n, fmt.Errorf("%w: asset matches export: %w", httpapi.ErrResponseStarted, err)
	}
	return cw.n, nil
}
