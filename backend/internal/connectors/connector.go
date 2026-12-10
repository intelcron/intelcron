// Package connectors holds the code for each external platform IntelCron queries (docs/PRODUCT.md: Connector), one
// package per platform: its API client (search, key check), its Result formats and the extractor per format, with
// their fixtures (ADR-0015). This package only defines what a Connector package hands to the rest of IntelCron.
//
// The bounded contexts never import these packages: cmd/intelcron builds the Connectors with New in each package and
// gives collection the clients and intel the extractors, through the interfaces those contexts declare (ADR-0007).
package connectors

import (
	"log/slog"

	collectioncmd "github.com/intelcron/intelcron/internal/collection/app/command"
	collectionquery "github.com/intelcron/intelcron/internal/collection/app/query"
	collectiondomain "github.com/intelcron/intelcron/internal/collection/domain"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// Client is what the collection context needs from a platform's API: searching (Test search and Runs) and
// checking an API key.
type Client interface {
	collectioncmd.Searcher
	collectionquery.KeyChecker
}

// Options configure the client every Connector package's New builds.
type Options struct {
	// BaseURL overrides the platform's API address (tests, proxies, a dev stand-in server); empty: the platform's.
	BaseURL string
	// Log gets a debug line per platform call (ADR-0016); nil: none.
	Log *slog.Logger
}

// Connector is one platform as the rest of IntelCron sees it.
//
// Client is nil while the platform's client is not built yet: collection then cannot search it (Test search and
// Runs say it is not available yet). Extractors has one entry per Result format the platform's client stores
// (keyed by that format's Schema); a format without an extractor fails the extract step with "cannot be read
// yet". A Connector keeps the extractors of every format it ever stored, so stored Results can be extracted again.
// ObservableURL links an Observable to its page on the platform's own site (e.g. in an Alert message); nil: none.
type Connector struct {
	ID            collectiondomain.ConnectorID
	Client        Client
	Extractors    inteldomain.Extractors
	ObservableURL ObservableURL
}

// ObservableURL returns the address of an Observable's page on a platform's site, or "" when the platform has no page
// for that type. ref is the id of the Result a Query of this platform last saw it in, as the Connector's extractor
// recorded it (inteldomain.ObservableSet.AddRef), for Alert messages' links (e.g. a urlscan scan); "" for the side
// panel's "Open in" links, which go to the platform's general page for the Observable, whoever found it.
type ObservableURL func(t inteldomain.ObservableType, value, ref string) string
