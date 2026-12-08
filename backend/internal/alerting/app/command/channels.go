// Package command holds the alerting context's state-changing use cases.
package command

import (
	"context"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// ChannelStore is the persistence of Channels (adapters/postgres).
type ChannelStore interface {
	Channel(ctx context.Context, orgID, id string) (domain.Channel, error)
	// CreateChannel returns domain.ErrChannelNameTaken for a name the Organization already uses.
	CreateChannel(ctx context.Context, c domain.Channel, createdBy string) (domain.Channel, error)
	UpdateChannel(ctx context.Context, c domain.Channel) (domain.Channel, error)
	// DeleteChannel returns domain.ChannelInUseError while Alert rules use it.
	DeleteChannel(ctx context.Context, orgID, id string) error
}

// CreateChannel adds a Channel to the Organization. Admins only (docs/PRODUCT.md: Admins manage Channels).
type CreateChannel struct{ Store ChannelStore }

// Handle errors: auth.ErrForbidden, domain.InvalidFieldError, domain.ErrChannelNameTaken.
func (c CreateChannel) Handle(ctx context.Context, ch domain.Channel) (domain.Channel, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return domain.Channel{}, err
	}
	ch, err = domain.CheckChannel(ch)
	if err != nil {
		return domain.Channel{}, err
	}
	ch.OrgID = p.OrgID
	return c.Store.CreateChannel(ctx, ch, p.UserID)
}

// UpdateChannel changes a Channel. Admins only.
type UpdateChannel struct{ Store ChannelStore }

// Handle errors: auth.ErrForbidden, domain.ErrNotFound, domain.InvalidFieldError, domain.ErrChannelNameTaken.
func (u UpdateChannel) Handle(ctx context.Context, id string, change domain.ChannelChange) (domain.Channel, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return domain.Channel{}, err
	}
	ch, err := u.Store.Channel(ctx, p.OrgID, id)
	if err != nil {
		return domain.Channel{}, err
	}
	ch, err = domain.ApplyChannelChange(ch, change)
	if err != nil {
		return domain.Channel{}, err
	}
	return u.Store.UpdateChannel(ctx, ch)
}

// DeleteChannel removes a Channel that no Alert rule uses. Admins only.
type DeleteChannel struct{ Store ChannelStore }

// Handle errors: auth.ErrForbidden, domain.ErrNotFound, domain.ChannelInUseError.
func (d DeleteChannel) Handle(ctx context.Context, id string) error {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return err
	}
	return d.Store.DeleteChannel(ctx, p.OrgID, id)
}
