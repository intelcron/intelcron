// Package censys is the Censys Connector (ADR-0015): a client on Censys's official Go SDK (Censys Platform API v3)
// and the extractor for its search Results.
//
// Built from the SDK and Censys's API documentation without a real key (docs/ROADMAP.md item 1b): the request and
// answer shapes follow the SDK's OpenAPI models, and the test fixtures are synthetic. Confirm both with a real key,
// then replace the fixtures with recorded answers (testdata/requests.md).
package censys

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	censyssdk "github.com/censys/censys-sdk-go"
	"github.com/censys/censys-sdk-go/models/operations"
	"github.com/censys/censys-sdk-go/models/sdkerrors"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors/internal/httpx"
)

// defaultBaseURL is the Censys Platform API; INTELCRON_CENSYS_URL overrides it.
const defaultBaseURL = "https://api.platform.censys.io"

// maxBodyBytes bounds one answer: a page of 100 hosts with all their services stays far below it.
const maxBodyBytes = 64 << 20

// Client calls Censys through its SDK. The Personal Access Token is sent as a Bearer token; OrganizationID is needed
// for Starter and Enterprise accounts and empty for Free ones. Errors never include the token.
type Client struct {
	baseURL        string
	httpClient     *http.Client
	organizationID string
}

var (
	_ query.KeyChecker = Client{}
	_ command.Searcher = Client{}
)

// newClient returns a Client for baseURL (defaultBaseURL when empty) and the Censys organization (empty for a Free
// account) that logs its calls to log at debug (nil: not).
func newClient(baseURL, organizationID string, log *slog.Logger) Client {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return Client{
		baseURL:        strings.TrimRight(baseURL, "/"),
		httpClient:     httpx.NewClient(log, domain.Censys),
		organizationID: organizationID,
	}
}

// call returns an SDK client for one call with key, and the recorder that sees its HTTP answer: a new pair per call,
// as keys differ per user. The SDK's own retries stay off (collection retries pages and keeps the shared rate limit).
func (c Client) call(key string) (*censyssdk.SDK, *recorder) {
	rec := &recorder{http: c.httpClient}
	opts := []censyssdk.SDKOption{
		censyssdk.WithServerURL(c.baseURL),
		censyssdk.WithClient(rec),
		censyssdk.WithSecurity(key),
	}
	if c.organizationID != "" {
		opts = append(opts, censyssdk.WithOrganizationID(c.organizationID))
	}
	return censyssdk.New(opts...), rec
}

// recorder is the SDK's HTTP client for one call: it keeps the answer's status, Retry-After and body (up to
// maxBodyBytes), so Search can store the Results exactly as Censys sent them and errors can be told apart.
//
// A search page is therefore in memory about three times while it is handled: the recorded body, the SDK's own
// decoding (discarded) and Search's. Accepted: the backend rules ask for the official SDK, and it is still one page.
type recorder struct {
	http       *http.Client
	status     int
	retryAfter time.Duration
	body       []byte
}

