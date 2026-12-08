package censys

import (
	"net/url"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// extractorName is the name stored with each sighting from Extract: the format plus the extractor's version. Bump the
// version when Extract's output changes (ADR-0013).
const extractorName = Schema + "/1"

// New returns the Censys Connector, with its client as opts says, for the Censys organization (empty for a Free
// account; CENSYS_ORGANIZATION_ID).
func New(opts connectors.Options, organizationID string) connectors.Connector {
	return connectors.Connector{
		ID:            domain.Censys,
		Client:        newClient(opts.BaseURL, organizationID, opts.Log),
		Extractors:    inteldomain.Extractors{Schema: {Name: extractorName, Extract: Extract}},
		ObservableURL: ObservableURL,
	}
}

// ObservableURL implements connectors.ObservableURL: an IP's host page on the Censys Platform; no link for other
// types.
func ObservableURL(t inteldomain.ObservableType, value, _ string) string {
	if t != inteldomain.IP {
		return ""
	}
	return "https://platform.censys.io/hosts/" + url.PathEscape(value)
}
