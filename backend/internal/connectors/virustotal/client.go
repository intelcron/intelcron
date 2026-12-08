// Package virustotal is the VirusTotal Connector (ADR-0015): the official vt-go client where it fits (backend
// rules), else a thin REST client, and the extractor for its Intelligence search Results.
//
// Boilerplate only (docs/ROADMAP.md item 1c): the client and the extractor return errors and New registers
// neither, so the app still says VirusTotal is not available. The details below come from VirusTotal's public API
// documentation and are to be confirmed with a real key.
package virustotal

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors/internal/httpx"
)

// DefaultBaseURL is VirusTotal's API (to confirm); INTELCRON_VIRUSTOTAL_URL overrides it.
const DefaultBaseURL = "https://www.virustotal.com/api/v3"

// Client calls VirusTotal. Authentication: the API key goes in the x-apikey header. Errors never include the key.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

var (
	_ query.KeyChecker = Client{}
	_ command.Searcher = Client{}
)

// NewClient returns a Client for baseURL (DefaultBaseURL when empty) that logs its calls to log at debug (nil: not).
// Its calls are to use httpx.SearchTimeout and httpx.KeyCheckTimeout, like the other Connectors.
func NewClient(baseURL string, log *slog.Logger) Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: httpx.NewClient(log, domain.VirusTotal)}
}

// CheckKey implements query.KeyChecker: whether the key works, and its plan and credits where VirusTotal shows
// them. To build with GET /users/{key} or its quota endpoint (which one to confirm).
func (c Client) CheckKey(_ context.Context, _ string) (domain.KeyCheck, error) {
	return domain.KeyCheck{}, domain.ErrCheckNotSupported
}
