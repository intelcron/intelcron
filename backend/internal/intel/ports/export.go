package ports

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/intelcron/intelcron/internal/intel/app/query"
	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/httpapi"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// exportHeader names the CSV columns, in snake_case for scripts and spreadsheets (docs/PRODUCT.md: Observable
// export); query_id to tlp describe the Query. Values are the API's (ip, shodan, medium, amber-strict, …).
var exportHeader = []string{
	"observable_value", "observable_type", "first_seen", "last_seen", "query_id", "name", "connector", "author",
	"labels", "confidence", "tlp", "is_false_positive", "times_seen",
}

// csvBody writes an export as CSV straight to the response: io.Copy uses WriteTo, so rows go out as ClickHouse
// streams them and the export is never held in memory.
type csvBody struct {
	ctx    context.Context //nolint:containedctx // the request's context, for the read that WriteTo starts
	export query.Export
}

var errUseWriteTo = errors.New("csv body: copy it with io.Copy, which uses WriteTo")

// Read is never used: io.Copy prefers WriteTo.
func (csvBody) Read([]byte) (int, error) { return 0, errUseWriteTo }

// WriteTo writes the header and every line. An error wraps httpapi.ErrResponseStarted: the status is already sent,
// so the connection is dropped instead of ending a cut-off file normally.
func (b csvBody) WriteTo(w io.Writer) (int64, error) {
	cw := &countingWriter{w: w}
	out := csv.NewWriter(cw)
	err := out.Write(exportHeader)
	if err == nil {
		err = b.export.Lines(b.ctx, func(l query.ExportLine) error {
			return out.Write([]string{
				cell(l.Value),
				string(l.Type), // as in the API: ip, domain, url, hash, asn, port
				l.FirstSeen.UTC().Format(time.RFC3339),
				l.LastSeen.UTC().Format(time.RFC3339),
				l.Query.ID,
				cell(l.Query.Name),
				l.Query.Connector, // as in the API: shodan, censys, urlscan, virustotal
				cell(l.Author),
				cell(strings.Join(l.Query.Labels, ", ")),
				l.Query.Confidence, // as in the API: low, medium, high
				l.Query.TLP,        // as in the API: clear, green, amber, amber-strict, red
				strconv.FormatBool(l.FalsePositive),
				strconv.Itoa(l.TimesSeen),
			})
		})
	}
	out.Flush()
	if err == nil {
		err = out.Error()
	}
	if err != nil {
		return cw.n, fmt.Errorf("%w: observables export: %w", httpapi.ErrResponseStarted, err)
	}
	return cw.n, nil
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err //nolint:wrapcheck // passed through unchanged; WriteTo wraps it
}

// cell guards a value that spreadsheets would run as a formula (OWASP: CSV injection): Observable values come from
// external platforms, names and Labels from users.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// fileName is intelcron-observables[-<name>]-YYYYMMDD-HHMM.csv, with the name reduced to lowercase letters, digits and
// dashes.
func fileName(name string, now time.Time) string {
	var slug strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if dash && slug.Len() > 0 {
				slug.WriteByte('-')
			}
			slug.WriteRune(r)
			dash = false
			if slug.Len() >= 50 {
				break
			}
		} else {
			dash = true
		}
	}
	out := "intelcron-observables-"
	if slug.Len() > 0 {
		out += slug.String() + "-"
	}
	return out + now.UTC().Format("20060102-1504") + ".csv"
}

// csvResponse is the 200 answer for an export.
func csvResponse(ctx context.Context, e query.Export) gen.ObservableCsvTextCsvResponse {
	disposition := `attachment; filename="` + fileName(e.Name, time.Now()) + `"`
	return gen.ObservableCsvTextCsvResponse{
		Body:    csvBody{ctx: ctx, export: e},
		Headers: gen.ObservableCsvResponseHeaders{ContentDisposition: &disposition},
	}
}

// tooLarge is the 422 problem for an export over the cap, or false.
func tooLarge(err error) (gen.ExportTooLargeApplicationProblemPlusJSONResponse, bool) {
	var e domain.ExportTooLargeError
	if !errors.As(err, &e) {
		return gen.ExportTooLargeApplicationProblemPlusJSONResponse{}, false
	}
	return gen.ExportTooLargeApplicationProblemPlusJSONResponse(
		problem(http.StatusUnprocessableEntity, e.Error()),
	), true
}

