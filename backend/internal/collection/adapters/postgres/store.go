package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/collection/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/collection/app/command"
	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
)

// Store implements the collection use cases' persistence on PostgreSQL. sqlc types never leave this package.
type Store struct{ pool *pgxpool.Pool }

var (
	_ command.Store      = Store{}
	_ command.UsageStore = Store{}
	_ query.Store        = Store{}
	_ query.KeyStore     = Store{}
)

// New returns a Store on pool.
func New(pool *pgxpool.Pool) Store { return Store{pool: pool} }

func (s Store) q() *db.Queries { return db.New(s.pool) }

// ConnectorSettings implements query.Store.
func (s Store) ConnectorSettings(ctx context.Context, orgID string) (map[domain.ConnectorID]bool, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().ConnectorSettings(ctx, oid)
	if err != nil {
		return nil, err
	}
	out := make(map[domain.ConnectorID]bool, len(rows))
	for _, r := range rows {
		out[domain.ConnectorID(r.Connector)] = r.Enabled
	}
	return out, nil
}

// ConnectorLastUsed implements query.Store.
func (s Store) ConnectorLastUsed(ctx context.Context, orgID string) (map[domain.ConnectorID]time.Time, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().ConnectorLastUsed(ctx, oid)
	if err != nil {
		return nil, err
	}
	out := make(map[domain.ConnectorID]time.Time, len(rows))
	for _, r := range rows {
		out[domain.ConnectorID(r.Connector)] = r.LastUsedAt.Time
	}
	return out, nil
}

// MarkConnectorUsed implements command.UsageStore.
func (s Store) MarkConnectorUsed(ctx context.Context, orgID string, connector domain.ConnectorID, at time.Time) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	return s.q().MarkConnectorUsed(ctx, db.MarkConnectorUsedParams{
		OrgID:      oid,
		Connector:  string(connector),
		LastUsedAt: pgtype.Timestamptz{Time: at, Valid: true},
	})
}

// APIKeySummaries implements query.Store.
func (s Store) APIKeySummaries(ctx context.Context, orgID, userID string) ([]query.KeySummary, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	uid, err := toUUID(userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().APIKeySummaries(ctx, db.APIKeySummariesParams{OrgID: oid, UserID: uid})
	if err != nil {
		return nil, err
	}
	out := make([]query.KeySummary, len(rows))
	for i, r := range rows {
		out[i] = query.KeySummary{Connector: domain.ConnectorID(r.Connector), Personal: r.UserID.Valid, Last4: r.Last4}
	}
	return out, nil
}

// EncryptedAPIKeys implements query.KeyStore.
func (s Store) EncryptedAPIKeys(
	ctx context.Context,
	orgID string,
	connector domain.ConnectorID,
	userID string,
) ([]query.EncryptedKey, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	var uid pgtype.UUID
	if userID != "" {
		if uid, err = toUUID(userID); err != nil {
			return nil, err
		}
	}
	rows, err := s.q().
		EncryptedAPIKeys(ctx, db.EncryptedAPIKeysParams{OrgID: oid, Connector: string(connector), UserID: uid})
	if err != nil {
		return nil, err
	}
	out := make([]query.EncryptedKey, len(rows))
	for i, r := range rows {
		out[i] = query.EncryptedKey{Personal: r.UserID.Valid, Ciphertext: r.Ciphertext, KeyID: r.KeyID}
	}
	return out, nil
}

// SetConnectorEnabled implements command.Store.
func (s Store) SetConnectorEnabled(
	ctx context.Context,
	orgID string,
	connector domain.ConnectorID,
	enabled bool,
	by string,
) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	uid, err := toUUID(by)
	if err != nil {
		return err
	}
	return s.q().SetConnectorEnabled(ctx, db.SetConnectorEnabledParams{
		OrgID:     oid,
		Connector: string(connector),
		Enabled:   enabled,
		UpdatedBy: uid,
	})
}

// SaveAPIKey implements command.Store (insert or replace).
func (s Store) SaveAPIKey(ctx context.Context, k command.StoredKey) error {
	oid, err := toUUID(k.OrgID)
	if err != nil {
		return err
	}
	var uid pgtype.UUID
	if k.UserID != "" {
		if uid, err = toUUID(k.UserID); err != nil {
			return err
		}
	}
	by, err := toUUID(k.SetBy)
	if err != nil {
		return err
	}
	return s.q().UpsertAPIKey(ctx, db.UpsertAPIKeyParams{
		OrgID: oid, Connector: string(k.Connector), UserID: uid, Ciphertext: k.Ciphertext,
		KeyID: k.KeyID, Last4: k.Last4, SetBy: by,
	})
}

// DeleteOrgAPIKey implements command.Store.
func (s Store) DeleteOrgAPIKey(ctx context.Context, orgID string, connector domain.ConnectorID) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	return s.q().DeleteOrgAPIKey(ctx, db.DeleteOrgAPIKeyParams{OrgID: oid, Connector: string(connector)})
}

// DeletePersonalAPIKey implements command.Store.
func (s Store) DeletePersonalAPIKey(
	ctx context.Context,
	orgID string,
	connector domain.ConnectorID,
	userID string,
) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	uid, err := toUUID(userID)
	if err != nil {
		return err
	}
	return s.q().
		DeletePersonalAPIKey(ctx, db.DeletePersonalAPIKeyParams{OrgID: oid, Connector: string(connector), UserID: uid})
}

func toUUID(s string) (pgtype.UUID, error) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil {
		return u, fmt.Errorf("invalid id %q: %w", s, err)
	}
	return u, nil
}

// ClaimTestSearch implements command.TestSearchStore: false when the Idempotency-Key was used in the last
// 24 hours. It also prunes older markers.
func (s Store) ClaimTestSearch(ctx context.Context, orgID, userID, idempotencyKey string) (bool, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return false, err
	}
	uid, err := toUUID(userID)
	if err != nil {
		return false, err
	}
	q := s.q()
	if err := q.PruneTestSearchRequests(ctx); err != nil {
		return false, err
	}
	n, err := q.ClaimTestSearchRequest(
		ctx,
		db.ClaimTestSearchRequestParams{OrgID: oid, UserID: uid, IdempotencyKey: idempotencyKey},
	)
	return n == 1, err
}
