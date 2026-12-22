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
	"github.com/censys/censys-sdk-go/models/components"
	"github.com/censys/censys-sdk-go/models/operations"
	"github.com/censys/censys-sdk-go/models/sdkerrors"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors/internal/httpx"
)

// defaultBaseURL is the Censys Platform API; INTELCRON_CENSYS_URL overrides it.
const defaultBaseURL = "https://api.platform.censys.io"

// Where a service account's client id and secret are exchanged for an access token: Censys's own server, or
// tokenPath on the override of the API address, so a test or stand-in server never gets real credentials sent on.
const (
	defaultTokenURL = "https://oauth2.censys.io/oauth2/token" //nolint:gosec // G101: an address, not a credential
	tokenPath       = "/oauth2/token"                         //nolint:gosec // G101: a path, not a credential
)

// maxBodyBytes bounds one answer: a page of 100 hosts with all their services stays far below it.
const maxBodyBytes = 64 << 20

// Client calls Censys through its SDK. A key is a service account's client id and secret (domain.KeySeparator between
// them; the Organization key from CENSYS_CLIENT_ID and CENSYS_CLIENT_SECRET) or a Personal Access Token (a key entered
// in the UI). The organization id is needed for service accounts and for tokens of Starter and Enterprise accounts, and
// empty for Free ones. Errors never include the key.
//
// One SDK serves every call, as it keeps the service accounts' access tokens in memory and renews them; each call's
// credentials and recorder travel in its context.
type Client struct {
	sdk            *censyssdk.SDK
	tokenURL       string
	organizationID string
}

var (
	_ query.KeyChecker = Client{}
	_ command.Searcher = Client{}
)

// newClient returns a Client for baseURL (defaultBaseURL when empty) and the Censys organization (empty for a Free
// account) that logs its calls to log at debug (nil: not). The SDK's own retries stay off (collection retries pages and
// keeps the shared rate limit).
func newClient(baseURL, organizationID string, log *slog.Logger) Client {
	tokenURL := defaultTokenURL
	if baseURL == "" {
		baseURL = defaultBaseURL
	} else {
		baseURL = strings.TrimRight(baseURL, "/")
		tokenURL = baseURL + tokenPath
	}
	opts := []censyssdk.SDKOption{
		censyssdk.WithServerURL(baseURL),
		censyssdk.WithClient(recordingClient{http: httpx.NewClient(log, domain.Censys), tokenURL: tokenURL}),
		censyssdk.WithSecuritySource(func(ctx context.Context) (components.Security, error) {
			return recorderFrom(ctx).security, nil
		}),
	}
	if organizationID != "" {
		opts = append(opts, censyssdk.WithOrganizationID(organizationID))
	}
	return Client{sdk: censyssdk.New(opts...), tokenURL: tokenURL, organizationID: organizationID}
}

// call returns the context for one SDK call with key, and the recorder that sees its HTTP answer.
func (c Client) call(ctx context.Context, key string) (context.Context, *recorder) {
	rec := &recorder{security: c.security(key)}
	return context.WithValue(ctx, recorderKey{}, rec), rec
}

// security is key as the SDK's credentials: a service account when it has two parts, else a Personal Access Token.
func (c Client) security(key string) components.Security {
	if id, secret, ok := strings.Cut(key, domain.KeySeparator); ok {
		return components.Security{ServiceAccount: &components.SchemeServiceAccount{
			ClientID: id, ClientSecret: secret, TokenURL: c.tokenURL,
		}}
	}
	return components.Security{PersonalAccessToken: censyssdk.Pointer(key)}
}

// recorder holds one call's credentials and keeps its answer's status, Retry-After and body (up to maxBodyBytes), so
// Search can store the Results exactly as Censys sent them and errors can be told apart.
//
// A search page is therefore in memory about three times while it is handled: the recorded body, the SDK's own
// decoding (discarded) and Search's. Accepted: the backend rules ask for the official SDK, and it is still one page.
type recorder struct {
	security   components.Security
	status     int
	retryAfter time.Duration
	body       []byte
}

