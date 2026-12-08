package main

import (
	"log/slog"

	alertingdomain "github.com/intelcron/intelcron/internal/alerting/domain"

	collectioncmd "github.com/intelcron/intelcron/internal/collection/app/command"
	collectionquery "github.com/intelcron/intelcron/internal/collection/app/query"
	collectiondomain "github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors"
	"github.com/intelcron/intelcron/internal/connectors/censys"
	"github.com/intelcron/intelcron/internal/connectors/shodan"
	"github.com/intelcron/intelcron/internal/connectors/urlscan"
	"github.com/intelcron/intelcron/internal/connectors/virustotal"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/config"
)

// connectorSet is every platform IntelCron queries (ADR-0015). The bounded contexts never see it: each gets only
// what it needs from it, through the interfaces it declares.
type connectorSet []connectors.Connector

// newConnectors builds the Connectors, with the API addresses from config (overrides for tests and proxies). Their
// clients log each platform call to log at debug (ADR-0016).
func newConnectors(cfg config.Config, log *slog.Logger) connectorSet {
	return connectorSet{
		shodan.New(connectors.Options{BaseURL: cfg.ShodanBaseURL, Log: log}),
		urlscan.New(connectors.Options{BaseURL: cfg.URLScanBaseURL, Log: log}),
		censys.New(connectors.Options{BaseURL: cfg.CensysBaseURL, Log: log}, cfg.CensysOrganizationID),
		virustotal.New(connectors.Options{BaseURL: cfg.VirusTotalBaseURL, Log: log}),
	}
}

// searchers are the clients collection searches with; a Connector without a client is left out, so Test search and
// Runs say it is not available yet.
func (s connectorSet) searchers() map[collectiondomain.ConnectorID]collectioncmd.Searcher {
	out := map[collectiondomain.ConnectorID]collectioncmd.Searcher{}
	for _, c := range s {
		if c.Client != nil {
			out[c.ID] = c.Client
		}
	}
	return out
}

// keyCheckers are the clients collection checks API keys with (the same Connectors as searchers).
func (s connectorSet) keyCheckers() map[collectiondomain.ConnectorID]collectionquery.KeyChecker {
	out := map[collectiondomain.ConnectorID]collectionquery.KeyChecker{}
	for _, c := range s {
		if c.Client != nil {
			out[c.ID] = c.Client
		}
	}
	return out
}

// extractors are intel's extractors for every Result format of every Connector.
func (s connectorSet) extractors() inteldomain.Extractors {
	out := inteldomain.Extractors{}
	for _, c := range s {
		for schema, x := range c.Extractors {
			out[schema] = x
		}
	}
	return out
}

// platformLinks are the Connectors' links to an Observable's page on their platform, for alerting's messages and
// intel's side panel.
type platformLinks map[string]connectors.ObservableURL

// links returns the Connectors' Observable links (a Connector without them is left out).
func (s connectorSet) links() platformLinks {
	out := platformLinks{}
	for _, c := range s {
		if c.ObservableURL != nil {
			out[string(c.ID)] = c.ObservableURL
		}
	}
	return out
}

// ObservableURL implements intel's PlatformLinks.
func (l platformLinks) ObservableURL(connector string, t inteldomain.ObservableType, value, ref string) string {
	if u, ok := l[connector]; ok {
		return u(t, value, ref)
	}
	return ""
}

// ObservableLink implements alerting's PlatformLinks.
func (l platformLinks) ObservableLink(connector string) alertingdomain.ObservableLink {
	u, ok := l[connector]
	if !ok {
		return nil
	}
	return func(observableType, value, ref string) string {
		return u(inteldomain.ObservableType(observableType), value, ref)
	}
}
