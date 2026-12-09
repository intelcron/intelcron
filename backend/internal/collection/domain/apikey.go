package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// KeySource says where a Connector's Organization API key comes from (ADR-0010).
type KeySource string

const (
	// KeyFromEnv means an environment variable holds the key (e.g. SHODAN_API_KEY); read-only in the UI, never stored.
	KeyFromEnv KeySource = "env"
	// KeyStored means an Admin entered the key; it is stored encrypted.
	KeyStored KeySource = "stored"
	// KeyNone means there is no Organization key.
	KeyNone KeySource = "none"
)

// API key length bounds (platform keys are tens of characters; this only stops obvious mistakes).
const (
	MinAPIKeyLength = 8
	MaxAPIKeyLength = 512
)

// Errors of Connector settings and API keys.
var (
	ErrUnknownConnector = errors.New("no such Connector")
	ErrKeyFromEnv       = errors.New(
		"this Connector's Organization key is set by an environment variable; change it there",
	)
	ErrKeyStorageOff = errors.New(
		"storing API keys needs INTELCRON_SECRET_KEY; until then, set keys with environment variables",
	)
	ErrNoAPIKey     = errors.New("no API key for this Connector")
	ErrConnectorOff = errors.New("this Connector is disabled for the Organization")
)

// InvalidAPIKeyError explains why an API key is not accepted.
type InvalidAPIKeyError struct{ Reason string }

func (e InvalidAPIKeyError) Error() string { return e.Reason }

// CheckAPIKey trims an API key and checks its shape: no spaces or control characters inside, and a sane
// length. It does not ask the platform whether the key works.
func CheckAPIKey(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(key)
	switch {
	case n < MinAPIKeyLength:
		return "", InvalidAPIKeyError{Reason: fmt.Sprintf("An API key has at least %d characters.", MinAPIKeyLength)}
	case n > MaxAPIKeyLength:
		return "", InvalidAPIKeyError{Reason: fmt.Sprintf("An API key has at most %d characters.", MaxAPIKeyLength)}
	case strings.IndexFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0:
		return "", InvalidAPIKeyError{Reason: "An API key has no spaces or line breaks; paste only the key."}
	}
	return key, nil
}

// Last4 is what the UI may show of a key ("set" + the last 4 characters; ADR-0010). Keys are at least
// MinAPIKeyLength long, so this never shows most of the key.
func Last4(key string) string {
	r := []rune(key)
	if len(r) <= 4 {
		return ""
	}
	return string(r[len(r)-4:])
}

// KeyAssociatedData binds an encrypted key to its Organization, Connector and user (empty for the
// Organization key), so a ciphertext copied to another row cannot be decrypted.
func KeyAssociatedData(orgID string, connector ConnectorID, userID string) []byte {
	return []byte("intelcron/api-key/v1|" + orgID + "|" + string(connector) + "|" + userID)
}

// OrgKeySource decides where the Organization key comes from: the environment variable wins over a
// stored key (the stored one stays, but is not used while the variable is set).
func OrgKeySource(envSet, stored bool) KeySource {
	switch {
	case envSet:
		return KeyFromEnv
	case stored:
		return KeyStored
	default:
		return KeyNone
	}
}

// ErrPlatformUnreachable means the platform could not be asked (network, timeout, rate limit, outage);
// it says nothing about the key.
var ErrPlatformUnreachable = errors.New("the platform could not be reached")

// ErrCheckNotSupported means IntelCron cannot check keys for this Connector yet.
var ErrCheckNotSupported = errors.New("checking keys is not available for this Connector yet")

// QuotaUsage is a platform's quota in its own unit and period (QuotaUnit).
type QuotaUsage struct {
	Used  int
	Limit int
}

// CreditBalance is the credits left on a key, and when they reset (Censys Free accounts); nil ResetsAt when they
// do not reset (an organization's bought credits).
type CreditBalance struct {
	Left     int64
	ResetsAt *time.Time
}

// KeyCheck is what a platform says about an API key.
type KeyCheck struct {
	Valid bool
	// Plan is the platform's name for the key's plan, where it has one.
	Plan string
	// Quota is the key's usage in the Connector's quota unit, where the platform reports it.
	Quota *QuotaUsage
	// Balance is what is left on a platform that sells credits instead of a limit per period (Censys).
	Balance *CreditBalance
	// Unlimited is a key without a limit on the Connector's quota (Shodan's corporate plans); Quota is then nil.
	Unlimited bool
	// Detail is one sentence for the Connectors page: why a key is invalid, or for a valid one what the platform
	// adds (limits, credits left).
	Detail string
}

