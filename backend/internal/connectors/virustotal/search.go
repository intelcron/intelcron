package virustotal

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

// Schema is the API format of VirusTotal's Intelligence search Results (one file, url, domain or ip_address object
// of API v3); New registers Extract under this name, and intel looks it up there for the Results a Run stored.
const Schema = "virustotal.intelligence-search.v3"

// pageSize is how many Results one page asks for (VirusTotal allows up to 300); each page costs one API request.
const pageSize = 100

// maxPageBytes bounds one page: full objects are 11–32 KB each (measured 2026-12-09), so 100 are about 3 MB.
const maxPageBytes = 32 << 20

// ErrRepeatedCursor reports that VirusTotal sent the cursor it was asked with as the next one: paging on would loop.
var ErrRepeatedCursor = errors.New("VirusTotal sent the same page cursor again")

// searchAnswer is the part of a search answer IntelCron reads; the objects stay raw, to be stored as sent.
type searchAnswer struct {
	Data []json.RawMessage `json:"data"`
	Meta struct {
		TotalHits int    `json:"total_hits"`
		Cursor    string `json:"cursor"`
	} `json:"meta"`
	Error *apiError `json:"error"`
}

// Search implements command.Searcher: one page (up to pageSize Results) of GET /intelligence/search with full
// objects. The cursor is VirusTotal's meta.cursor (empty = the first page); Next is the answer's, empty on the last
// page. The next page is asked for with the query and the cursor, not by following links.next, so the key only ever
// goes to the configured address.
//
// Total is meta.total_hits, which VirusTotal marks as an estimate (estimated_total_hits) and which can differ
// between two runs of the same query.
func (c Client) Search(ctx context.Context, key, query, cursor string) (domain.SearchPage, error) {
	ctx, cancel := context.WithTimeout(ctx, httpx.SearchTimeout)
	defer cancel()
	params := url.Values{"query": {query}, "limit": {strconv.Itoa(pageSize)}}
	if cursor != "" {
		params.Set("cursor", cursor)
	}
	resp, err := c.get(ctx, key, "/intelligence/search?"+params.Encode())
	if err != nil {
		return domain.SearchPage{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return domain.SearchPage{}, searchError(resp.StatusCode, readError(resp), resp.Header)
	}
	var answer searchAnswer
	if err := json.NewDecoder(httpx.LimitReader(resp.Body, maxPageBytes)).Decode(&answer); err != nil {
		return domain.SearchPage{}, httpx.AnswerError(err, "VirusTotal")
	}
	if answer.Error != nil {
		return domain.SearchPage{}, searchError(http.StatusBadRequest, *answer.Error, resp.Header)
	}
	if answer.Meta.Cursor != "" && answer.Meta.Cursor == cursor {
		return domain.SearchPage{}, ErrRepeatedCursor
	}
	out := domain.SearchPage{
		Total:   answer.Meta.TotalHits,
		Schema:  Schema,
		Results: make([][]byte, len(answer.Data)),
		Next:    answer.Meta.Cursor,
	}
	for i, raw := range answer.Data {
		out.Results[i] = raw
		if i < httpx.MaxSamples {
			out.Samples = append(out.Samples, sample(raw))
		}
	}
	return out, nil
}

// searchError maps a failed search to collection's errors by VirusTotal's error code
// (https://docs.virustotal.com/reference/errors).
func searchError(status int, e apiError, h http.Header) error {
	switch {
	case keyRejected(status):
		return domain.ErrKeyRejected
	case e.Code == "QuotaExceededError":
		return domain.ErrQuotaExhausted
	case status == http.StatusTooManyRequests:
		return domain.PlatformThrottledError{RetryAfter: httpx.RetryAfter(h, "Retry-After")}
	case status == http.StatusBadRequest:
		msg := e.Message
		if msg == "" {
			msg = "VirusTotal could not run this query."
		}
		return domain.QueryRejectedError{Message: msg}
	}
	return fmt.Errorf("%w: VirusTotal answered HTTP %d", domain.ErrPlatformUnreachable, status)
}

// sampleObject is the part of a search Result a sample line shows.
type sampleObject struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	Attributes struct {
		Stats *struct {
			Malicious int `json:"malicious"`
		} `json:"last_analysis_stats"`
		TypeDescription string `json:"type_description"`
		MeaningfulName  string `json:"meaningful_name"`
		URL             string `json:"url"`
		FinalURL        string `json:"last_final_url"`
		Title           string `json:"title"`
		ASN             int    `json:"asn"`
		ASOwner         string `json:"as_owner"`
		Country         string `json:"country"`
	} `json:"attributes"`
}

// sample is one line for a Result: the file hash, URL, domain or IP, with what VirusTotal knows of it and how many
// engines flag it. A Result that cannot be read gives an empty line; it is still stored, and extraction reports it.
func sample(raw json.RawMessage) domain.ResultSample {
	var o sampleObject
	if json.Unmarshal(raw, &o) != nil {
		return domain.ResultSample{}
	}
	a := o.Attributes
	var parts []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	indicator := o.ID
	switch o.Type {
	case "file":
		add(a.TypeDescription)
		add(a.MeaningfulName)
	case "url":
		indicator = a.URL
		add(a.Title)
		if a.FinalURL != "" && a.FinalURL != a.URL {
			add("to " + a.FinalURL)
		}
	case "ip_address":
		if a.ASN > 0 {
			add(strings.TrimSpace(fmt.Sprintf("AS%d %s", a.ASN, a.ASOwner)))
		}
		add(a.Country)
	}
	if a.Stats != nil {
		add(fmt.Sprintf("%d malicious", a.Stats.Malicious))
	}
	return domain.ResultSample{Indicator: indicator, Context: strings.Join(parts, " · ")}
}
