package virustotal

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// extractorName is the name stored with each sighting from Extract: the format plus the extractor's version. Bump the
// version when Extract's output changes (ADR-0013).
const extractorName = Schema + "/1"

// urlID is a VirusTotal URL id (the SHA-256 of the URL, in hex), as ObservableURL accepts it for a ref.
var urlID = regexp.MustCompile(`^[0-9a-f]{64}$`)

// New returns the VirusTotal Connector, with its client as opts says.
func New(opts connectors.Options) connectors.Connector {
	return connectors.Connector{
		ID:            domain.VirusTotal,
		Client:        newClient(opts.BaseURL, opts.Log),
		Extractors:    inteldomain.Extractors{Schema: {Name: extractorName, Extract: Extract}},
		ObservableURL: ObservableURL,
	}
}

// ObservableURL implements connectors.ObservableURL: the report of an IP, domain, file (hash) or URL on VirusTotal;
// no link for an ASN or port. A URL's report is addressed by its VirusTotal id: the ref Extract recorded (the
// object's id) when there is one, else the SHA-256 of the URL as IntelCron stores it, which misses where VirusTotal
// normalized the URL differently (inteldomain.NormalizeURL).
func ObservableURL(t inteldomain.ObservableType, value, ref string) string {
	const gui = "https://www.virustotal.com/gui/"
	switch t {
	case inteldomain.IP:
		return gui + "ip-address/" + url.PathEscape(value)
	case inteldomain.Domain:
		return gui + "domain/" + url.PathEscape(value)
	case inteldomain.Hash:
		return gui + "file/" + url.PathEscape(value)
	case inteldomain.URL:
		if urlID.MatchString(ref) {
			return gui + "url/" + ref
		}
		sum := sha256.Sum256([]byte(value))
		return gui + "url/" + hex.EncodeToString(sum[:])
	default:
		return ""
	}
}
