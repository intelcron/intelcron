package urlscan

import (
	"encoding/json"
	"fmt"

	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// extractResult is the part of a urlscan search Result that holds Observables: the submitted URL (task) and the page
// the scan ended on after redirects (page), with the page's IP and ASN; and the scan's id (task.uuid).
type extractResult struct {
	Task struct {
		UUID   string `json:"uuid"`
		URL    string `json:"url"`
		Domain string `json:"domain"`
	} `json:"task"`
	Page struct {
		URL    string `json:"url"`
		Domain string `json:"domain"`
		IP     string `json:"ip"`
		ASN    string `json:"asn"`
	} `json:"page"`
}

// Extract adds the Observables of one urlscan search Result to set. The extract step calls it (through the
// Extractors that New registers) for every Result of a Run, so set collects the whole Run without duplicates. It
// reads:
//   - the URL and domain that were submitted (task);
//   - the URL and domain the scan ended on (page), which differ from the submitted ones after a redirect;
//   - that page's IP and ASN.
//
// Each Observable gets the scan's id (task.uuid) as its ref, for the link to the scan's page (ObservableURL); the
// search lists the newest scans first, so an Observable in several scans of a Run links the newest.
//
// All values are normalized with intel's Normalize functions (NormalizeURL and the others). A field that is missing
// or not valid adds nothing. Apex domains are not added on their own, and search Results hold no hashes.
//
// Parameters:
//   - raw: one Result as urlscan returned it (a JSON object).
//   - set: the Run's Observables so far; Extract only adds to it.
//
// Returns an error when raw is not JSON or a field has an unexpected JSON type; the extract step then skips the
// Result (it is logged and the Run still succeeds). It is not safe for concurrent use with the same set.
func Extract(raw []byte, set *inteldomain.ObservableSet) error {
	var r extractResult
	if err := json.Unmarshal(raw, &r); err != nil {
		return fmt.Errorf("urlscan result: %w", err)
	}
	set.SetRef(r.Task.UUID)
	set.Put(inteldomain.URL)(inteldomain.NormalizeURL(r.Task.URL))
	set.Put(inteldomain.Domain)(inteldomain.NormalizeDomain(r.Task.Domain))
	set.Put(inteldomain.URL)(inteldomain.NormalizeURL(r.Page.URL))
	set.Put(inteldomain.Domain)(inteldomain.NormalizeDomain(r.Page.Domain))
	set.Put(inteldomain.IP)(inteldomain.NormalizeIP(r.Page.IP))
	set.Put(inteldomain.ASN)(inteldomain.NormalizeASN(r.Page.ASN))
	return nil
}
