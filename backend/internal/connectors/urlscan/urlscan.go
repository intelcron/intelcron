package urlscan

import (
	"regexp"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// extractorName is the name stored with each sighting from Extract: the format plus the extractor's version. Bump the
// version when Extract's output changes (ADR-0013).
const extractorName = Schema + "/2"

// scanID is a urlscan scan id (a UUID), as ObservableURL accepts it.
var scanID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// New returns the urlscan Connector, with its client as opts says.
func New(opts connectors.Options) connectors.Connector {
	return connectors.Connector{
		ID:            domain.URLScan,
		Client:        newClient(opts.BaseURL, opts.Log),
		Extractors:    inteldomain.Extractors{Schema: {Name: extractorName, Extract: Extract}},
		ObservableURL: ObservableURL,
	}
}

// ObservableURL implements connectors.ObservableURL: the page of the scan the Observable was last seen in (ref, the
// Result's task.uuid), for every type; no link without a valid scan id (ref comes from platform data).
func ObservableURL(_ inteldomain.ObservableType, _, ref string) string {
	if !scanID.MatchString(ref) {
		return ""
	}
	return "https://pro.urlscan.io/result/" + ref
}