// ExportOrgObservables handles GET /api/v1/observables/export.
func (h HTTP) ExportOrgObservables(
	ctx context.Context,
	req gen.ExportOrgObservablesRequestObject,
) (gen.ExportOrgObservablesResponseObject, error) {
	p := req.Params
	r := query.OrgObservableRequest{
		Types: deref(p.Type), Connectors: deref(p.Connector), Found: deref(p.Found), LastSeen: deref(p.LastSeen),
		Labels: deref(p.Label), Q: deref(p.Q), Sort: deref(p.Sort),
	}
	if p.Fp != nil {
		r.FP = string(*p.Fp)
	}
	if p.Asset != nil {
		r.Asset = string(*p.Asset)
	}
	res, err := h.ExportOrg.Handle(ctx, r)
	if pr, ok := invalid(err); ok {
		return gen.ExportOrgObservables400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if pr, ok := tooLarge(err); ok {
		return gen.ExportOrgObservables422ApplicationProblemPlusJSONResponse{
			ExportTooLargeApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return gen.ExportOrgObservables200TextCsvResponse{ObservableCsvTextCsvResponse: csvResponse(ctx, res)}, nil
}

// ExportQueryObservables handles GET /api/v1/queries/{queryId}/observables/export.
func (h HTTP) ExportQueryObservables(
	ctx context.Context,
	req gen.ExportQueryObservablesRequestObject,
) (gen.ExportQueryObservablesResponseObject, error) {
	p := req.Params
	r := query.ObservableListRequest{
		AllTypes: p.Show != nil && *p.Show == gen.ExportQueryObservablesParamsShowAll,
		Types:    deref(p.Type), LastSeen: deref(p.LastSeen), Q: deref(p.Q), Sort: deref(p.Sort),
	}
	if p.Fp != nil {
		r.FP = string(*p.Fp)
	}
	if p.Asset != nil {
		r.Asset = string(*p.Asset)
	}
	res, err := h.ExportQuery.Handle(ctx, req.QueryID.String(), r)
	if pr, ok := invalid(err); ok {
		return gen.ExportQueryObservables400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if pr, ok := tooLarge(err); ok {
		return gen.ExportQueryObservables422ApplicationProblemPlusJSONResponse{
			ExportTooLargeApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if errors.Is(err, domain.ErrNotFound) {
		return gen.ExportQueryObservables404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Query."),
		), nil
	}
	if err != nil {
		return nil, err
	}
	return gen.ExportQueryObservables200TextCsvResponse{ObservableCsvTextCsvResponse: csvResponse(ctx, res)}, nil
}

// ExportViewObservables handles GET /api/v1/unified-views/{viewId}/observables/export.
func (h HTTP) ExportViewObservables(
	ctx context.Context,
	req gen.ExportViewObservablesRequestObject,
) (gen.ExportViewObservablesResponseObject, error) {
	p := req.Params
	r := query.ViewObservableRequest{
		AllTypes:   p.Show != nil && *p.Show == gen.ExportViewObservablesParamsShowAll,
		Types:      deref(p.Type),
		Connectors: deref(p.Connector),
		Found:      deref(p.Found),
		Q:          deref(p.Q),
		Sort:       deref(p.Sort),
	}
	if p.Fp != nil {
		r.FP = string(*p.Fp)
	}
	if p.Asset != nil {
		r.Asset = string(*p.Asset)
	}
	res, err := h.ExportView.Handle(ctx, req.ViewID.String(), r)
	if pr, ok := invalid(err); ok {
		return gen.ExportViewObservables400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if pr, ok := tooLarge(err); ok {
		return gen.ExportViewObservables422ApplicationProblemPlusJSONResponse{
			ExportTooLargeApplicationProblemPlusJSONResponse: pr,
		}, nil
	}
	if errors.Is(err, domain.ErrNotFound) {
		return gen.ExportViewObservables404ApplicationProblemPlusJSONResponse(
			problem(http.StatusNotFound, "No such Unified view."),
		), nil
	}
	if err != nil {
		return nil, err
	}
	return gen.ExportViewObservables200TextCsvResponse{ObservableCsvTextCsvResponse: csvResponse(ctx, res)}, nil
}
