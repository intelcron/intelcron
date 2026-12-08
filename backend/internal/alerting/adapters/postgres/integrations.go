package postgres

import (
	"context"

	"github.com/intelcron/intelcron/internal/alerting/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// StoredTokens implements command.IntegrationStore: the Organization's stored bot tokens, encrypted.
func (s Store) StoredTokens(ctx context.Context, orgID string) ([]domain.StoredToken, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q().ListIntegrations(ctx, oid)
	if err != nil {
		return nil, err
	}
	out := make([]domain.StoredToken, len(rows))
	for i, r := range rows {
		out[i] = domain.StoredToken{
			Kind:       domain.IntegrationKind(r.Kind),
			Ciphertext: r.Ciphertext,
			KeyID:      r.KeyID,
			Last4:      r.Last4,
		}
		if r.ServerUrl != nil {
			out[i].ServerURL = *r.ServerUrl
		}
	}
	return out, nil
}

// StoreToken implements command.IntegrationStore: sets or replaces a kind's token.
func (s Store) StoreToken(ctx context.Context, orgID, by string, t domain.StoredToken) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	uid, err := toUUID(by)
	if err != nil {
		return err
	}
	var server *string
	if t.ServerURL != "" {
		server = &t.ServerURL
	}
	return s.q().UpsertIntegration(ctx, db.UpsertIntegrationParams{
		OrgID:      oid,
		Kind:       string(t.Kind),
		ServerUrl:  server,
		Ciphertext: t.Ciphertext,
		KeyID:      t.KeyID,
		Last4:      t.Last4,
		SetBy:      uid,
	})
}

// RemoveToken implements command.IntegrationStore.
func (s Store) RemoveToken(ctx context.Context, orgID string, kind domain.IntegrationKind) error {
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	return s.q().DeleteIntegration(ctx, db.DeleteIntegrationParams{OrgID: oid, Kind: string(kind)})
}
