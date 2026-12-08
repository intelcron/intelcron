package query

import (
	"context"
	"log/slog"
	"strings"

	"github.com/intelcron/intelcron/internal/collection/domain"
)

// EncryptedKey is a stored key as the resolver reads it.
type EncryptedKey struct {
	Personal   bool
	Ciphertext []byte
	KeyID      string
}

// KeyStore is the persistence the resolver needs.
type KeyStore interface {
	// EncryptedAPIKeys returns the Organization key and userID's personal key for one Connector, if stored.
	EncryptedAPIKeys(
		ctx context.Context,
		orgID string,
		connector domain.ConnectorID,
		userID string,
	) ([]EncryptedKey, error)
	ConnectorSettings(ctx context.Context, orgID string) (map[domain.ConnectorID]bool, error)
}

// KeyOpener decrypts stored keys (platform/secrets).
type KeyOpener interface {
	Open(sealed []byte, keyID string, associatedData []byte) ([]byte, error)
}

// KeyUse says which key a call uses.
type KeyUse string

// The KeyUse values: the user's personal key, or the Organization key from an environment variable or stored.
const (
	UsePersonal KeyUse = "personal"
	UseEnv      KeyUse = "env"
	UseStored   KeyUse = "stored"
)

// ResolvedKey is the API key for one platform call. Key is a secret: it never goes into logs (LogValue
// redacts it) or API responses.
type ResolvedKey struct {
	Key string
	Use KeyUse
}

// LogValue keeps the key out of logs even when a ResolvedKey is logged by mistake.
func (k ResolvedKey) LogValue() slog.Value {
	return slog.GroupValue(slog.String("use", string(k.Use)), slog.String("key", "[REDACTED]"))
}

// ResolveAPIKey picks the key for a Run or Test search by its author (ADR-0010): the author's personal
// key, else the Organization key (environment variable, else stored). It decrypts only the key it uses,
// right before the call. Callers pass the author from the Query or the request, after their own
// permission checks.
type ResolveAPIKey struct {
	Store KeyStore
	// Opener is nil when INTELCRON_SECRET_KEY is not set: stored keys then cannot be used.
	Opener KeyOpener
	Env    Env
}

// Handle returns the key, or domain.ErrConnectorOff, domain.ErrNoAPIKey, domain.ErrKeyStorageOff.
func (q ResolveAPIKey) Handle(
	ctx context.Context,
	orgID, userID string,
	connector domain.ConnectorID,
) (ResolvedKey, error) {
	c, ok := domain.FindConnector(connector)
	if !ok {
		return ResolvedKey{}, domain.ErrUnknownConnector
	}
	settings, err := q.Store.ConnectorSettings(ctx, orgID)
	if err != nil {
		return ResolvedKey{}, err
	}
	if on, ok := settings[connector]; ok && !on {
		return ResolvedKey{}, domain.ErrConnectorOff
	}
	keys, err := q.Store.EncryptedAPIKeys(ctx, orgID, connector, userID)
	if err != nil {
		return ResolvedKey{}, err
	}
	var personal, stored *EncryptedKey
	for i := range keys {
		if keys[i].Personal {
			personal = &keys[i]
		} else {
			stored = &keys[i]
		}
	}
	if personal != nil {
		return q.open(*personal, orgID, connector, userID, UsePersonal)
	}
	if q.Env != nil {
		if env := strings.TrimSpace(q.Env(c.EnvVar)); env != "" {
			return ResolvedKey{Key: env, Use: UseEnv}, nil
		}
	}
	if stored != nil {
		return q.open(*stored, orgID, connector, "", UseStored)
	}
	return ResolvedKey{}, domain.ErrNoAPIKey
}

func (q ResolveAPIKey) open(
	k EncryptedKey,
	orgID string,
	connector domain.ConnectorID,
	userID string,
	use KeyUse,
) (ResolvedKey, error) {
	if q.Opener == nil {
		return ResolvedKey{}, domain.ErrKeyStorageOff
	}
	plain, err := q.Opener.Open(k.Ciphertext, k.KeyID, domain.KeyAssociatedData(orgID, connector, userID))
	if err != nil {
		return ResolvedKey{}, err
	}
	return ResolvedKey{Key: string(plain), Use: use}, nil
}
