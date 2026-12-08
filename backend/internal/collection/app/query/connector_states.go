package query

import (
	"context"

	"github.com/intelcron/intelcron/internal/collection/domain"
)

// ConnectorStates tells other contexts (the scheduler) which Connectors an Organization has enabled. An
// internal call: the caller passes the Organization; no signed-in user is involved.
type ConnectorStates struct{ Store Store }

// Handle returns Connector id → enabled for every Connector (enabled unless switched off).
func (q ConnectorStates) Handle(ctx context.Context, orgID string) (map[string]bool, error) {
	settings, err := q.Store.ConnectorSettings(ctx, orgID)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, c := range domain.Catalog() {
		on, ok := settings[c.ID]
		out[string(c.ID)] = !ok || on
	}
	return out, nil
}
