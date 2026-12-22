package censys

import "slices"

// searchFields are the fields a search asks Censys for; Results hold nothing else, as a full host (banners, HTTP
// bodies, whole certificates) averaged 47 KB in production (ADR-0005, amendment 2026-12-22). A field that is not
// here cannot be extracted later from the Results already stored. Three groups:
//   - what Extract reads;
//   - what a Test search's sample shows. The port, transport and protocol of services also make Censys return
//     matched_services, which it leaves out without them;
//   - certificate and TLS values nothing reads yet, kept for certificate and TLS fingerprints as Observables
//     (tlsFields, certificateFields).
//
// Names are paths in Censys's data model (host, web property, certificate), as in its query language. Never list a
// parent (host.services.tls): it would bring back everything below it.
var searchFields = slices.Concat(
	[]string{
		"host.ip",
		"host.autonomous_system.asn",
		"host.autonomous_system.name",
		"host.services.port",
		"host.services.transport_protocol",
		"host.services.protocol",
		"host.services.ja4tscan.fingerprint",
		"web.hostname",
		"web.port",
	},
	prefixed("host.services.", tlsFields),
	prefixed("host.services.cert.", certificateFields),
	prefixed("web.", tlsFields),
	prefixed("web.cert.", certificateFields),
	prefixed("cert.", certificateFields),
)

// tlsFields describe the TLS server of a host's service or a web property.
var tlsFields = []string{
	"jarm.fingerprint",
	"tls.version_selected",
	"tls.cipher_selected",
	"tls.ja3s",
	"tls.ja4s",
}

// certificateFields identify a certificate: its SHA-256, names (common name and SANs), subject, issuer, validity and
// JA4X.
var certificateFields = []string{
	"fingerprint_sha256",
	"names",
	"parsed.subject_dn",
	"parsed.issuer_dn",
	"parsed.validity_period.not_before",
	"parsed.validity_period.not_after",
	"parsed.ja4x",
}

// prefixed returns fields with prefix before each.
func prefixed(prefix string, fields []string) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = prefix + f
	}
	return out
}