// Do implements the SDK's HTTPClient.
func (r *recorder) Do(req *http.Request) (*http.Response, error) {
	resp, err := r.http.Do(req) //nolint:gosec // G704: the SDK builds req for the configured Censys base URL
	if err != nil {
		return nil, fmt.Errorf("send censys request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	r.status = resp.StatusCode
	r.retryAfter = httpx.RetryAfter(resp.Header, "Retry-After")
	body, err := httpx.ReadAll(resp.Body, maxBodyBytes)
	if err != nil {
		return nil, fmt.Errorf("read censys response: %w", err)
	}
	r.body = body
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

// platformError turns what the SDK or the HTTP client returned into collection's platform errors, using the status
// the recorder saw. what names the call for messages ("search", "key check").
func platformError(ctx context.Context, err error, rec *recorder, what string) error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return context.Canceled
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return domain.ErrPlatformTimeout
	}
	if rec.status == 0 || rec.body == nil && rec.status < http.StatusBadRequest {
		// No answer, or one that could not be read: a transport failure.
		return httpx.TransportError(err, "Censys")
	}
	switch status := rec.status; {
	case status >= 200 && status < 300:
		// Censys answered, but the SDK could not read it.
		return fmt.Errorf("%w: unexpected answer from Censys", domain.ErrPlatformUnreachable)
	case status == http.StatusUnauthorized:
		return domain.ErrKeyRejected
	case status == http.StatusTooManyRequests:
		return domain.PlatformThrottledError{RetryAfter: rec.retryAfter}
	case status == http.StatusForbidden:
		return fmt.Errorf(
			"%w: Censys refused the %s (403: the key's plan may not include the API, or an organization id is "+
				"needed: CENSYS_ORGANIZATION_ID)",
			domain.ErrPlatformUnreachable, what,
		)
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return domain.QueryRejectedError{Message: problemDetail(err)}
	}
	return fmt.Errorf("%w: Censys answered HTTP %d", domain.ErrPlatformUnreachable, rec.status)
}

// problemDetail is the message of Censys's problem answer (RFC 9457): its detail, else the first error's message.
func problemDetail(err error) string {
	var p *sdkerrors.ErrorModel
	if errors.As(err, &p) {
		if p.Detail != nil && strings.TrimSpace(*p.Detail) != "" {
			return strings.TrimSpace(*p.Detail)
		}
		for _, e := range p.Errors {
			if e.Message != nil && strings.TrimSpace(*e.Message) != "" {
				return strings.TrimSpace(*e.Message)
			}
		}
	}
	return "Censys could not run this query."
}

// CheckKey implements query.KeyChecker with Censys's credit balance, which costs no credits: the Free user balance,
// or the organization's when OrganizationID is set. The balance and reset date go in Balance and the detail; Quota
// stays empty, as Censys sells credits instead of a limit per period.
func (c Client) CheckKey(ctx context.Context, key string) (domain.KeyCheck, error) {
	ctx, cancel := context.WithTimeout(ctx, httpx.KeyCheckTimeout)
	defer cancel()
	sdk, rec := c.call(key)
	balance, resets, err := c.credits(ctx, sdk)
	if err != nil {
		return keyCheckError(platformError(ctx, err, rec, "key check"), rec)
	}
	detail := httpx.Thousands(balance) + " credits left"
	if resets != nil {
		detail += ", resets " + resets.UTC().Format("Jan 2")
	}
	return domain.KeyCheck{
		Valid:   true,
		Balance: &domain.CreditBalance{Left: balance, ResetsAt: resets},
		Detail:  detail + ".",
	}, nil
}

// credits reads the credit balance, and for a Free user its reset date: the organization's when organizationID is
// set, else the user's.
func (c Client) credits(ctx context.Context, sdk *censyssdk.SDK) (int64, *time.Time, error) {
	if c.organizationID != "" {
		res, err := sdk.AccountManagement.GetOrganizationCredits(
			ctx,
			operations.V3AccountmanagementOrgCreditsRequest{OrganizationID: c.organizationID},
		)
		if err != nil {
			return 0, nil, err //nolint:wrapcheck // platformError classifies the SDK's error
		}
		if env := res.ResponseEnvelopeOrganizationCredits; env != nil && env.Result != nil {
			return env.Result.Balance, nil, nil
		}
		return 0, nil, errNoResult
	}
	res, err := sdk.AccountManagement.GetUserCredits(ctx)
	if err != nil {
		return 0, nil, err //nolint:wrapcheck // platformError classifies the SDK's error
	}
	if env := res.ResponseEnvelopeUserCredits; env != nil && env.Result != nil {
		return env.Result.Balance, env.Result.ResetsAt, nil
	}
	return 0, nil, errNoResult
}

// errNoResult reports a 200 answer without the result it should carry: never shown as a balance of 0.
var errNoResult = errors.New("censys: answer without a result")

// keyCheckError turns a failed key check (err from platformError) into its answer: a rejected key is a valid answer
// (Valid false); everything else says the check could not be done.
func keyCheckError(err error, rec *recorder) (domain.KeyCheck, error) {
	switch {
	case errors.Is(err, domain.ErrKeyRejected):
		return domain.KeyCheck{Valid: false, Detail: "Censys rejected this API key."}, nil
	case errors.Is(err, domain.ErrPlatformTimeout):
		return domain.KeyCheck{}, fmt.Errorf("%w: Censys did not answer in time", domain.ErrPlatformUnreachable)
	case errors.As(err, new(domain.PlatformThrottledError)):
		return domain.KeyCheck{}, fmt.Errorf("%w: Censys is rate limiting; try again in a moment",
			domain.ErrPlatformUnreachable)
	case errors.As(err, new(domain.QueryRejectedError)):
		return domain.KeyCheck{}, fmt.Errorf("%w: Censys answered HTTP %d", domain.ErrPlatformUnreachable, rec.status)
	}
	return domain.KeyCheck{}, err
}
