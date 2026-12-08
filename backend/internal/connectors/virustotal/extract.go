package virustotal

import (
	"errors"

	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// errNotImplemented is what Extract returns until it is built (docs/ROADMAP.md item 1c).
var errNotImplemented = errors.New("virustotal extractor: not implemented yet")

// Extract is a placeholder for reading a VirusTotal Intelligence search Result (one file, URL, domain or IP object)
// into Observables. It adds nothing and always returns errNotImplemented. New does not register it, so no Run
// reaches it: extracting a Run with VirusTotal Results fails with "cannot be read yet" instead.
//
// When it is built (docs/ROADMAP.md item 1c), it must at least read the Connector's default Tracked Observable type,
// hash (docs/PRODUCT.md); which other types it reads follows from real responses in testdata/ (single Results in
// testdata/results/), which its tests use as fixtures. Searching may need a premium key, which can change what a
// VirusTotal Query is.
func Extract(_ []byte, _ *inteldomain.ObservableSet) error {
	return errNotImplemented
}
