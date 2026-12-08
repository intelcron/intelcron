// Package query holds the collection context's read use cases.
package query

import (
	"context"
	"time"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// Env reads an environment variable (os.Getenv; tests pass a map).
type Env func(name string) string

// KeySummary is what may be shown of a stored key: whose it is and its last 4 characters.
type KeySummary struct {
	Connector domain.ConnectorID
	Personal  bool
	Last4     string
}

// Store is the persistence the Connector reads need (implemented by adapters/postgres).
type Store interface {
	// ConnectorSettings returns the enabled flag of Connectors that have one (others are enabled).
	ConnectorSettings(ctx context.Context, orgID string) (map[domain.ConnectorID]bool, error)
	// APIKeySummaries returns the Organization's stored keys and userID's personal keys.
	APIKeySummaries(ctx context.Context, orgID, userID string) ([]KeySummary, error)
	// ConnectorLastUsed returns when each Connector's platform was last called for a Run or a Test search.
	ConnectorLastUsed(ctx context.Context, orgID string) (map[domain.ConnectorID]time.Time, error)
}

// QueryCount is how many Queries a Connector has, and how many of them are Active.
type QueryCount struct{ Total, Active int }

// QueryCounts counts the signed-in user's Organization's Queries per Connector (the monitoring context, through
// its app layer); Connectors without Queries may be missing.
type QueryCounts interface {
	QueryCountsByConnector(ctx context.Context) (map[domain.ConnectorID]QueryCount, error)
}

// ConnectorState is a Connector with the Organization's settings and the signed-in user's own key.
type ConnectorState struct {
	domain.Connector
	Enabled     bool
	OrgKey      domain.KeySource
	OrgKeyLast4 string
	MyKeySet    bool
	MyKeyLast4  string
	Queries     QueryCount
	// LastUsed is zero when the platform was never called for a Run or a Test search.
	LastUsed time.Time
}

// ListConnectors returns the Connector catalog with the Organization's state.
type ListConnectors struct {
	Store   Store
	Queries QueryCounts
	Env     Env
}

// Handle returns all Connectors in display order, with their Query counts and last use. Any signed-in user may
// read it; keys show only their source and last 4 characters (ADR-0010).
func (q ListConnectors) Handle(ctx context.Context) ([]ConnectorState, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	enabled, err := q.Store.ConnectorSettings(ctx, p.OrgID)
	if err != nil {
		return nil, err
	}
	keys, err := q.Store.APIKeySummaries(ctx, p.OrgID, p.UserID)
	if err != nil {
		return nil, err
	}
	lastUsed, err := q.Store.ConnectorLastUsed(ctx, p.OrgID)
	if err != nil {
		return nil, err
	}
	counts, err := q.Queries.QueryCountsByConnector(ctx)
	if err != nil {
		return nil, err
	}
	stored := map[domain.ConnectorID]string{}
	personal := map[domain.ConnectorID]string{}
	for _, k := range keys {
		if k.Personal {
			personal[k.Connector] = k.Last4
		} else {
			stored[k.Connector] = k.Last4
		}
	}
	out := make([]ConnectorState, 0, 4)
	for _, c := range domain.Catalog() {
		s := ConnectorState{Connector: c, Enabled: true, Queries: counts[c.ID], LastUsed: lastUsed[c.ID]}
		if on, ok := enabled[c.ID]; ok {
			s.Enabled = on
		}
		envKey := ""
		if q.Env != nil {
			envKey = q.Env(c.EnvVar)
		}
		storedLast4, hasStored := stored[c.ID]
		s.OrgKey = domain.OrgKeySource(envKey != "", hasStored)
		switch s.OrgKey {
		case domain.KeyFromEnv:
			s.OrgKeyLast4 = domain.Last4(envKey)
		case domain.KeyStored:
			s.OrgKeyLast4 = storedLast4
		case domain.KeyNone:
		}
		s.MyKeyLast4, s.MyKeySet = personal[c.ID]
		out = append(out, s)
	}
	return out, nil
}
