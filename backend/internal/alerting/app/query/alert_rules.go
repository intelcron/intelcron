package query

import (
	"context"

	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// Queries tells alerting about a Query (monitoring's app layer); domain.ErrNotFound when there is none.
type Queries interface {
	Query(ctx context.Context, queryID string) (domain.QueryFacts, error)
}

// AlertRuleReader reads a Query's Alert rules with their Channels (adapters/postgres).
type AlertRuleReader interface {
	ListAlertRules(ctx context.Context, orgID, queryID string) ([]domain.AlertRule, error)
}

// ListAlertRules lists a Query's Alert rules, oldest first. Every signed-in user may read them.
type ListAlertRules struct {
	Queries Queries
	Store   AlertRuleReader
}

// Handle errors: domain.ErrNotFound when the Query is not in the Organization.
func (l ListAlertRules) Handle(ctx context.Context, queryID string) ([]domain.AlertRule, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	q, err := l.Queries.Query(ctx, queryID)
	if err != nil {
		return nil, err
	}
	rules, err := l.Store.ListAlertRules(ctx, p.OrgID, q.ID)
	if err != nil {
		return nil, err
	}
	for i := range rules {
		rules[i].Learning = domain.LearningFor(rules[i], q.CompleteRuns)
	}
	return rules, nil
}
