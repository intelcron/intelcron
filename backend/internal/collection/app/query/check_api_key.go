package query

import (
	"context"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// KeyChecker asks a platform about an API key without spending quota (e.g. Shodan's /api-info).
type KeyChecker interface {
	CheckKey(ctx context.Context, key string) (domain.KeyCheck, error)
}

// CheckedKey is the outcome of a key check and which key was checked.
type CheckedKey struct {
	domain.KeyCheck
	Use KeyUse
}

// CheckAPIKey checks the key the signed-in user's searches would use on a Connector (their own key, else
// the Organization key) and reads the platform's plan and quota.
type CheckAPIKey struct {
	Resolve  ResolveAPIKey
	Checkers map[domain.ConnectorID]KeyChecker
}

// Handle requires an Analyst or Admin. Errors: domain.ErrUnknownConnector, domain.ErrCheckNotSupported,
// domain.ErrConnectorOff, domain.ErrNoAPIKey, domain.ErrKeyStorageOff, domain.ErrPlatformUnreachable.
func (q CheckAPIKey) Handle(ctx context.Context, connector domain.ConnectorID) (CheckedKey, error) {
	p, err := auth.RequireRole(ctx, auth.RoleAdmin, auth.RoleAnalyst)
	if err != nil {
		return CheckedKey{}, err
	}
	if _, ok := domain.FindConnector(connector); !ok {
		return CheckedKey{}, domain.ErrUnknownConnector
	}
	checker, ok := q.Checkers[connector]
	if !ok {
		return CheckedKey{}, domain.ErrCheckNotSupported
	}
	key, err := q.Resolve.Handle(ctx, p.OrgID, p.UserID, connector)
	if err != nil {
		return CheckedKey{}, err
	}
	check, err := checker.CheckKey(ctx, key.Key)
	if err != nil {
		return CheckedKey{}, err
	}
	return CheckedKey{KeyCheck: check, Use: key.Use}, nil
}
