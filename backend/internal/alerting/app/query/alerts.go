package query

import (
	"context"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// AlertReader reads a Query's Alerts (adapters/postgres).
type AlertReader interface {
	ListQueryAlerts(ctx context.Context, orgID, queryID string, f domain.AlertFilter) (domain.AlertPage, error)
}

// UserNames gives display names of the Organization's users (the identity context's app layer).
type UserNames interface {
	UserNames(ctx context.Context, orgID string, ids []string) (map[string]string, error)
}

// ListAlerts lists the Alerts a Query's rules fired, newest first, with who acknowledged them. Every signed-in user
// who can read the Query may.
type ListAlerts struct {
	Queries Queries
	Store   AlertReader
	Users   UserNames
}

// Handle errors: domain.ErrNotFound, domain.InvalidFieldError.
func (l ListAlerts) Handle(ctx context.Context, queryID string, f domain.AlertFilter) (domain.AlertPage, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return domain.AlertPage{}, err
	}
	f, err = domain.CheckAlertFilter(f)
	if err != nil {
		return domain.AlertPage{}, err
	}
	q, err := l.Queries.Query(ctx, queryID)
	if err != nil {
		return domain.AlertPage{}, err
	}
	page, err := l.Store.ListQueryAlerts(ctx, p.OrgID, q.ID, f)
	if err != nil {
		return domain.AlertPage{}, err
	}
	page.Page, page.PageSize = f.Page, f.PageSize
	ids := []string{}
	for _, a := range page.Items {
		if a.AcknowledgedBy != "" {
			ids = append(ids, a.AcknowledgedBy)
		}
	}
	page.Names = map[string]string{}
	if len(ids) > 0 {
		page.Names, err = l.Users.UserNames(ctx, p.OrgID, ids)
		if err != nil {
			return domain.AlertPage{}, err
		}
	}
	return page, nil
}
