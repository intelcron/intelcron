package virustotal

import (
	"context"

	"github.com/intelcron/intelcron/internal/collection/domain"
)

// Schema is the API format of VirusTotal's search Results (a placeholder until the API version is confirmed); New
// will register Extract under this name.
const Schema = "virustotal.intelligence-search.v3"

// PageSize is how many Results one page asks for (to confirm against VirusTotal's limits).
const PageSize = 100

// Search implements command.Searcher: one page (page 1 first) of a VirusTotal search and the total. To build with
// GET /intelligence/search?query=…&limit=… (VT Intelligence: a premium key, to confirm).
//
// Paging: VirusTotal pages with a cursor: Search takes it (empty = the first page) and returns the next one in
// SearchPage.Next.
func (c Client) Search(_ context.Context, _, _, _ string) (domain.SearchPage, error) {
	return domain.SearchPage{}, domain.ErrSearchNotSupported
}
