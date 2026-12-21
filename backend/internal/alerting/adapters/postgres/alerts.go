package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/alerting/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// Alerts is the persistence of Alerts; firing them also queues their delivery in the same transaction (ADR-0014).
type Alerts struct {
	Store
	inserter jobs.TxInserter
}

var _ command.AlertStore = Alerts{}

// NewAlerts returns the Alert store.
func NewAlerts(pool *pgxpool.Pool, inserter jobs.TxInserter) Alerts {
	return Alerts{Store: New(pool), inserter: inserter}
}

// observableJSON is one Observable in the batch insert.
type observableJSON struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// FireAlerts implements command.AlertStore.
func (s Alerts) FireAlerts(ctx context.Context, f command.AlertFiring) (int, error) {
	if len(f.Alerts) == 0 {
		return 0, nil
	}
	first := f.Alerts[0]
	var ids [4]pgtype.UUID
	for i, id := range []string{first.OrgID, first.QueryID, f.Rule.ID, f.RunID} {
		u, err := toUUID(id)
		if err != nil {
			return 0, err
		}
		ids[i] = u
	}
	n := 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		fired, err := insertAlerts(ctx, db.New(tx), ids, f)
		if err != nil || len(fired) == 0 {
			return err
		}
		n = len(fired)
		_, err = queueDelivery(ctx, tx, s.inserter, domain.Delivery{
			OrgID:        first.OrgID,
			RuleID:       f.Rule.ID,
			RunID:        f.RunID,
			ChannelID:    f.Rule.ChannelID,
			Alerts:       len(fired),
			Notification: f.Message(fired),
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// insertAlerts stores the firing's Alerts and returns those that were new.
func insertAlerts(
	ctx context.Context,
	q *db.Queries,
	ids [4]pgtype.UUID,
	f command.AlertFiring,
) ([]domain.Alert, error) {
	first := f.Alerts[0]
	if first.Observable == nil {
		details, err := json.Marshal(first.Details)
		if err != nil {
			return nil, fmt.Errorf("encode alert details: %w", err)
		}
		rows, err := q.InsertRunAlert(ctx, db.InsertRunAlertParams{
			OrgID:    ids[0],
			QueryID:  ids[1],
			RuleID:   ids[2],
			RunID:    ids[3],
			RuleType: string(f.Rule.Type),
			Details:  details,
		})
		if err != nil || len(rows) == 0 {
			return nil, err
		}
		fired := first
		fired.ID, fired.FiredAt, fired.Status = uuidString(rows[0].ID), rows[0].FiredAt.Time, domain.AlertOpen
		return []domain.Alert{fired}, nil
	}
	type element struct {
		observableJSON
		Details *domain.AlertDetails `json:"details,omitempty"`
	}
	batch := make([]element, 0, len(f.Alerts))
	// The Alerts by Observable, for the fired ones' details and what the message shows but is not stored (the ref
	// for platform links, when the Query first saw it).
	given := map[observableJSON]domain.Alert{}
	for _, a := range f.Alerts {
		if a.Observable != nil {
			o := observableJSON{Type: a.Observable.Type, Value: a.Observable.Value}
			el := element{observableJSON: o}
			if a.Details != (domain.AlertDetails{}) {
				details := a.Details
				el.Details = &details
			}
			batch = append(batch, el)
			given[o] = a
		}
	}
	raw, err := json.Marshal(batch)
	if err != nil {
		return nil, fmt.Errorf("encode alert batch: %w", err)
	}
	rows, err := q.InsertObservableAlerts(ctx, db.InsertObservableAlertsParams{
		OrgID:       ids[0],
		QueryID:     ids[1],
		RuleID:      ids[2],
		RunID:       ids[3],
		RuleType:    string(f.Rule.Type),
		Observables: raw,
	})
	if err != nil {
		return nil, err
	}
	fired := make([]domain.Alert, 0, len(rows))
	for _, r := range rows {
		a := first
		a.ID, a.FiredAt, a.Status = uuidString(r.ID), r.FiredAt.Time, domain.AlertOpen
		o := observableJSON{Type: deref(r.ObservableType), Value: deref(r.ObservableValue)}
		in := given[o]
		a.Details = in.Details
		a.Observable = &domain.ObservableRef{Type: o.Type, Value: o.Value}
		if in.Observable != nil {
			a.Observable.Ref, a.Observable.FirstSeen = in.Observable.Ref, in.Observable.FirstSeen
		}
		fired = append(fired, a)
	}
	return fired, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ListQueryAlerts implements query.AlertReader.
func (s Alerts) ListQueryAlerts(
	ctx context.Context,
	orgID, queryID string,
	f domain.AlertFilter,
) (domain.AlertPage, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return domain.AlertPage{}, err
	}
	qid, err := toUUID(queryID)
	if err != nil {
		return domain.AlertPage{}, domain.ErrNotFound
	}
	var status *string
	if f.Status != "" {
		st := string(f.Status)
		status = &st
	}
	q := db.New(s.pool)
	counts, err := q.CountQueryAlerts(ctx, db.CountQueryAlertsParams{Status: status, OrgID: oid, QueryID: qid})
	if err != nil {
		return domain.AlertPage{}, err
	}
	rows, err := q.ListQueryAlerts(ctx, db.ListQueryAlertsParams{
		OrgID:      oid,
		QueryID:    qid,
		Status:     status,
		PageOffset: int32((f.Page - 1) * f.PageSize), //nolint:gosec // G115: bounded by the page checks
		PageSize:   int32(f.PageSize),                //nolint:gosec // G115: at most 200
	})
	if err != nil {
		return domain.AlertPage{}, err
	}
	page := domain.AlertPage{
		Items: make([]domain.Alert, 0, len(rows)),
		Total: int(counts.Total),
		Open:  int(counts.Open),
	}
	for _, r := range rows {
		a, err := alertFromRow(orgID, queryID, r)
		if err != nil {
			return domain.AlertPage{}, err
		}
		page.Items = append(page.Items, a)
	}
	return page, nil
}

func alertFromRow(orgID, queryID string, r db.ListQueryAlertsRow) (domain.Alert, error) {
	a := domain.Alert{
		ID:             uuidString(r.ID),
		OrgID:          orgID,
		QueryID:        queryID,
		RuleID:         uuidString(r.RuleID),
		RunID:          uuidString(r.RunID),
		Type:           domain.RuleType(r.RuleType),
		Status:         domain.AlertStatus(r.Status),
		FiredAt:        r.FiredAt.Time,
		AcknowledgedBy: uuidString(r.AcknowledgedBy),
	}
	if !r.RuleID.Valid {
		a.RuleID = ""
	}
	if !r.AcknowledgedBy.Valid {
		a.AcknowledgedBy = ""
	}
	if r.AcknowledgedAt.Valid {
		at := r.AcknowledgedAt.Time
		a.AcknowledgedAt = &at
	}
	if r.ObservableType != nil && r.ObservableValue != nil {
		a.Observable = &domain.ObservableRef{Type: *r.ObservableType, Value: *r.ObservableValue}
	}
	if len(r.Details) > 0 {
		if err := json.Unmarshal(r.Details, &a.Details); err != nil {
			return domain.Alert{}, fmt.Errorf("decode alert details: %w", err)
		}
	}
	if r.DeliveryStatus != "" {
		a.Delivery = &domain.AlertDelivery{Status: domain.DeliveryStatus(r.DeliveryStatus), Error: r.DeliveryError}
	}
	return a, nil
}

// AcknowledgeAlerts implements command.AlertAcknowledger: the given open Alerts of the Query, or all of them.
func (s Alerts) AcknowledgeAlerts(ctx context.Context, orgID, queryID, by string, ids []string, all bool) (int, error) {
	var keys [3]pgtype.UUID
	for i, id := range []string{orgID, queryID, by} {
		u, err := toUUID(id)
		if err != nil {
			return 0, err
		}
		keys[i] = u
	}
	q := db.New(s.pool)
	if all {
		n, err := q.AcknowledgeAllAlerts(
			ctx,
			db.AcknowledgeAllAlertsParams{By: keys[2], OrgID: keys[0], QueryID: keys[1]},
		)
		return int(n), err
	}
	alertIDs := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		u, err := toUUID(id)
		if err != nil {
			continue // not an Alert id: nothing to acknowledge
		}
		alertIDs = append(alertIDs, u)
	}
	n, err := q.AcknowledgeAlerts(
		ctx,
		db.AcknowledgeAlertsParams{By: keys[2], OrgID: keys[0], QueryID: keys[1], Ids: alertIDs},
	)
	return int(n), err
}
