package command

import (
	"context"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// AlertAcknowledger acknowledges a Query's open Alerts (adapters/postgres).
type AlertAcknowledger interface {
	AcknowledgeAlerts(ctx context.Context, orgID, queryID, by string, ids []string, all bool) (int, error)
}

// MaxAcknowledge bounds the Alerts acknowledged by id in one request.
const MaxAcknowledge = 500

// AcknowledgeAlerts acknowledges open Alerts of a Query, by id or all of them: its author and Admins (docs/PRODUCT.md:
// Alert). Already acknowledged ones stay as they were.
type AcknowledgeAlerts struct {
	Queries Queries
	Store   AlertAcknowledger
}

// Handle returns how many were acknowledged. Errors: auth.ErrForbidden, domain.ErrNotFound, domain.InvalidFieldError.
func (a AcknowledgeAlerts) Handle(ctx context.Context, queryID string, ids []string, all bool) (int, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return 0, err
	}
	switch {
	case all && len(ids) > 0:
		return 0, domain.InvalidFieldError{Field: "/alertIds", Reason: "Send alertIds or all, not both."}
	case !all && len(ids) == 0:
		return 0, domain.InvalidFieldError{Field: "/alertIds", Reason: "Choose the Alerts to acknowledge."}
	case len(ids) > MaxAcknowledge:
		return 0, domain.InvalidFieldError{Field: "/alertIds", Reason: "Acknowledge at most 500 Alerts at once."}
	}
	q, err := a.Queries.Query(ctx, queryID)
	if err != nil {
		return 0, err
	}
	isAdmin, isAuthor := p.Role == auth.RoleAdmin, q.AuthorID == p.UserID
	if !isAdmin && !isAuthor {
		return 0, auth.ErrForbidden
	}
	return a.Store.AcknowledgeAlerts(ctx, p.OrgID, q.ID, p.UserID, ids, all)
}
