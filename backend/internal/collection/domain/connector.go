// Package domain holds the collection context's business types and rules (standard library only).
package domain

import "strings"

// ConnectorID identifies a Connector (glossary: Connector).
type ConnectorID string

// The Connectors (docs/PRODUCT.md: Connector).
const (
	Shodan     ConnectorID = "shodan"
	Censys     ConnectorID = "censys"
	URLScan    ConnectorID = "urlscan"
	VirusTotal ConnectorID = "virustotal"
)

// QuotaPeriod is the period a platform's quota limit applies to.
type QuotaPeriod string

// The QuotaPeriod values.
const (
	PerMonth QuotaPeriod = "month"
	PerDay   QuotaPeriod = "day"
)

// QuotaUnit is how a platform counts quota, e.g. "query credit" per month.
type QuotaUnit struct {
	Singular string
	Plural   string
	Period   QuotaPeriod
}

// Connector is one platform IntelCron can query. These facts are the same for every Organization;
// Organization state (enabled, API key, usage) lives elsewhere.
type Connector struct {
	ID          ConnectorID
	Name        string
	Description string
	Website     string
	// StatusURL is the platform's public status page; empty when it has none.
	StatusURL string
	QuotaUnit QuotaUnit
	// EnvVars names the environment variables that may hold the Organization's API key (ADR-0010): one, or for Censys
	// a service account's client id and client secret, which only work together.
	EnvVars []string
}

// KeySeparator joins the parts of an API key that comes from more than one environment variable.
const KeySeparator = ":"

// EnvKey is the Organization's API key from the environment, read with env (os.Getenv): the values of EnvVars joined
// with KeySeparator, or empty when any of them is not set.
func (c Connector) EnvKey(env func(name string) string) string {
	parts := make([]string, len(c.EnvVars))
	for i, name := range c.EnvVars {
		parts[i] = strings.TrimSpace(env(name))
		if parts[i] == "" {
			return ""
		}
	}
	return strings.Join(parts, KeySeparator)
}

// Catalog returns the Connectors IntelCron supports in the MVP (docs/PRODUCT.md, Scope), in display
// order. Each call returns a fresh slice.
func Catalog() []Connector {
	return []Connector{
		{
			ID:          Shodan,
			Name:        "Shodan",
			Description: "Internet-wide search for exposed devices and services.",
			Website:     "https://www.shodan.io/",
			StatusURL:   "https://status.shodan.io/",
			QuotaUnit:   QuotaUnit{Singular: "query credit", Plural: "query credits", Period: PerMonth},
			EnvVars:     []string{"SHODAN_API_KEY"},
		},
		{
			ID:          Censys,
			Name:        "Censys",
			Description: "Internet-wide host, service and certificate data.",
			Website:     "https://censys.com/",
			StatusURL:   "https://status.censys.com/",
			QuotaUnit:   QuotaUnit{Singular: "query credit", Plural: "query credits", Period: PerMonth},
			EnvVars:     []string{"CENSYS_CLIENT_ID", "CENSYS_CLIENT_SECRET"},
		},
		{
			ID:          URLScan,
			Name:        "urlscan",
			Description: "Scans and searches websites, URLs and phishing pages.",
			Website:     "https://urlscan.io/",
			StatusURL:   "https://status.urlscan.io/",
			QuotaUnit:   QuotaUnit{Singular: "search", Plural: "searches", Period: PerDay},
			EnvVars:     []string{"URLSCAN_API_KEY"},
		},
		{
			ID:          VirusTotal,
			Name:        "VirusTotal",
			Description: "Files, hashes, URLs and domains checked by many security engines.",
			Website:     "https://www.virustotal.com/",
			QuotaUnit:   QuotaUnit{Singular: "API request", Plural: "API requests", Period: PerDay},
			EnvVars:     []string{"VIRUSTOTAL_API_KEY"},
		},
	}
}

// FindConnector returns the catalog entry for id.
func FindConnector(id ConnectorID) (Connector, bool) {
	for _, c := range Catalog() {
		if c.ID == id {
			return c, true
		}
	}
	return Connector{}, false
}
