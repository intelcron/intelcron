package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/alerting/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/jobs"
)

// Deliveries is the persistence of deliveries; queuing one also inserts its send_alert job in the same
// transaction (ADR-0008).
type Deliveries struct {
	pool     *pgxpool.Pool
	inserter jobs.TxInserter
}

var _ command.DeliveryStore = Deliveries{}

// NewDeliveries returns the delivery store.
func NewDeliveries(pool *pgxpool.Pool, inserter jobs.TxInserter) Deliveries {
	return Deliveries{pool: pool, inserter: inserter}
}

// QueueDelivery implements command.DeliveryStore.
func (s Deliveries) QueueDelivery(ctx context.Context, d domain.Delivery) (bool, error) {
	queued := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		queued, err = queueDelivery(ctx, tx, s.inserter, d)
		return err
	})
	return queued, err
}

// queueDelivery stores a delivery and inserts its send_alert job in tx; false when the rule and Run already have one.
func queueDelivery(ctx context.Context, tx pgx.Tx, inserter jobs.TxInserter, d domain.Delivery) (bool, error) {
	var ids [4]pgtype.UUID
	for i, id := range []string{d.OrgID, d.RuleID, d.RunID, d.ChannelID} {
		u, err := toUUID(id)
		if err != nil {
			return false, err
		}
		ids[i] = u
	}
	n := d.Notification
	var table []byte
	if n.Table != nil {
		var err error
		if table, err = json.Marshal(n.Table); err != nil {
			return false, fmt.Errorf("encode the message's table: %w", err)
		}
	}
	id, err := db.New(tx).InsertDelivery(ctx, db.InsertDeliveryParams{
		OrgID:     ids[0],
		RuleID:    ids[1],
		RunID:     ids[2],
		ChannelID: ids[3],
		Alerts:    int32(d.Alerts), //nolint:gosec // G115: a count of Alerts
		Title:     n.Title,
		Heading:   n.Heading,
		Meta:      n.Meta,
		Tlp:       n.TLP,
		Body:      n.Text,
		TableData: table,
		More:      int32(n.More), //nolint:gosec // G115: a count of Observables
		Link:      n.Link,
		LinkText:  n.LinkText,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // already queued for this rule and Run
	}
	if err != nil {
		return false, err
	}
	_, err = inserter.InsertTx(ctx, tx, jobs.SendAlertArgs{DeliveryID: uuidString(id)}, nil)
	return err == nil, err
}

// Delivery implements command.DeliveryStore.
func (s Deliveries) Delivery(ctx context.Context, id string) (domain.Delivery, error) {
	did, err := toUUID(id)
	if err != nil {
		return domain.Delivery{}, domain.ErrNotFound
	}
	r, err := db.New(s.pool).DeliveryByID(ctx, did)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Delivery{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Delivery{}, err
	}
	var table *domain.Table
	if len(r.TableData) > 0 {
		table = &domain.Table{}
		if err := json.Unmarshal(r.TableData, table); err != nil {
			return domain.Delivery{}, fmt.Errorf("decode the message's table: %w", err)
		}
	}
	return domain.Delivery{
		ID: uuidString(r.ID), OrgID: uuidString(r.OrgID), RuleID: uuidString(r.RuleID), RunID: uuidString(r.RunID),
		ChannelID: uuidString(r.ChannelID), Alerts: int(r.Alerts),
		Notification: domain.Notification{
			Title:    r.Title,
			Heading:  r.Heading,
			Meta:     r.Meta,
			TLP:      r.Tlp,
			Text:     r.Body,
			Table:    table,
			More:     int(r.More),
			Link:     r.Link,
			LinkText: r.LinkText,
		},
		Status: domain.DeliveryStatus(r.Status), Attempts: int(r.Attempts), LastError: r.LastError,
	}, nil
}

// MarkSent implements command.DeliveryStore.
func (s Deliveries) MarkSent(ctx context.Context, id string) error {
	did, err := toUUID(id)
	if err != nil {
		return err
	}
	return db.New(s.pool).MarkDeliverySent(ctx, did)
}

// RecordAttempt implements command.DeliveryStore.
func (s Deliveries) RecordAttempt(ctx context.Context, id, reason string) error {
	did, err := toUUID(id)
	if err != nil {
		return err
	}
	return db.New(s.pool).RecordDeliveryAttempt(ctx, db.RecordDeliveryAttemptParams{ID: did, Reason: reason})
}

// MarkFailed implements command.DeliveryStore.
func (s Deliveries) MarkFailed(ctx context.Context, id, reason string) error {
	did, err := toUUID(id)
	if err != nil {
		return err
	}
	return db.New(s.pool).MarkDeliveryFailed(ctx, db.MarkDeliveryFailedParams{ID: did, Reason: reason})
}
