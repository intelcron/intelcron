package ports

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/httpapi"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// errUploadTooLarge ends reading an upload over domain.MaxAssetImportBytes.
var errUploadTooLarge = errors.New("asset upload too large")

// ExportAssets handles GET /api/v1/assets/export.
func (h HTTP) ExportAssets(
	ctx context.Context,
	req gen.ExportAssetsRequestObject,
) (gen.ExportAssetsResponseObject, error) {
	x, err := h.AssetsExport.Handle(ctx, assetFilter(req.Params))
	if pr, ok := invalid(err); ok {
		return gen.ExportAssets400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: pr}, nil
	}
	if err != nil {
		return nil, err
	}
	body := assetCSVBody{each: func(each func(domain.Asset) error) error { return x.Each(ctx, each) }}
	return gen.ExportAssets200TextCsvResponse{AssetCsvTextCsvResponse: assetCSV(body, "intelcron-assets-")}, nil
}

// GetAssetsSample handles GET /api/v1/assets/sample.
func (h HTTP) GetAssetsSample(
	ctx context.Context,
	_ gen.GetAssetsSampleRequestObject,
) (gen.GetAssetsSampleResponseObject, error) {
	if _, err := auth.Require(ctx); err != nil {
		return nil, err
	}
	body := assetCSVBody{each: func(each func(domain.Asset) error) error {
		for _, a := range domain.SampleAssets {
			if err := each(a); err != nil {
				return err
			}
		}
		return nil
	}}
	return gen.GetAssetsSample200TextCsvResponse{AssetCsvTextCsvResponse: assetCSV(body, "")}, nil
}

// ImportAssets handles POST /api/v1/assets/import.
func (h HTTP) ImportAssets(
	ctx context.Context,
	req gen.ImportAssetsRequestObject,
) (gen.ImportAssetsResponseObject, error) {
	res, err := h.AssetsImport.Handle(ctx, &capReader{r: req.Body, left: domain.MaxAssetImportBytes})
	var ie domain.AssetImportError
	switch {
	case errors.Is(err, auth.ErrForbidden):
		return gen.ImportAssets403ApplicationProblemPlusJSONResponse(
			problem(http.StatusForbidden, assetsForbidden),
		), nil
	case errors.Is(err, errUploadTooLarge):
		return gen.ImportAssets400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(problem(
				http.StatusBadRequest,
				fmt.Sprintf("A file is at most %d MiB; split it and upload the parts.", domain.MaxAssetImportBytes>>20),
			)),
		}, nil
	case errors.As(err, &ie):
		return gen.ImportAssets400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: importProblem(ie),
		}, nil
	case err != nil:
		return nil, err
	}
	return gen.ImportAssets200JSONResponse{Created: res.Created, Updated: res.Updated, Unchanged: res.Unchanged}, nil
}

// importProblem lists the rows of a refused upload, each pointing at /rows/<line>[/<column>].
func importProblem(e domain.AssetImportError) gen.ProblemApplicationProblemPlusJSONResponse {
	p := problem(http.StatusBadRequest, e.Error())
	errs := make([]struct {
		Detail  string `json:"detail"`
		Pointer string `json:"pointer"`
	}, len(e.Rows))
	for i, r := range e.Rows {
		errs[i].Pointer = "/rows/" + strconv.Itoa(r.Line)
		if r.Column != "" {
			errs[i].Pointer += "/" + r.Column
		}
		errs[i].Detail = r.Reason
	}
	p.Errors = &errs
	return gen.ProblemApplicationProblemPlusJSONResponse(p)
}

// capReader reads at most left bytes and then fails with errUploadTooLarge (http.MaxBytesReader needs the writer).
type capReader struct {
	r    io.Reader
	left int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		var one [1]byte
		if n, _ := c.r.Read(one[:]); n > 0 {
			return 0, errUploadTooLarge
		}
		return c.r.Read(p) //nolint:wrapcheck // passed through: io.EOF must stay io.EOF
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err //nolint:wrapcheck // passed through: io.EOF must stay io.EOF
}

// assetCSV is the 200 answer of an Asset CSV, named intelcron-assets[-sample]-YYYYMMDD-HHMM.csv or
// intelcron-assets-sample.csv.
func assetCSV(body assetCSVBody, prefix string) gen.AssetCsvTextCsvResponse {
	name := "intelcron-assets-sample.csv"
	if prefix != "" {
		name = prefix + time.Now().UTC().Format("20060102-1504") + ".csv"
	}
	disposition := `attachment; filename="` + name + `"`
	return gen.AssetCsvTextCsvResponse{
		Body:    body,
		Headers: gen.AssetCsvResponseHeaders{ContentDisposition: &disposition},
	}
}

// assetCSVBody writes Assets as CSV straight to the response: io.Copy uses WriteTo, so a large export is written
// a batch at a time and never held in memory.
type assetCSVBody struct {
	each func(func(domain.Asset) error) error
}

var errAssetCSVUseWriteTo = errors.New("asset csv body: copy it with io.Copy, which uses WriteTo")

// Read is never used: io.Copy prefers WriteTo.
func (assetCSVBody) Read([]byte) (int, error) { return 0, errAssetCSVUseWriteTo }

// WriteTo writes the header and every Asset. An error wraps httpapi.ErrResponseStarted: the status is already sent,
// so the connection is dropped instead of ending a cut-off file normally.
func (b assetCSVBody) WriteTo(w io.Writer) (int64, error) {
	cw := &byteCounter{w: w}
	out := csv.NewWriter(cw)
	err := out.Write(domain.AssetCSVColumns)
	if err == nil {
		err = b.each(func(a domain.Asset) error { return out.Write(domain.AssetCSVRecord(a)) })
	}
	out.Flush()
	if err == nil {
		err = out.Error()
	}
	if err != nil {
		return cw.n, fmt.Errorf("%w: assets csv: %w", httpapi.ErrResponseStarted, err)
	}
	return cw.n, nil
}

type byteCounter struct {
	w io.Writer
	n int64
}

func (c *byteCounter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err //nolint:wrapcheck // passed through unchanged; WriteTo wraps it
}