// recorderKey is the context key of a call's recorder.
type recorderKey struct{}

// recorderFrom returns the recorder of the call ctx belongs to; an empty one outside a call.
func recorderFrom(ctx context.Context) *recorder {
	if rec, ok := ctx.Value(recorderKey{}).(*recorder); ok {
		return rec
	}
	return &recorder{}
}

// recordingClient is the SDK's HTTP client: it records each API answer in its call's recorder, and turns a refused
// access token request into a tokenError.
type recordingClient struct {
	http     *http.Client
	tokenURL string
}

// Do implements the SDK's HTTPClient.
func (c recordingClient) Do(req *http.Request) (*http.Response, error) {
	if req.URL.String() == c.tokenURL {
		return c.requestToken(req)
	}
	rec := recorderFrom(req.Context())
	resp, err := c.http.Do(req) //nolint:gosec // G704: the SDK builds req for the configured Censys base URL
	if err != nil {
		return nil, fmt.Errorf("send censys request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	rec.status = resp.StatusCode
	rec.retryAfter = httpx.RetryAfter(resp.Header, "Retry-After")
	body, err := httpx.ReadAll(resp.Body, maxBodyBytes)
	if err != nil {
		return nil, fmt.Errorf("read censys response: %w", err)
	}
	rec.body = body
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

// requestToken sends a service account's access token request. The SDK shares one request between all calls waiting for
// the same token, so it does not end with the call that happened to start it, only after httpx.KeyCheckTimeout.
func (c recordingClient) requestToken(req *http.Request) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(req.Context()), httpx.KeyCheckTimeout)
	defer cancel()
	resp, err := c.http.Do(req.WithContext(ctx)) //nolint:gosec // G704: tokenURL is Censys's, or from configuration
	if err != nil {
		return nil, fmt.Errorf("send censys token request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, tokenError{status: resp.StatusCode, retryAfter: httpx.RetryAfter(resp.Header, "Retry-After")}
	}
	body, err := httpx.ReadAll(resp.Body, httpx.MaxKeyCheckBytes)
	if err != nil {
		return nil, fmt.Errorf("read censys token response: %w", err)
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

// tokenError reports that Censys refused to give a service account an access token. The SDK wraps it, so every call
// that waited for the token sees it.
type tokenError struct {
	status     int
	retryAfter time.Duration
}

func (e tokenError) Error() string { return fmt.Sprintf("censys token request: HTTP %d", e.status) }

// platformError is e as one of collection's platform errors: an unknown client id or a wrong secret (400 or 401,
// RFC 6749) is a rejected key.
func (e tokenError) platformError() error {
	switch e.status {
	case http.StatusBadRequest, http.StatusUnauthorized:
		return domain.ErrKeyRejected
	case http.StatusTooManyRequests:
		return domain.PlatformThrottledError{RetryAfter: e.retryAfter}
	}
	return fmt.Errorf("%w: Censys answered HTTP %d to the service account's sign-in",
		domain.ErrPlatformUnreachable, e.status)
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
	var refused tokenError
	if errors.As(err, &refused) {
		return refused.platformError()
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
				"needed: CENSYS_ORG_ID)",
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
// or the organization's when organizationID is set. The balance and reset date go in Balance and the detail; Quota
// stays empty, as Censys sells credits instead of a limit per period.
func (c Client) CheckKey(ctx context.Context, key string) (domain.KeyCheck, error) {
	ctx, cancel := context.WithTimeout(ctx, httpx.KeyCheckTimeout)
	defer cancel()
	ctx, rec := c.call(ctx, key)
	balance, resets, err := c.credits(ctx)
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
func (c Client) credits(ctx context.Context) (int64, *time.Time, error) {
	if c.organizationID != "" {
		res, err := c.sdk.AccountManagement.GetOrganizationCredits(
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
	res, err := c.sdk.AccountManagement.GetUserCredits(ctx)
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
