package shodan

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors/internal/httpx"
)

// Schema is the API format of /shodan/host/search banners; New registers Extract under this name, and intel looks
// it up there for the Results a Run stored.
const Schema = "shodan.host-search.v1"

// maxPageBytes bounds one page (100 banners; large banners carry raw service data).
const maxPageBytes = 64 << 20

// sampleBanner is the part of a Shodan banner shown in a Test search line.
type sampleBanner struct {
	IPStr     string `json:"ip_str"`
	Port      int    `json:"port"`
	Transport string `json:"transport"`
	Product   string `json:"product"`
	Org       string `json:"org"`
	Location  struct {
		CountryCode string `json:"country_code"`
	} `json:"location"`
	HTTP *struct {
		Title string `json:"title"`
	} `json:"http"`
}

// pageSize is how many Results Shodan returns per page.
const pageSize = 100

// Search returns one page (up to 100 Results) of a Shodan host search and the total. The cursor is the page
// number ("" = page 1); Next is the following page while a page is full. It costs query credits per Shodan's
// rules (a search with filters, or any page after the first). Errors never contain the request URL, which holds
// the key.
func (c Client) Search(ctx context.Context, key, query, cursor string) (domain.SearchPage, error) {
	page := 1
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 1 {
			return domain.SearchPage{}, fmt.Errorf("shodan: invalid page cursor %q", cursor)
		}
		page = n
	}
	ctx, cancel := context.WithTimeout(ctx, httpx.SearchTimeout)
	defer cancel()
	resp, err := c.get(ctx, key, "/shodan/host/search", url.Values{"query": {query}, "page": {strconv.Itoa(page)}})
	if err != nil {
		return domain.SearchPage{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return domain.SearchPage{}, domain.ErrKeyRejected
	case resp.StatusCode == http.StatusTooManyRequests:
		return domain.SearchPage{}, domain.PlatformThrottledError{
			RetryAfter: httpx.RetryAfter(resp.Header, "Retry-After"),
		}
	case resp.StatusCode == http.StatusBadRequest:
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, httpx.MaxErrorBytes)).
			Decode(&e)
			// best effort: the status decides
		msg := strings.TrimSpace(e.Error)
		if msg == "" {
			msg = "Shodan could not run this query."
		}
		return domain.SearchPage{}, domain.QueryRejectedError{Message: msg}
	case resp.StatusCode != http.StatusOK:
		return domain.SearchPage{}, fmt.Errorf("%w: Shodan answered HTTP %d", domain.ErrPlatformUnreachable,
			resp.StatusCode)
	}
	var answer struct {
		Total   int               `json:"total"`
		Matches []json.RawMessage `json:"matches"`
	}
	if err := json.NewDecoder(httpx.LimitReader(resp.Body, maxPageBytes)).Decode(&answer); err != nil {
		return domain.SearchPage{}, httpx.AnswerError(err, "Shodan")
	}
	out := domain.SearchPage{Total: answer.Total, Schema: Schema, Results: make([][]byte, len(answer.Matches))}
	if len(answer.Matches) >= pageSize && page*pageSize < answer.Total {
		out.Next = strconv.Itoa(page + 1)
	}
	for i, m := range answer.Matches {
		out.Results[i] = m
		if len(out.Samples) < httpx.MaxSamples {
			out.Samples = append(out.Samples, sample(m))
		}
	}
	return out, nil
}

// sample is one line for a banner: "198.51.100.7" with "443/tcp · nginx · Danfoss AK-SM 800 · NL".
func sample(raw json.RawMessage) domain.ResultSample {
	var b sampleBanner
	_ = json.Unmarshal(raw, &b) // a broken banner still gets a line; extraction reports it
	var parts []string
	if b.Port > 0 {
		t := b.Transport
		if t == "" {
			t = "tcp"
		}
		parts = append(parts, strconv.Itoa(b.Port)+"/"+t)
	}
	if b.Product != "" {
		parts = append(parts, b.Product)
	}
	if b.HTTP != nil && strings.TrimSpace(b.HTTP.Title) != "" {
		parts = append(parts, strings.TrimSpace(b.HTTP.Title))
	} else if b.Org != "" {
		parts = append(parts, b.Org)
	}
	if b.Location.CountryCode != "" {
		parts = append(parts, b.Location.CountryCode)
	}
	return domain.ResultSample{Indicator: b.IPStr, Context: strings.Join(parts, " · ")}
}
