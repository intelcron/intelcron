package postgres

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/alerting/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/app/query"
	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// Store is the alerting context's PostgreSQL store: Channels, Alert rules and bot tokens; Alerts and Deliveries build
// on it.
type Store struct{ pool *pgxpool.Pool }

var (
	_ command.ChannelStore = Store{}
	_ query.ChannelReader  = Store{}
)

// New returns a Store on pool.
func New(pool *pgxpool.Pool) Store { return Store{pool: pool} }

func (s Store) q() *db.Queries { return db.New(s.pool) }

// channelRow is the shape every Channel query returns.
type channelRow struct {
	ID                   pgtype.UUID
	Name, Kind, Target   string
	CreatedAt, UpdatedAt pgtype.Timestamptz
}

func (r channelRow) channel(orgID string) domain.Channel {
	return domain.Channel{
		ID: uuidString(r.ID), OrgID: orgID, Name: r.Name, Kind: domain.ChannelKind(r.Kind), Target: r.Target,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
}

// ListChannels implements query.ChannelReader.
func (s Store) ListChannels(ctx context.Context, orgID string) ([]domain.Channel, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().ListChannels(ctx, oid)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Channel, len(rows))
	for i, r := range rows {
		out[i] = channelRow{
			ID:        r.ID,
			Name:      r.Name,
			Kind:      r.Kind,
			Target:    r.Target,
			CreatedAt: r.CreatedAt,
			UpdatedAt: r.UpdatedAt,
		}.channel(orgID)
		out[i].Rules = int(r.Rules)
		if r.LastStatus != "" {
			out[i].LastDelivery = &domain.LastDelivery{
				Status: domain.DeliveryStatus(r.LastStatus),
				At:     r.LastAt.Time,
				Error:  r.LastError,
			}
		}
	}
	return out, nil
}

// Channel implements command.ChannelStore.
func (s Store) Channel(ctx context.Context, orgID, id string) (domain.Channel, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return domain.Channel{}, err
	}
	cid, err := toUUID(id)
	if err != nil {
		return domain.Channel{}, domain.ErrNotFound
	}
	r, err := s.q().ChannelByID(ctx, db.ChannelByIDParams{OrgID: oid, ID: cid})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Channel{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Channel{}, err
	}
	return channelRow(r).channel(orgID), nil
}

// CreateChannel implements command.ChannelStore.
func (s Store) CreateChannel(ctx context.Context, c domain.Channel, createdBy string) (domain.Channel, error) {
	oid, err := toUUID(c.OrgID)
	if err != nil {
		return domain.Channel{}, err
	}
	uid, err := toUUID(createdBy)
	if err != nil {
		return domain.Channel{}, err
	}
	r, err := s.q().
		CreateChannel(ctx, db.CreateChannelParams{
			OrgID:     oid,
			Name:      c.Name,
			Kind:      string(c.Kind),
			Target:    c.Target,
			CreatedBy: uid,
		})
	if isNameTaken(err) {
		return domain.Channel{}, domain.ErrChannelNameTaken
	}
	if err != nil {
		return domain.Channel{}, err
	}
	return channelRow(r).channel(c.OrgID), nil
}

// UpdateChannel implements command.ChannelStore.
func (s Store) UpdateChannel(ctx context.Context, c domain.Channel) (domain.Channel, error) {
	oid, err := toUUID(c.OrgID)
	if err != nil {
		return domain.Channel{}, err
	}
	cid, err := toUUID(c.ID)
	if err != nil {
		return domain.Channel{}, domain.ErrNotFound
	}
	r, err := s.q().
		UpdateChannel(ctx, db.UpdateChannelParams{
			OrgID:  oid,
			ID:     cid,
			Name:   c.Name,
			Kind:   string(c.Kind),
			Target: c.Target,
		})
	if isNameTaken(err) {
		return domain.Channel{}, domain.ErrChannelNameTaken
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Channel{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Channel{}, err
	}
	return channelRow(r).channel(c.OrgID), nil
}

// DeleteChannel implements command.ChannelStore.
func (s Store) DeleteChannel(ctx context.Context, orgID, id string) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	cid, err := toUUID(id)
	if err != nil {
		return domain.ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if _, err := q.ChannelByID(ctx, db.ChannelByIDParams{OrgID: oid, ID: cid}); errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		} else if err != nil {
			return err
		}
		rules, err := q.ChannelRuleCount(ctx, cid)
		if err != nil {
			return err
		}
		if rules > 0 {
			return domain.ChannelInUseError{Rules: int(rules)}
		}
		_, err = q.DeleteChannel(ctx, db.DeleteChannelParams{OrgID: oid, ID: cid})
		if isInUse(err) { // a rule picked it meanwhile
			return domain.ChannelInUseError{Rules: 1}
		}
		return err
	})
}

func isInUse(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func isNameTaken(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "channels_org_name_key"
}

func toUUID(s string) (pgtype.UUID, error) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil {
		return u, fmt.Errorf("invalid id %q: %w", s, err)
	}
	return u, nil
}

func uuidString(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	h := hex.EncodeToString(u.Bytes[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}
