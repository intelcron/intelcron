// Package query holds the alerting context's read use cases.
package query

import (
	"context"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// ChannelReader reads the Organization's Channels (adapters/postgres).
type ChannelReader interface {
	ListChannels(ctx context.Context, orgID string) ([]domain.Channel, error)
}

// ListChannels lists the Organization's Channels by name. Every signed-in user may read them: Alert rules
// show their Channel.
type ListChannels struct{ Store ChannelReader }

// Handle returns the Channels sorted by name, for any signed-in user.
func (l ListChannels) Handle(ctx context.Context) ([]domain.Channel, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	return l.Store.ListChannels(ctx, p.OrgID)
}
