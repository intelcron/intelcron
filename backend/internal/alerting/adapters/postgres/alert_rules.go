package postgres

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/intelcron/intelcron/internal/alerting/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/app/query"
	"github.com/intelcron/intelcron/internal/alerting/domain"
)

var (
	_ command.AlertRuleStore = Store{}
	_ query.AlertRuleReader  = Store{}
)

// ListAlertRules implements query.AlertRuleReader.
func (s Store) ListAlertRules(ctx context.Context, orgID, queryID string) ([]domain.AlertRule, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	qid, err := toUUID(queryID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	rows, err := s.q().ListAlertRules(ctx, db.ListAlertRulesParams{OrgID: oid, QueryID: qid})
	if err != nil {
		return nil, err
	}
	out := make([]domain.AlertRule, len(rows))
	for i, r := range rows {
		out[i] = ruleFrom(db.AlertRuleByIDRow(r), orgID)
	}
	return out, nil
}

// AlertRule implements command.AlertRuleStore.
func (s Store) AlertRule(ctx context.Context, orgID, queryID, id string) (domain.AlertRule, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return domain.AlertRule{}, err
	}
	qid, err := toUUID(queryID)
	if err != nil {
		return domain.AlertRule{}, domain.ErrNotFound
	}
	rid, err := toUUID(id)
	if err != nil {
		return domain.AlertRule{}, domain.ErrNotFound
	}
	r, err := s.q().AlertRuleByID(ctx, db.AlertRuleByIDParams{OrgID: oid, QueryID: qid, ID: rid})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AlertRule{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.AlertRule{}, err
	}
	return ruleFrom(r, orgID), nil
}

// CreateAlertRule implements command.AlertRuleStore.
func (s Store) CreateAlertRule(ctx context.Context, r domain.AlertRule, createdBy string) (domain.AlertRule, error) {
	p, err := ruleParams(r)
	if err != nil {
		return domain.AlertRule{}, err
	}
	uid, err := toUUID(createdBy)
	if err != nil {
		return domain.AlertRule{}, err
	}
	id, err := s.q().CreateAlertRule(ctx, db.CreateAlertRuleParams{
		OrgID: p.OrgID, QueryID: p.QueryID, Type: p.Type, Enabled: p.Enabled, ChannelID: p.ChannelID,
		NewHitTypes: p.NewHitTypes, VolumeDirection: p.VolumeDirection, VolumeUnit: p.VolumeUnit,
		VolumeThreshold: p.VolumeThreshold, Sensitivity: p.Sensitivity, CreatedBy: uid,
	})
	if err != nil {
		return domain.AlertRule{}, err
	}
	return s.AlertRule(ctx, r.OrgID, r.QueryID, uuidString(id))
}

// UpdateAlertRule implements command.AlertRuleStore.
func (s Store) UpdateAlertRule(ctx context.Context, r domain.AlertRule, version string) (domain.AlertRule, error) {
	micros, err := strconv.ParseInt(version, 10, 64)
	if err != nil {
		return domain.AlertRule{}, domain.ErrVersionMismatch
	}
	p, err := ruleParams(r)
	if err != nil {
		return domain.AlertRule{}, err
	}
	rid, err := toUUID(r.ID)
	if err != nil {
		return domain.AlertRule{}, domain.ErrNotFound
	}
	p.ID, p.Version = rid, pgtype.Timestamptz{Time: time.UnixMicro(micros), Valid: true}
	n, err := s.q().UpdateAlertRule(ctx, p)
	if err != nil {
		return domain.AlertRule{}, err
	}
	if n == 0 {
		return domain.AlertRule{}, domain.ErrVersionMismatch
	}
	return s.AlertRule(ctx, r.OrgID, r.QueryID, r.ID)
}

// DeleteAlertRule implements command.AlertRuleStore.
func (s Store) DeleteAlertRule(ctx context.Context, orgID, queryID, id string) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	qid, err := toUUID(queryID)
	if err != nil {
		return domain.ErrNotFound
	}
	rid, err := toUUID(id)
	if err != nil {
		return domain.ErrNotFound
	}
	n, err := s.q().DeleteAlertRule(ctx, db.DeleteAlertRuleParams{OrgID: oid, QueryID: qid, ID: rid})
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ruleParams maps a rule to the update parameters (create uses the same fields).
func ruleParams(r domain.AlertRule) (db.UpdateAlertRuleParams, error) {
	oid, err := toUUID(r.OrgID)
	if err != nil {
		return db.UpdateAlertRuleParams{}, err
	}
	qid, err := toUUID(r.QueryID)
	if err != nil {
		return db.UpdateAlertRuleParams{}, domain.ErrNotFound
	}
	cid, err := toUUID(r.ChannelID)
	if err != nil {
		return db.UpdateAlertRuleParams{}, domain.InvalidFieldError{Field: "/channelId", Reason: "No such Channel."}
	}
	p := db.UpdateAlertRuleParams{
		OrgID: oid, QueryID: qid, Type: string(r.Type), Enabled: r.Enabled, ChannelID: cid, NewHitTypes: r.NewHitTypes,
	}
	if p.NewHitTypes == nil {
		p.NewHitTypes = []string{}
	}
	if v := r.Volume; v != nil {
		threshold := int32(min(v.Threshold, 1<<31-1)) //nolint:gosec // G115: clamped
		p.VolumeDirection, p.VolumeUnit, p.VolumeThreshold = &v.Direction, &v.Unit, &threshold
	}
	if r.Sensitivity != "" {
		p.Sensitivity = &r.Sensitivity
	}
	return p, nil
}

func ruleFrom(r db.AlertRuleByIDRow, orgID string) domain.AlertRule {
	out := domain.AlertRule{
		ID: uuidString(r.ID), OrgID: orgID, QueryID: uuidString(r.QueryID), Type: domain.RuleType(r.Type),
		Enabled: r.Enabled, ChannelID: uuidString(r.ChannelID), NewHitTypes: r.NewHitTypes,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		Channel: domain.Channel{
			ID: uuidString(r.ChannelID), OrgID: orgID, Name: r.ChannelName, Kind: domain.ChannelKind(r.ChannelKind),
			Target: r.ChannelTarget, CreatedAt: r.ChannelCreatedAt.Time, UpdatedAt: r.ChannelUpdatedAt.Time,
		},
	}
	if r.VolumeDirection != nil && r.VolumeUnit != nil && r.VolumeThreshold != nil {
		out.Volume = &domain.Volume{
			Direction: *r.VolumeDirection,
			Unit:      *r.VolumeUnit,
			Threshold: int(*r.VolumeThreshold),
		}
	}
	if r.Sensitivity != nil {
		out.Sensitivity = *r.Sensitivity
	}
	return out
}
