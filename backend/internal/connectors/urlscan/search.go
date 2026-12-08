package urlscan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors/internal/httpx"
)

// Schema is the API format of urlscan's search Results (GET /api/v1/search/); New registers Extract under this
// name, and intel looks it up there for the Results a Run stored.
const Schema = "urlscan.search.v1"

// pageSize is how many Results one page asks for; each page counts as one search against the key's limits.
const pageSize = 100

// maxPageBytes bounds one page (100 Results of about 1.5 KB each, with room to spare).
const maxPageBytes = 16 << 20

// sampleResult is the part of a urlscan search Result the client reads: its sort values (the paging cursor) and what a
// Test search line shows.
type sampleResult struct {
	Sort []json.RawMessage `json:"sort"`
	Page struct {
		URL   string `json:"url"`
		IP    string `json:"ip"`
		Title string `json:"title"`
	} `json:"page"`
	Task struct {
		URL string `json:"url"`
	} `json:"task"`
}

// Search implements command.Searcher: one page (up to pageSize Results) of GET /api/v1/search/. The cursor is
// urlscan's search_after: the sort values of the previous page's last Result, comma-separated (empty = the first
// page). urlscan caps total at 10,000.
//
// Next is set when has_more is true or the page came back full: urlscan answers has_more false on full pages that
// do have a next page (seen 2026-12-03: total 218, has_more false on pages 1 and 2 of 100 each). A last page of
// exactly pageSize Results therefore costs one more search, which returns no Results.
func (c Client) Search(ctx context.Context, key, query, cursor string) (domain.SearchPage, error) {
	ctx, cancel := context.WithTimeout(ctx, httpx.SearchTimeout)
	defer cancel()
	params := url.Values{"q": {query}, "size": {strconv.Itoa(pageSize)}}
	if cursor != "" {
		params.Set("search_after", cursor)
	}
	resp, err := c.get(ctx, key, "/api/v1/search/?"+params.Encode())
	if err != nil {
		return domain.SearchPage{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	msg := errorMessage(resp)
	if keyRejected(resp.StatusCode, msg) {
		return domain.SearchPage{}, domain.ErrKeyRejected
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		retry := httpx.RetryAfter(resp.Header, "Retry-After", "X-Rate-Limit-Reset-After")
		return domain.SearchPage{}, domain.PlatformThrottledError{RetryAfter: retry}
	case resp.StatusCode == http.StatusBadRequest:
		if msg == "" {
			msg = "urlscan could not run this query."
		}
		return domain.SearchPage{}, domain.QueryRejectedError{Message: msg}
	case resp.StatusCode != http.StatusOK:
		return domain.SearchPage{}, fmt.Errorf("%w: urlscan answered HTTP %d", domain.ErrPlatformUnreachable,
			resp.StatusCode)
	}
	var answer struct {
		Total   int               `json:"total"`
		HasMore bool              `json:"has_more"`
		Results []json.RawMessage `json:"results"`
	}
	if err := json.NewDecoder(httpx.LimitReader(resp.Body, maxPageBytes)).Decode(&answer); err != nil {
		return domain.SearchPage{}, httpx.AnswerError(err, "urlscan")
	}
	out := domain.SearchPage{Total: answer.Total, Schema: Schema, Results: make([][]byte, len(answer.Results))}
	for i, raw := range answer.Results {
		out.Results[i] = raw
		if i < httpx.MaxSamples {
			out.Samples = append(out.Samples, sample(parseResult(raw)))
		}
	}
	if (answer.HasMore || len(answer.Results) == pageSize) && len(answer.Results) > 0 {
		next, err := searchAfter(parseResult(answer.Results[len(answer.Results)-1]).Sort)
		if err != nil {
			return domain.SearchPage{}, fmt.Errorf("%w: urlscan sent no paging values", domain.ErrPlatformUnreachable)
		}
		out.Next = next
	}
	return out, nil
}

// parseResult reads what the client needs from one Result. A broken Result reads as empty: it is still stored, and
// extraction reports it.
func parseResult(raw json.RawMessage) sampleResult {
	var r sampleResult
	_ = json.Unmarshal(raw, &r)
	return r
}

// searchAfter joins sort values as urlscan expects them: [1796124898151, "uuid"] → "1796124898151,uuid".
func searchAfter(sort []json.RawMessage) (string, error) {
	if len(sort) == 0 {
		return "", errors.New("no sort values")
	}
	parts := make([]string, len(sort))
	for i, raw := range sort {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			parts[i] = s
			continue
		}
		parts[i] = strings.TrimSpace(string(raw)) // a number, kept exactly as sent
	}
	return strings.Join(parts, ","), nil
}

// sample is one line for a Result: the page it ended on, with its IP, title and, after a redirect, where the scan
// started.
func sample(r sampleResult) domain.ResultSample {
	indicator := r.Page.URL
	if indicator == "" {
		indicator = r.Task.URL
	}
	var parts []string
	if r.Page.IP != "" {
		parts = append(parts, r.Page.IP)
	}
	if t := strings.TrimSpace(r.Page.Title); t != "" {
		parts = append(parts, t)
	}
	redirected := r.Task.URL != "" && r.Page.URL != "" && r.Task.URL != r.Page.URL
	if redirected {
		parts = append(parts, "from "+r.Task.URL)
	}
	return domain.ResultSample{Indicator: indicator, Context: strings.Join(parts, " · ")}
}
