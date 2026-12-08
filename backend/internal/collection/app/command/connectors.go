// Package command holds the collection context's state-changing use cases: enabling Connectors and
// setting their API keys (ADR-0010).
package command

import (
	"context"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// Env reads an environment variable (os.Getenv; tests pass a map).
type Env func(name string) string

// StoredKey is an encrypted API key as stored; UserID is empty for the Organization key.
type StoredKey struct {
	OrgID      string
	Connector  domain.ConnectorID
	UserID     string
	Ciphertext []byte
	KeyID      string
	Last4      string
	SetBy      string
}

// Store is the persistence the commands need (implemented by adapters/postgres).
type Store interface {
	SetConnectorEnabled(ctx context.Context, orgID string, connector domain.ConnectorID, enabled bool, by string) error
	SaveAPIKey(ctx context.Context, k StoredKey) error
	DeleteOrgAPIKey(ctx context.Context, orgID string, connector domain.ConnectorID) error
	DeletePersonalAPIKey(ctx context.Context, orgID string, connector domain.ConnectorID, userID string) error
}

// Cipher encrypts keys for storage (platform/secrets).
type Cipher interface {
	Seal(plaintext, associatedData []byte) []byte
	KeyID() string
}

func connector(id domain.ConnectorID) (domain.Connector, error) {
	c, ok := domain.FindConnector(id)
	if !ok {
		return domain.Connector{}, domain.ErrUnknownConnector
	}
	return c, nil
}

// SetConnectorEnabled enables or disables a Connector for the Organization. While disabled, its Queries
// do not run and Test searches on it are blocked; they keep their own status (docs/PRODUCT.md).
type SetConnectorEnabled struct{ Store Store }

// Handle requires an Admin.
func (c SetConnectorEnabled) Handle(ctx context.Context, id domain.ConnectorID, enabled bool) error {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return err
	}
	if _, err := connector(id); err != nil {
		return err
	}
	return c.Store.SetConnectorEnabled(ctx, p.OrgID, id, enabled, p.UserID)
}

// SetOrgAPIKey stores the Organization's key for a Connector, encrypted.
type SetOrgAPIKey struct {
	Store Store
	// Cipher is nil without INTELCRON_SECRET_KEY: then keys cannot be stored.
	Cipher Cipher
	Env    Env
}

// Handle requires an Admin. Errors: domain.ErrUnknownConnector, domain.ErrKeyFromEnv,
// domain.ErrKeyStorageOff, domain.InvalidAPIKeyError.
func (c SetOrgAPIKey) Handle(ctx context.Context, id domain.ConnectorID, apiKey string) error {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return err
	}
	conn, err := connector(id)
	if err != nil {
		return err
	}
	if c.Env != nil && c.Env(conn.EnvVar) != "" {
		return domain.ErrKeyFromEnv
	}
	return save(ctx, c.Store, c.Cipher, p.OrgID, id, "", p.UserID, apiKey)
}

// RemoveOrgAPIKey removes the Organization's stored key for a Connector (a key from an environment
// variable stays).
type RemoveOrgAPIKey struct{ Store Store }

// Handle requires an Admin.
func (c RemoveOrgAPIKey) Handle(ctx context.Context, id domain.ConnectorID) error {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin)
	if err != nil {
		return err
	}
	if _, err := connector(id); err != nil {
		return err
	}
	return c.Store.DeleteOrgAPIKey(ctx, p.OrgID, id)
}

// SetPersonalAPIKey stores the signed-in user's own key for a Connector; their Runs and Test searches
// use it instead of the Organization key.
type SetPersonalAPIKey struct {
	Store  Store
	Cipher Cipher
}

// Handle requires an Analyst or Admin (Viewers do not search).
func (c SetPersonalAPIKey) Handle(ctx context.Context, id domain.ConnectorID, apiKey string) error {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return err
	}
	if _, err := connector(id); err != nil {
		return err
	}
	return save(ctx, c.Store, c.Cipher, p.OrgID, id, p.UserID, p.UserID, apiKey)
}

// RemovePersonalAPIKey removes the signed-in user's own key for a Connector.
type RemovePersonalAPIKey struct{ Store Store }

// Handle requires an Analyst or Admin.
func (c RemovePersonalAPIKey) Handle(ctx context.Context, id domain.ConnectorID) error {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return err
	}
	if _, err := connector(id); err != nil {
		return err
	}
	return c.Store.DeletePersonalAPIKey(ctx, p.OrgID, id, p.UserID)
}

func save(
	ctx context.Context,
	s Store,
	cipher Cipher,
	orgID string,
	id domain.ConnectorID,
	userID, by, raw string,
) error {
	key, err := domain.CheckAPIKey(raw)
	if err != nil {
		return err
	}
	if cipher == nil {
		return domain.ErrKeyStorageOff
	}
	return s.SaveAPIKey(ctx, StoredKey{
		OrgID: orgID, Connector: id, UserID: userID,
		Ciphertext: cipher.Seal([]byte(key), domain.KeyAssociatedData(orgID, id, userID)),
		KeyID:      cipher.KeyID(), Last4: domain.Last4(key), SetBy: by,
	})
}
