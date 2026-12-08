package virustotal

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// New returns the VirusTotal Connector as far as it is built (docs/ROADMAP.md item 1): no client and no
// extractors yet, so collection cannot search it and Runs on it cannot be extracted. NewClient (with opts) and
// Extract are the stubs to fill in.
func New(_ connectors.Options) connectors.Connector {
	return connectors.Connector{
		ID:            domain.VirusTotal,
		Extractors:    inteldomain.Extractors{},
		ObservableURL: ObservableURL,
	}
}

// ObservableURL implements connectors.ObservableURL: the report of an IP, domain, file (hash) or URL on VirusTotal;
// no link for an ASN or port. A URL's report is addressed by the SHA-256 of the URL, which VirusTotal computes after
// its own normalization: where that differs from IntelCron's (inteldomain.NormalizeURL), the page says the URL is not
// found.
func ObservableURL(t inteldomain.ObservableType, value, _ string) string {
	const gui = "https://www.virustotal.com/gui/"
	switch t {
	case inteldomain.IP:
		return gui + "ip-address/" + url.PathEscape(value)
	case inteldomain.Domain:
		return gui + "domain/" + url.PathEscape(value)
	case inteldomain.Hash:
		return gui + "file/" + url.PathEscape(value)
	case inteldomain.URL:
		sum := sha256.Sum256([]byte(value))
		return gui + "url/" + hex.EncodeToString(sum[:])
	default:
		return ""
	}
}
