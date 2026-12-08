package command

import (
	"context"
	"errors"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// Queries tells alerting about a Query of the signed-in user's Organization (monitoring's app layer);
// domain.ErrNotFound when there is none.
type Queries interface {
	Query(ctx context.Context, queryID string) (domain.QueryFacts, error)
}

// AlertRuleStore is the persistence of Alert rules (adapters/postgres).
type AlertRuleStore interface {
	Channel(ctx context.Context, orgID, id string) (domain.Channel, error)
	AlertRule(ctx context.Context, orgID, queryID, id string) (domain.AlertRule, error)
	CreateAlertRule(ctx context.Context, r domain.AlertRule, createdBy string) (domain.AlertRule, error)
	// UpdateAlertRule stores r if it still has the given version (domain.ErrVersionMismatch otherwise).
	UpdateAlertRule(ctx context.Context, r domain.AlertRule, version string) (domain.AlertRule, error)
	DeleteAlertRule(ctx context.Context, orgID, queryID, id string) error
}

// canChange: Admins change any Query's Alert rules, Analysts those of their own Queries (ADR-0010).
func canChange(ctx context.Context, queries Queries, queryID string) (auth.Principal, domain.QueryFacts, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return p, domain.QueryFacts{}, err
	}
	q, err := queries.Query(ctx, queryID)
	if err != nil {
		return p, q, err
	}
	if p.Role != auth.RoleAdmin && q.AuthorID != p.UserID {
		return p, q, auth.ErrForbidden
	}
	return p, q, nil
}

// channelOf checks that the rule's Channel is one of the Organization's.
func channelOf(ctx context.Context, store AlertRuleStore, orgID, id string) error {
	_, err := store.Channel(ctx, orgID, id)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.InvalidFieldError{Field: "/channelId", Reason: "No such Channel."}
	}
	return err
}

// CreateAlertRule adds an Alert rule to a Query (docs/PRODUCT.md: Alert rule).
type CreateAlertRule struct {
	Queries Queries
	Store   AlertRuleStore
}

// Handle errors: domain.ErrNotFound (Query), auth.ErrForbidden, domain.InvalidFieldError.
func (c CreateAlertRule) Handle(ctx context.Context, queryID string, r domain.AlertRule) (domain.AlertRule, error) {
	p, q, err := canChange(ctx, c.Queries, queryID)
	if err != nil {
		return domain.AlertRule{}, err
	}
	r, err = domain.CheckAlertRule(r, q.TrackedTypes)
	if err != nil {
		return domain.AlertRule{}, err
	}
	if err := channelOf(ctx, c.Store, p.OrgID, r.ChannelID); err != nil {
		return domain.AlertRule{}, err
	}
	r.OrgID, r.QueryID = p.OrgID, q.ID
	return c.Store.CreateAlertRule(ctx, r, p.UserID)
}

// UpdateAlertRule changes an Alert rule (incl. turning it on or off) based on the version it was read at.
type UpdateAlertRule struct {
	Queries Queries
	Store   AlertRuleStore
}

// Handle errors: domain.ErrNotFound, auth.ErrForbidden, domain.InvalidFieldError, domain.ErrVersionMismatch.
func (u UpdateAlertRule) Handle(
	ctx context.Context,
	queryID, id, version string,
	c domain.AlertRuleChange,
) (domain.AlertRule, error) {
	p, q, err := canChange(ctx, u.Queries, queryID)
	if err != nil {
		return domain.AlertRule{}, err
	}
	r, err := u.Store.AlertRule(ctx, p.OrgID, q.ID, id)
	if err != nil {
		return domain.AlertRule{}, err
	}
	if version != r.Version() {
		return domain.AlertRule{}, domain.ErrVersionMismatch
	}
	r, err = domain.ApplyAlertRuleChange(r, c, q.TrackedTypes)
	if err != nil {
		return domain.AlertRule{}, err
	}
	if c.ChannelID != nil {
		if err := channelOf(ctx, u.Store, p.OrgID, r.ChannelID); err != nil {
			return domain.AlertRule{}, err
		}
	}
	return u.Store.UpdateAlertRule(ctx, r, version)
}

// DeleteAlertRule removes an Alert rule.
type DeleteAlertRule struct {
	Queries Queries
	Store   AlertRuleStore
}

// Handle errors: domain.ErrNotFound, auth.ErrForbidden.
func (d DeleteAlertRule) Handle(ctx context.Context, queryID, id string) error {
	p, q, err := canChange(ctx, d.Queries, queryID)
	if err != nil {
		return err
	}
	return d.Store.DeleteAlertRule(ctx, p.OrgID, q.ID, id)
}
