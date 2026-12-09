package virustotal

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"

	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// extractObject is the part of a search Result that holds Observables: its type and id, and for a URL the submitted
// and final URL, for an IP address its ASN.
type extractObject struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	Attributes struct {
		URL      string `json:"url"`
		FinalURL string `json:"last_final_url"`
		ASN      int64  `json:"asn"`
	} `json:"attributes"`
}

// Extract adds the Observables of one VirusTotal search Result to set. The extract step calls it (through the
// Extractors that New registers) for every Result of a Run, so set collects the whole Run without duplicates. What
// it reads depends on the object's type:
//   - file: its SHA-256 (the id) as a hash; MD5 and SHA-1 are not added, so one file counts once;
//   - url: the submitted URL and, when a redirect ended elsewhere, the final URL, each with its host as a domain or
//     IP; the submitted URL gets the object's id (the SHA-256 VirusTotal addresses it by) as its ref, for the link
//     to its report (ObservableURL);
//   - domain: the domain (the id);
//   - ip_address: the IP (the id) and its ASN.
//
// Other types (none seen in search answers) add nothing. Links found on a page (outgoing_links), DNS records and
// networks are not hits of the search and are not added. All values are normalized with intel's Normalize
// functions; a field that is missing or not valid adds nothing.
//
// Parameters:
//   - raw: one Result as VirusTotal returned it (a JSON object).
//   - set: the Run's Observables so far; Extract only adds to it.
//
// Returns an error when raw is not JSON or a field has an unexpected JSON type; the extract step then skips the
// Result (it is logged and the Run still succeeds). It is not safe for concurrent use with the same set.
func Extract(raw []byte, set *inteldomain.ObservableSet) error {
	var o extractObject
	if err := json.Unmarshal(raw, &o); err != nil {
		return fmt.Errorf("virustotal result: %w", err)
	}
	set.SetRef("")
	switch o.Type {
	case "file":
		set.Put(inteldomain.Hash)(inteldomain.NormalizeValue(inteldomain.Hash, o.ID))
	case "url":
		addURL(set, o.Attributes.URL, o.ID)
		addURL(set, o.Attributes.FinalURL, "")
	case "domain":
		set.Put(inteldomain.Domain)(inteldomain.NormalizeDomain(o.ID))
	case "ip_address":
		set.Put(inteldomain.IP)(inteldomain.NormalizeIP(o.ID))
		if o.Attributes.ASN > 0 {
			set.Put(inteldomain.ASN)(inteldomain.NormalizeASN(strconv.FormatInt(o.Attributes.ASN, 10)))
		}
	}
	return nil
}

// addURL adds a URL, with ref, and its host without one: a domain, or an IP for a URL like http://203.0.113.7/.
func addURL(set *inteldomain.ObservableSet, raw, ref string) {
	u, ok := inteldomain.NormalizeURL(raw)
	if !ok {
		return
	}
	set.SetRef(ref)
	set.Add(inteldomain.URL, u, true)
	set.SetRef("")
	parsed, err := url.Parse(u)
	if err != nil {
		return
	}
	host := parsed.Hostname()
	if ip, ok := inteldomain.NormalizeIP(host); ok {
		set.Add(inteldomain.IP, ip, true)
		return
	}
	set.Put(inteldomain.Domain)(inteldomain.NormalizeDomain(host))
}