// RateLimitBusyError means the Connector's shared rate limit has no slot soon enough; try again after
// RetryAfter (ADR-0009: 429 with Retry-After).
type RateLimitBusyError struct{ RetryAfter time.Duration }

func (e RateLimitBusyError) Error() string {
	return fmt.Sprintf("this Connector is busy (shared rate limit); try again in %s", e.RetryAfter.Round(time.Second))
}

// Errors of a platform search (Test search, later Runs).
var (
	// ErrKeyRejected: the platform refused the API key.
	ErrKeyRejected = errors.New("the platform rejected the API key")
	// ErrPlatformTimeout: the platform did not answer in time.
	ErrPlatformTimeout = errors.New("the platform did not answer in time")
	// ErrSearchNotSupported: IntelCron cannot search this Connector yet.
	ErrSearchNotSupported = errors.New("searching this Connector is not available yet")
	// ErrQuotaExhausted: the platform says a quota of the API key is used up (VirusTotal's QuotaExceededError);
	// retrying before it resets does not help.
	ErrQuotaExhausted = errors.New("the platform says a quota of this API key is used up; try again after it resets")
)

// QueryRejectedError reports that the platform refused the query (e.g. its syntax); Message is the platform's own
// words.
type QueryRejectedError struct{ Message string }

func (e QueryRejectedError) Error() string { return "the platform rejected the query: " + e.Message }

// PlatformThrottledError reports that the platform answered 429; RetryAfter is its hint (0 when it gave none).
type PlatformThrottledError struct{ RetryAfter time.Duration }

func (e PlatformThrottledError) Error() string { return "the platform is rate limiting" }

// SearchPage is the first page of a platform search: the total, the raw Results (for Observable extraction; never
// stored by a Test search), their API format, and a short summary per Result for display.
type SearchPage struct {
	// Total is the platform's count of matching Results (some platforms cap it: urlscan at 10,000).
	Total   int
	Schema  string
	Results [][]byte
	Samples []ResultSample
	// Next is the cursor of the next page; empty on the last page. Each Connector keeps its own format (Shodan:
	// a page number, urlscan: search_after values).
	Next string
}

// ResultSample describes one Result in a line: its main indicator and some context (port, product, title).
type ResultSample struct {
	Indicator string
	Context   string
}

// Test search rules (ADR-0009).
const (
	MaxQueryLength          = 2000
	MaxIdempotencyKeyLength = 255
)

var (
	// ErrDuplicateRequest reports that this Idempotency-Key was used in the last 24 hours; the search did not run
	// again.
	ErrDuplicateRequest = errors.New("this Test search already ran (same Idempotency-Key); start a new one")
	// ErrIdempotencyKey reports that the Idempotency-Key header is missing or too long.
	ErrIdempotencyKey = errors.New("send an Idempotency-Key header (up to 255 characters) with each Test search")
)

// InvalidQueryError explains why a query string is not accepted before asking the platform.
type InvalidQueryError struct{ Reason string }

func (e InvalidQueryError) Error() string { return e.Reason }

// CheckQuery trims a query string and checks it is not empty or too long; the platform checks its syntax.
func CheckQuery(q string) (string, error) {
	q = strings.TrimSpace(q)
	switch {
	case q == "":
		return "", InvalidQueryError{Reason: "Enter a query."}
	case utf8.RuneCountInString(q) > MaxQueryLength:
		return "", InvalidQueryError{Reason: fmt.Sprintf("A query has at most %d characters.", MaxQueryLength)}
	}
	return q, nil
}

// TestSearchCost is the estimated quota of one Test search, in the Connector's unit: the first page costs
// one unit (Shodan: 1 query credit for a search with filters).
func TestSearchCost(ConnectorID) int { return 1 }

// CountsPages reports the Connectors whose quota used IntelCron counts itself, one unit per search call, instead of
// reading the platform's usage before and after, as an organization's or group's usage also moves with everyone
// else's searches: Censys (1 credit per call whatever the page size) and VirusTotal (1 API request per page), both
// measured 2026-12-09.
func CountsPages(id ConnectorID) bool { return id == Censys || id == VirusTotal }
