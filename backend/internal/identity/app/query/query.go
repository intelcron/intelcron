// Package query holds the identity context's read use cases (ADR-0007, ADR-0010): resolving a session to the
// signed-in user, the current user's profile, the Users page list and display names for other contexts.
package query

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/intelcron/intelcron/internal/identity/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// SessionRecord is a stored session joined with its user.
type SessionRecord struct {
	UserID string
	OrgID  string
	Role   domain.Role
	domain.SessionState
}

// Store is the persistence the queries need (implemented by adapters/postgres).
type Store interface {
	Session(ctx context.Context, tokenHash []byte) (SessionRecord, error) // domain.ErrNotFound
	TouchSession(ctx context.Context, tokenHash []byte) error
	DeleteSession(ctx context.Context, tokenHash []byte) error
	UserByID(ctx context.Context, id string) (domain.User, error) // domain.ErrNotFound
}

// touchInterval limits how often a session's last-seen time is written (one write per minute at most).
const touchInterval = time.Minute

// Clock returns the current time (tests use a fixed one).
type Clock func() time.Time

// ErrSessionNotTouched means the session is valid but its last-seen time could not be written. Handle then
// returns the Principal with it: the request may go on (the idle timeout just counts from the last write).
var ErrSessionNotTouched = errors.New("session last-seen time not written")

// Authenticate resolves a session token to the signed-in user (ADR-0010).
type Authenticate struct {
	Store Store
	Now   Clock
}

// Handle returns the Principal, or auth.ErrUnauthenticated for unknown, idle, expired or inactive sessions
// (removing them). When only the last-seen write fails it returns the Principal and an error wrapping
// ErrSessionNotTouched.
func (q Authenticate) Handle(ctx context.Context, token string) (auth.Principal, error) {
	if token == "" {
		return auth.Principal{}, auth.ErrUnauthenticated
	}
	hash := domain.HashToken(token)
	s, err := q.Store.Session(ctx, hash)
	if errors.Is(err, domain.ErrNotFound) {
		return auth.Principal{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return auth.Principal{}, err
	}
	now := q.Now()
	if !domain.SessionValid(s.SessionState, now) {
		if err := q.Store.DeleteSession(ctx, hash); err != nil {
			return auth.Principal{}, err
		}
		return auth.Principal{}, auth.ErrUnauthenticated
	}
	p := auth.Principal{UserID: s.UserID, OrgID: s.OrgID, Role: auth.Role(s.Role)}
	if now.Sub(s.LastSeenAt) >= touchInterval {
		if err := q.Store.TouchSession(ctx, hash); err != nil {
			return p, fmt.Errorf("%w: %w", ErrSessionNotTouched, err)
		}
	}
	return p, nil
}

// Me returns the signed-in user's profile.
type Me struct{ Store Store }

// Handle requires a signed-in user (any role).
func (q Me) Handle(ctx context.Context) (domain.User, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return domain.User{}, err
	}
	u, err := q.Store.UserByID(ctx, p.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, auth.ErrUnauthenticated
	}
	return u, err
}
