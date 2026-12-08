// Package shodan is the Shodan Connector (ADR-0015): a thin REST client (search with page numbers as cursors, key
// check with plan and credits) and the extractor for its host search banners, with their fixtures in testdata/.
package shodan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors/internal/httpx"
)

// defaultBaseURL is Shodan's REST API.
const defaultBaseURL = "https://api.shodan.io"

// Client calls Shodan. The API key travels in the query string (Shodan's only option), so errors never
// include the request URL.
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
	return Client{baseURL: strings.TrimRight(baseURL, "/"), httpClient: httpx.NewClient(log, domain.Shodan)}
}

// get sends GET path with params and the key. Errors are collection's platform errors, never with the URL (it holds
// the key).
func (c Client) get(ctx context.Context, key, path string, params url.Values) (*http.Response, error) {
	if params == nil {
		params = url.Values{}
	}
	params.Set("key", key)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+params.Encode(), nil)
	if err != nil {
		// err holds the URL, with the key: never pass it on.
		return nil, errors.New("shodan: cannot build the request")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, httpx.TransportError(err, "Shodan")
	}
	return resp, nil
}

// apiInfo is the part of GET /api-info IntelCron reads.
type apiInfo struct {
	Plan         string `json:"plan"`
	QueryCredits *int   `json:"query_credits"` // left this month
	UsageLimits  struct {
		QueryCredits *int `json:"query_credits"` // monthly limit; -1 means unlimited
	} `json:"usage_limits"`
}

// CheckKey implements query.KeyChecker with GET /api-info, which costs no credits.
func (c Client) CheckKey(ctx context.Context, key string) (domain.KeyCheck, error) {
	ctx, cancel := context.WithTimeout(ctx, httpx.KeyCheckTimeout)
	defer cancel()
	resp, err := c.get(ctx, key, "/api-info", nil)
	if err != nil {
		return domain.KeyCheck{}, keyCheckError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return domain.KeyCheck{Valid: false, Detail: "Shodan rejected this API key."}, nil
	case resp.StatusCode == http.StatusTooManyRequests:
		return domain.KeyCheck{}, fmt.Errorf("%w: Shodan is rate limiting; try again in a moment",
			domain.ErrPlatformUnreachable)
	case resp.StatusCode != http.StatusOK:
		return domain.KeyCheck{}, fmt.Errorf("%w: Shodan answered HTTP %d", domain.ErrPlatformUnreachable,
			resp.StatusCode)
	}
	var info apiInfo
	if err := json.NewDecoder(httpx.LimitReader(resp.Body, httpx.MaxKeyCheckBytes)).Decode(&info); err != nil {
		return domain.KeyCheck{}, keyCheckError(httpx.AnswerError(err, "Shodan"))
	}
	check := domain.KeyCheck{Valid: true, Plan: info.Plan}
	if info.UsageLimits.QueryCredits != nil && *info.UsageLimits.QueryCredits < 0 {
		check.Unlimited = true // -1: searches spend no credits (seen on a corporate plan, 2026-12-09)
	}
	if info.QueryCredits != nil && info.UsageLimits.QueryCredits != nil && *info.UsageLimits.QueryCredits >= 0 {
		limit, left := *info.UsageLimits.QueryCredits, *info.QueryCredits
		check.Quota = &domain.QuotaUsage{Limit: limit, Used: max(0, limit-left)}
	}
	return check, nil
}

// keyCheckError words a failed key check for the Connectors page: a timeout says so; a cancel stays a cancel.
func keyCheckError(err error) error {
	if errors.Is(err, domain.ErrPlatformTimeout) {
		return fmt.Errorf("%w: Shodan did not answer in time", domain.ErrPlatformUnreachable)
	}
	return err
}
