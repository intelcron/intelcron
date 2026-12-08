// Package urlscan is the urlscan Connector (ADR-0015): a thin REST client (search with search_after cursors, key
// check) and the extractor for its search Results, with their fixtures in testdata/ (requests.md says where each
// came from).
package urlscan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors/internal/httpx"
)

// defaultBaseURL is urlscan's API; INTELCRON_URLSCAN_URL overrides it.
const defaultBaseURL = "https://urlscan.io"

// Client calls urlscan. The API key goes in the API-Key header, so it never appears in a URL or an error.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

var (
	_ query.KeyChecker = Client{}
	_ command.Searcher = Client{}
)

// newClient returns a Client for baseURL (defaultBaseURL when empty) that logs its calls to log at debug (nil: not).
func newClient(baseURL string, log *slog.Logger) Client {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return Client{baseURL: strings.TrimRight(baseURL, "/"), httpClient: httpx.NewClient(log, domain.URLScan)}
}

// quotas is the part of GET /user/quotas/ IntelCron reads: the search limits per day and per minute.
type quotas struct {
	Limits struct {
		Search struct {
			Day    *window `json:"day"`
			Minute *window `json:"minute"`
		} `json:"search"`
	} `json:"limits"`
}

type window struct {
	Limit     int `json:"limit"`
	Used      int `json:"used"`
	Remaining int `json:"remaining"`
}

// CheckKey implements query.KeyChecker with GET /user/quotas/, which costs no searches. Quota is the day's searches
// (the Connector's quota unit); urlscan names no plan, so the detail gives its search limits.
func (c Client) CheckKey(ctx context.Context, key string) (domain.KeyCheck, error) {
	ctx, cancel := context.WithTimeout(ctx, httpx.KeyCheckTimeout)
	defer cancel()
	resp, err := c.get(ctx, key, "/user/quotas/")
	if err != nil {
		if errors.Is(err, domain.ErrPlatformTimeout) {
			return domain.KeyCheck{}, fmt.Errorf("%w: urlscan did not answer in time", domain.ErrPlatformUnreachable)
		}
		return domain.KeyCheck{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if keyRejected(resp.StatusCode, errorMessage(resp)) {
		return domain.KeyCheck{Valid: false, Detail: "urlscan rejected this API key."}, nil
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return domain.KeyCheck{}, fmt.Errorf(
			"%w: urlscan is rate limiting; try again in a moment",
			domain.ErrPlatformUnreachable,
		)
	case resp.StatusCode != http.StatusOK:
		return domain.KeyCheck{}, fmt.Errorf(
			"%w: urlscan answered HTTP %d",
			domain.ErrPlatformUnreachable,
			resp.StatusCode,
		)
	}
	var q quotas
	if err := json.NewDecoder(httpx.LimitReader(resp.Body, httpx.MaxKeyCheckBytes)).Decode(&q); err != nil {
		err = httpx.AnswerError(err, "urlscan")
		if errors.Is(err, domain.ErrPlatformTimeout) {
			return domain.KeyCheck{}, fmt.Errorf("%w: urlscan did not answer in time", domain.ErrPlatformUnreachable)
		}
		return domain.KeyCheck{}, err
	}
	check := domain.KeyCheck{Valid: true}
	var limits []string
	if d := q.Limits.Search.Day; d != nil {
		check.Quota = &domain.QuotaUsage{Used: d.Used, Limit: d.Limit}
		limits = append(limits, httpx.Thousands(int64(d.Limit))+" searches a day")
	}
	if m := q.Limits.Search.Minute; m != nil {
		limits = append(limits, httpx.Thousands(int64(m.Limit))+" a minute")
	}
	if len(limits) > 0 {
		check.Detail = "Up to " + strings.Join(limits, ", ") + "."
	}
	return check, nil
}

// get sends an authenticated GET. Errors say what kind of failure it was, never the key.
func (c Client) get(ctx context.Context, key, pathAndQuery string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+pathAndQuery, nil)
	if err != nil {
		// err holds the URL, with the search terms: never pass it on.
		return nil, errors.New("urlscan: cannot build the request")
	}
	req.Header.Set("API-Key", key)
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, httpx.TransportError(err, "urlscan")
	}
	return resp, nil
}

// problem is urlscan's error body: {"message", "status", "errors": [{"title", "detail"}]}.
type problem struct {
	Message string `json:"message"`
	Errors  []struct {
		Detail string `json:"detail"`
	} `json:"errors"`
}

// readProblem reads an error body (bounded) and returns its message.
func readProblem(resp *http.Response) string {
	var p problem
	_ = json.NewDecoder(io.LimitReader(resp.Body, httpx.MaxErrorBytes)).Decode(&p) // best effort: the status decides
	msg := strings.TrimSpace(p.Message)
	if len(p.Errors) > 0 && strings.TrimSpace(p.Errors[0].Detail) != "" {
		msg = strings.TrimSpace(p.Errors[0].Detail)
	}
	return msg
}

// errorMessage reads the message of a 400 (urlscan explains a bad query or a malformed key there); "" otherwise.
func errorMessage(resp *http.Response) string {
	if resp.StatusCode != http.StatusBadRequest {
		return ""
	}
	return readProblem(resp)
}

// keyRejected: 401 or 403, or a 400 about the key (urlscan answers "Invalid API key format" for a malformed key).
func keyRejected(status int, msg string) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return true
	case http.StatusBadRequest:
		return strings.Contains(strings.ToLower(msg), "api key")
	}
	return false
}
