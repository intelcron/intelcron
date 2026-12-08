package command

import (
	"context"
	"time"

	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// EventStore is the persistence of Events (adapters/postgres).
type EventStore interface {
	Query(ctx context.Context, orgID, id string) (domain.Query, error)
	Event(ctx context.Context, orgID, queryID, id string) (domain.Event, error)
	CreateEvent(ctx context.Context, e domain.Event, createdBy string) (string, error)
	UpdateEvent(ctx context.Context, e domain.Event) error
	DeleteEvent(ctx context.Context, orgID, queryID, id string) error
}

// queryToChange returns the Query if the signed-in user may change it (its author or an Admin, ADR-0010).
func queryToChange(ctx context.Context, store EventStore, queryID string) (auth.Principal, domain.Query, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return p, domain.Query{}, err
	}
	q, err := store.Query(ctx, p.OrgID, queryID)
	if err != nil {
		return p, q, err
	}
	return p, q, CanChange(p, q)
}

// CreateEvent marks an Event on a Query (docs/PRODUCT.md: Event). Returns the new Event's id.
type CreateEvent struct {
	Store EventStore
	Now   func() time.Time
}

// Handle errors: domain.ErrNotFound, auth.ErrForbidden, domain.InvalidFieldError.
func (c CreateEvent) Handle(ctx context.Context, queryID string, e domain.Event) (string, error) {
	p, q, err := queryToChange(ctx, c.Store, queryID)
	if err != nil {
		return "", err
	}
	e, err = domain.CheckEvent(e, c.Now())
	if err != nil {
		return "", err
	}
	e.OrgID, e.QueryID = p.OrgID, q.ID
	return c.Store.CreateEvent(ctx, e, p.UserID)
}

// UpdateEvent changes an Event.
type UpdateEvent struct {
	Store EventStore
	Now   func() time.Time
}

// Handle errors: domain.ErrNotFound, auth.ErrForbidden, domain.InvalidFieldError.
func (u UpdateEvent) Handle(ctx context.Context, queryID, id string, change domain.EventChange) error {
	p, q, err := queryToChange(ctx, u.Store, queryID)
	if err != nil {
		return err
	}
	e, err := u.Store.Event(ctx, p.OrgID, q.ID, id)
	if err != nil {
		return err
	}
	e, err = domain.ApplyEventChange(e, change, u.Now())
	if err != nil {
		return err
	}
	return u.Store.UpdateEvent(ctx, e)
}

// DeleteEvent removes an Event.
type DeleteEvent struct{ Store EventStore }

// Handle errors: domain.ErrNotFound, auth.ErrForbidden.
func (d DeleteEvent) Handle(ctx context.Context, queryID, id string) error {
	p, q, err := queryToChange(ctx, d.Store, queryID)
	if err != nil {
		return err
	}
	return d.Store.DeleteEvent(ctx, p.OrgID, q.ID, id)
}
