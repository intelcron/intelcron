package shodan

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"

	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// extractBanner is the part of a Shodan banner (one Result) that holds Observables.
type extractBanner struct {
	IPStr     string   `json:"ip_str"`
	Port      int      `json:"port"`
	Transport string   `json:"transport"`
	Hostnames []string `json:"hostnames"`
	Domains   []string `json:"domains"`
	ASN       string   `json:"asn"`
	SSL       *struct {
		Cert *struct {
			Subject struct {
				CN string `json:"CN"`
			} `json:"subject"`
		} `json:"cert"`
	} `json:"ssl"`
	HTTP *struct {
		Host string `json:"host"`
	} `json:"http"`
}

// Extract adds the Observables of one Shodan banner to set. The extract step calls it (through the Extractors that
// New registers) for every Result of a Run, so set collects the whole Run without duplicates. It reads:
//   - the IP, and the open port/service as "port/transport" (e.g. "443/tcp");
//   - the hostnames and domains, and the TLS certificate's common name without a leading "*.";
//   - the ASN;
//   - for a web service (a banner with an HTTP part) the URL: https when the banner has TLS, the HTTP Host header
//     as host (else the IP), and the port unless it is the scheme's default.
//
// All values are normalized with intel's Normalize functions (NormalizeIP and the others). A field that is missing
// or not valid adds nothing; a web service without a valid IP and port adds no URL.
//
// Parameters:
//   - raw: one banner as Shodan returned it (a JSON object).
//   - set: the Run's Observables so far; Extract only adds to it.
//
// Returns an error when raw is not JSON or a field has an unexpected JSON type; the extract step then skips the
// Result (it is logged and the Run still succeeds). It is not safe for concurrent use with the same set.
func Extract(raw []byte, set *inteldomain.ObservableSet) error {
	var b extractBanner
	if err := json.Unmarshal(raw, &b); err != nil {
		return fmt.Errorf("shodan banner: %w", err)
	}
	ip, ipOK := inteldomain.NormalizeIP(b.IPStr)
	set.Add(inteldomain.IP, ip, ipOK)
	set.Put(inteldomain.Port)(inteldomain.NormalizePort(b.Port, b.Transport))
	for _, h := range b.Hostnames {
		set.Put(inteldomain.Domain)(inteldomain.NormalizeDomain(h))
	}
	for _, d := range b.Domains {
		set.Put(inteldomain.Domain)(inteldomain.NormalizeDomain(d))
	}
	set.Put(inteldomain.ASN)(inteldomain.NormalizeASN(b.ASN))
	if b.SSL != nil && b.SSL.Cert != nil {
		set.Put(inteldomain.Domain)(inteldomain.NormalizeDomain(strings.TrimPrefix(b.SSL.Cert.Subject.CN, "*.")))
	}
	if b.HTTP != nil && ipOK && b.Port > 0 {
		scheme := "http"
		if b.SSL != nil {
			scheme = "https"
		}
		host := ip
		if d, ok := inteldomain.NormalizeDomain(b.HTTP.Host); ok {
			host = d
		}
		u, ok := inteldomain.NormalizeURL(scheme + "://" + net.JoinHostPort(host, strconv.Itoa(b.Port)) + "/")
		set.Add(inteldomain.URL, u, ok)
	}
	return nil
}
