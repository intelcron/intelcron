// Package virustotal is the VirusTotal Connector (ADR-0015): a thin REST client for Intelligence search (cursor
// paging) and the key check, and the extractor for its search Results (file, URL, domain and IP objects), with
// their fixtures in testdata/ (requests.md says where each came from).
//
// vt-go, VirusTotal's official client, is not used: its iterators decode each object into a vt.Object, so the raw
// Result IntelCron stores would be a re-encoding, and they hide the cursor per page that a Run checkpoints.
package virustotal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors/internal/httpx"
)

// defaultBaseURL is VirusTotal's API; INTELCRON_VIRUSTOTAL_URL overrides it.
const defaultBaseURL = "https://www.virustotal.com/api/v3"

// Client calls VirusTotal. The API key goes in the x-apikey header; the key check also puts it in the path
// (/users/{key}/…), so errors never hold a URL and the debug line shows that path without the key.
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
	return Client{baseURL: strings.TrimRight(baseURL, "/"), httpClient: httpx.NewClient(log, domain.VirusTotal)}
}

// counter is one quota counter of GET /users/{key}/overall_quotas: the key's own limit and its group's. An
// allowed of 0 means no limit at that level (a user's quota then comes from the group).
type counter struct {
	User  *limit `json:"user"`
	Group *limit `json:"group"`
}

type limit struct {
	Allowed int `json:"allowed"`
	Used    int `json:"used"`
}

// overallQuotas is the part of GET /users/{key}/overall_quotas IntelCron reads.
type overallQuotas struct {
	Data struct {
		APIRequestsDaily            counter `json:"api_requests_daily"`
		IntelligenceSearchesMonthly counter `json:"intelligence_searches_monthly"`
	} `json:"data"`
}

// binding is the limit that runs out first of a counter's user and group limits (nil when neither has one).
func (c counter) binding() *limit {
	var best *limit
	for _, l := range []*limit{c.User, c.Group} {
		if l == nil || l.Allowed <= 0 {
			continue
		}
		if best == nil || l.Allowed-l.Used < best.Allowed-best.Used {
			best = l
		}
	}
	return best
}

// CheckKey implements query.KeyChecker with GET /users/{key}/overall_quotas, which costs no quota and holds no
// personal data (unlike GET /users/{key}, which returns the account's email address and key).
//
// Quota is the day's API requests (the Connector's quota unit; each search page costs one, measured 2026-12-09):
// the user's or the group's limit, whichever has less left. A key without daily API requests (VirusTotal
// Intelligence only, which counts Intelligence searches per month instead) has no Quota; the detail then says what
// VirusTotal reports.
func (c Client) CheckKey(ctx context.Context, key string) (domain.KeyCheck, error) {
	ctx, cancel := context.WithTimeout(ctx, httpx.KeyCheckTimeout)
	defer cancel()
	ctx = httpx.WithLogPath(ctx, "/users/{key}/overall_quotas")
	resp, err := c.get(ctx, key, "/users/"+url.PathEscape(key)+"/overall_quotas")
	if err != nil {
		return domain.KeyCheck{}, checkError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		e := readError(resp)
		switch {
		case keyRejected(resp.StatusCode):
			return domain.KeyCheck{Valid: false, Detail: "VirusTotal rejected this API key."}, nil
		case resp.StatusCode == http.StatusTooManyRequests:
			return domain.KeyCheck{}, fmt.Errorf("%w: VirusTotal is rate limiting (%s); try again later",
				domain.ErrPlatformUnreachable, e.Code)
		}
		return domain.KeyCheck{}, fmt.Errorf("%w: VirusTotal answered HTTP %d", domain.ErrPlatformUnreachable,
			resp.StatusCode)
	}
	var q overallQuotas
	if err := json.NewDecoder(httpx.LimitReader(resp.Body, httpx.MaxKeyCheckBytes)).Decode(&q); err != nil {
		return domain.KeyCheck{}, checkError(httpx.AnswerError(err, "VirusTotal"))
	}
	check := domain.KeyCheck{Valid: true}
	if l := q.Data.APIRequestsDaily.binding(); l != nil {
		check.Quota = &domain.QuotaUsage{Used: l.Used, Limit: l.Allowed}
		check.Detail = "Up to " + limits(q.Data.APIRequestsDaily) + " API requests a day; a search page uses 1."
		return check, nil
	}
	if l := q.Data.IntelligenceSearchesMonthly.binding(); l != nil {
		check.Detail = fmt.Sprintf("No daily API requests on this key: VirusTotal counts its searches as "+
			"Intelligence searches (%s of %s used this month).", httpx.Thousands(int64(l.Used)),
			httpx.Thousands(int64(l.Allowed)))
	}
	return check, nil
}

// limits describes a counter's limits: "20,000 (30,000 for the group)", or the one there is.
func limits(c counter) string {
	var user, group string
	if c.User != nil && c.User.Allowed > 0 {
		user = httpx.Thousands(int64(c.User.Allowed))
	}
	if c.Group != nil && c.Group.Allowed > 0 {
		group = httpx.Thousands(int64(c.Group.Allowed))
	}
	switch {
	case user != "" && group != "":
		return user + " (" + group + " for the group)"
	case user != "":
		return user
	}
	return group + " for the group"
}

// checkError keeps a key check's timeout from reading as a verdict on the key.
func checkError(err error) error {
	if errors.Is(err, domain.ErrPlatformTimeout) {
		return fmt.Errorf("%w: VirusTotal did not answer in time", domain.ErrPlatformUnreachable)
	}
	return err
}

// get sends an authenticated GET. Errors say what kind of failure it was, never the key or the URL.
func (c Client) get(ctx context.Context, key, pathAndQuery string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+pathAndQuery, nil)
	if err != nil {
		// err holds the URL, with the search terms or the key: never pass it on.
		return nil, errors.New("virustotal: cannot build the request")
	}
	req.Header.Set("x-apikey", key)
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, httpx.TransportError(err, "VirusTotal")
	}
	return resp, nil
}

// apiError is VirusTotal's error body: {"error": {"code": "QuotaExceededError", "message": "…"}}.
type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// readError reads an error body (bounded; best effort: the status decides when it cannot be read).
func readError(resp *http.Response) apiError {
	var body struct {
		Error apiError `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, httpx.MaxErrorBytes)).Decode(&body)
	body.Error.Message = strings.TrimSpace(body.Error.Message)
	return body.Error
}

// keyRejected: 401 (WrongCredentialsError, UserNotActiveError, AuthenticationRequiredError) or 403 (ForbiddenError:
// the key has no access, e.g. to Intelligence search without a premium plan).
func keyRejected(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}
