package shodan

import (
	"net/url"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// extractorName is the name stored with each sighting from Extract: the format plus the extractor's version. Bump the
// version when Extract's output changes (ADR-0013).
const extractorName = Schema + "/1"

// New returns the Shodan Connector, with its client as opts says.
func New(opts connectors.Options) connectors.Connector {
	return connectors.Connector{
		ID:            domain.Shodan,
		Client:        newClient(opts.BaseURL, opts.Log),
		Extractors:    inteldomain.Extractors{Schema: {Name: extractorName, Extract: Extract}},
		ObservableURL: ObservableURL,
	}
}

// ObservableURL implements connectors.ObservableURL: an IP's host page on Shodan; no link for other types.
func ObservableURL(t inteldomain.ObservableType, value, _ string) string {
	if t != inteldomain.IP {
		return ""
	}
	return "https://www.shodan.io/host/" + url.PathEscape(value)
}
