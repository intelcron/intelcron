package urlscan

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// extractorName is the name stored with each sighting from Extract: the format plus the extractor's version. Bump the
// version when Extract's output changes (ADR-0013).
const extractorName = Schema + "/2"

// scanID is a urlscan scan id (a UUID), as ObservableURL accepts it.
var scanID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// sha256Hex is a SHA-256 in lowercase hex, the only hash urlscan searches on (its resources' hashes).
var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// searchQuoter escapes a value for a quoted term in urlscan's search syntax (Elasticsearch query strings).
var searchQuoter = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// New returns the urlscan Connector, with its client as opts says.
func New(opts connectors.Options) connectors.Connector {
	return connectors.Connector{
		ID:            domain.URLScan,
		Client:        newClient(opts.BaseURL, opts.Log),
		Extractors:    inteldomain.Extractors{Schema: {Name: extractorName, Extract: Extract}},
		ObservableURL: ObservableURL,
	}
}

// ObservableURL implements connectors.ObservableURL. With a valid scan id as ref (the Result's task.uuid, as an Alert
// message of a urlscan Query passes it) it is the page of that scan, for every type. Without one (ref comes from
// platform data, so it is checked) it is urlscan's general page for the Observable: an IP's or a domain's page, or a
// search for a URL or a SHA-256; no link for other hashes, ASNs and ports.
func ObservableURL(t inteldomain.ObservableType, value, ref string) string {
	if scanID.MatchString(ref) {
		return "https://pro.urlscan.io/result/" + ref
	}
	const site = "https://urlscan.io/"
	switch t {
	case inteldomain.IP:
		return site + "ip/" + url.PathEscape(value)
	case inteldomain.Domain:
		return site + "domain/" + url.PathEscape(value)
	case inteldomain.URL:
		return site + "search/#" + url.PathEscape(`page.url:"`+searchQuoter.Replace(value)+`"`)
	case inteldomain.Hash:
		if sha256Hex.MatchString(value) {
			return site + "search/#hash:" + value
		}
		return ""
	default:
		return ""
	}
}
