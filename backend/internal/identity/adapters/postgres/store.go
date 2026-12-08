package postgres

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/identity/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/identity/app/query"
	"github.com/intelcron/intelcron/internal/identity/domain"
)

// Store implements the identity use cases' persistence on PostgreSQL. sqlc types never leave this package.
// Every method adds what it was doing to its errors, once; domain sentinels (domain.ErrNotFound, …) stay
// matchable with errors.Is.
type Store struct{ pool *pgxpool.Pool }

var (
	_ command.Store      = Store{}
	_ command.UsersStore = Store{}
	_ query.Store        = Store{}
	_ query.UsersStore   = Store{}
)

// New returns a Store on pool.
func New(pool *pgxpool.Pool) Store { return Store{pool: pool} }

func (s Store) q() *db.Queries { return db.New(s.pool) }

// failedSignInRetention is how long failed sign-ins are kept: well past the rate limit's window.
const failedSignInRetention = 24 * time.Hour

// UserByEmail implements command.Store. There is one Organization per instance (docs/PRODUCT.md), so the
// email alone finds the user.
func (s Store) UserByEmail(ctx context.Context, email string) (domain.User, error) {
	r, err := s.q().UserByEmail(ctx, email)
	if err != nil {
		return domain.User{}, fmt.Errorf("user by email: %w", notFound(err))
	}
	return userWithHash(r), nil
}

// UserByID implements query.Store.
func (s Store) UserByID(ctx context.Context, id string) (domain.User, error) {
	uid, err := toUUID(id)
	if err != nil {
		return domain.User{}, domain.ErrNotFound
	}
	r, err := s.q().UserByID(ctx, uid)
	if err != nil {
		return domain.User{}, fmt.Errorf("user by id: %w", notFound(err))
	}
	return userWithHash(r), nil
}

// RecordSignInAttempt implements command.Store; it also prunes failures older than failedSignInRetention.
func (s Store) RecordSignInAttempt(
	ctx context.Context,
	email string,
	ip netip.Addr,
	since time.Time,
) (int64, domain.SignInFailures, error) {
	q := s.q()
	id, err := q.RecordSignInAttempt(ctx, db.RecordSignInAttemptParams{Email: email, ClientIp: ip})
	if err != nil {
		return 0, domain.SignInFailures{}, fmt.Errorf("record sign-in attempt: %w", err)
	}
	r, err := q.RecentSignInFailures(
		ctx,
		db.RecentSignInFailuresParams{Email: email, ClientIp: ip, Since: ts(since), Own: id},
	)
	if err != nil {
		return 0, domain.SignInFailures{}, fmt.Errorf("count sign-in failures: %w", err)
	}
	if err := q.PruneSignInFailures(ctx, ts(since.Add(-failedSignInRetention))); err != nil {
		return 0, domain.SignInFailures{}, fmt.Errorf("prune sign-in failures: %w", err)
	}
	return id, domain.SignInFailures{
		ByEmail: int(r.ByEmail), ByIP: int(r.ByIp),
		OldestByEmail: r.OldestByEmail.Time, OldestByIP: r.OldestByIp.Time,
	}, nil
}

// DeleteSignInAttempt implements command.Store.
func (s Store) DeleteSignInAttempt(ctx context.Context, id int64) error {
	if err := s.q().DeleteSignInAttempt(ctx, id); err != nil {
		return fmt.Errorf("delete sign-in attempt: %w", err)
	}
	return nil
}

// ClearSignInFailures implements command.Store.
func (s Store) ClearSignInFailures(ctx context.Context, email string) error {
	if err := s.q().DeleteSignInFailures(ctx, email); err != nil {
		return fmt.Errorf("clear sign-in failures: %w", err)
	}
	return nil
}

// CreateSession implements command.Store.
func (s Store) CreateSession(ctx context.Context, tokenHash []byte, userID, orgID string, expiresAt time.Time) error {
	uid, err := toUUID(userID)
	if err != nil {
		return err
	}
	oid, err := toUUID(orgID)
	if err != nil {
		return err
	}
	err = s.q().CreateSession(ctx, db.CreateSessionParams{
		TokenHash: tokenHash,
		UserID:    uid,
		OrgID:     oid,
		ExpiresAt: ts(expiresAt),
	})
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

// Session implements query.Store.
func (s Store) Session(ctx context.Context, tokenHash []byte) (query.SessionRecord, error) {
	r, err := s.q().SessionPrincipal(ctx, tokenHash)
	if err != nil {
		return query.SessionRecord{}, fmt.Errorf("look up session: %w", notFound(err))
	}
	return query.SessionRecord{
		UserID: uuidString(r.UserID),
		OrgID:  uuidString(r.OrgID),
		Role:   domain.Role(r.Role),
		SessionState: domain.SessionState{
			LastSeenAt: r.LastSeenAt.Time,
			ExpiresAt:  r.ExpiresAt.Time,
			UserActive: r.Active,
		},
	}, nil
}

// TouchSession implements query.Store.
func (s Store) TouchSession(ctx context.Context, tokenHash []byte) error {
	if err := s.q().TouchSession(ctx, tokenHash); err != nil {
		return fmt.Errorf("touch session: %w", err)
	}
	return nil
}

// DeleteSession implements command.Store and query.Store.
func (s Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	if err := s.q().DeleteSession(ctx, tokenHash); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// PasswordSetupTokenUsable implements command.Store.
func (s Store) PasswordSetupTokenUsable(ctx context.Context, tokenHash []byte) (bool, error) {
	ok, err := s.q().PasswordSetupTokenUsable(ctx, tokenHash)
	if err != nil {
		return false, fmt.Errorf("check password setup link: %w", err)
	}
	return ok, nil
}

// CompletePasswordSetup implements command.Store in one transaction.
func (s Store) CompletePasswordSetup(ctx context.Context, tokenHash []byte, passwordHash string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		userID, err := q.UsePasswordSetupToken(ctx, tokenHash)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrTokenInvalid
		}
		if err != nil {
			return err
		}
		if err := q.SetPassword(ctx, db.SetPasswordParams{ID: userID, PasswordHash: &passwordHash}); err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, userID)
	})
	if err != nil {
		return fmt.Errorf("complete password setup: %w", err)
	}
	return nil
}

// CreateAdmin implements command.Store in one transaction. There is one Organization per instance
// (docs/PRODUCT.md): the first one, created here on a fresh install.
func (s Store) CreateAdmin(
	ctx context.Context,
	orgName, email, displayName string,
	tokenHash []byte,
	tokenExpiresAt time.Time,
) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		var orgID pgtype.UUID
		org, err := q.FirstOrganization(ctx)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if orgName == "" {
				return errors.New("no Organization yet: give its name (--organization)")
			}
			if orgID, err = q.CreateOrganization(ctx, orgName); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			orgID = org.ID
		}
		row, err := q.CreateUser(
			ctx,
			db.CreateUserParams{OrgID: orgID, Email: email, DisplayName: displayName, Role: string(domain.Admin)},
		)
		if isUniqueViolation(err) {
			return domain.ErrEmailTaken
		}
		if err != nil {
			return err
		}
		return q.CreatePasswordSetupToken(ctx, db.CreatePasswordSetupTokenParams{
			TokenHash: tokenHash, UserID: row.ID, Purpose: string(domain.PurposeInvite), ExpiresAt: ts(tokenExpiresAt),
		})
	})
	if err != nil {
		return fmt.Errorf("create admin: %w", err)
	}
	return nil
}

// userWithHash maps a user row with its password hash, for signing in.
func userWithHash(r db.User) domain.User {
	u := listedUser(r)
	if r.PasswordHash != nil {
		u.PasswordHash = *r.PasswordHash
	}
	return u
}

// listedUser maps a user row without its password hash (only PasswordSet), for everything but signing in.
func listedUser(r db.User) domain.User {
	u := domain.User{
		ID: uuidString(r.ID), OrgID: uuidString(r.OrgID), Email: r.Email, DisplayName: r.DisplayName,
		Role: domain.Role(r.Role), PasswordSet: r.PasswordHash != nil, Active: r.Active, CreatedAt: r.CreatedAt.Time,
	}
	if r.OidcSubject != nil {
		u.OIDCSubject = *r.OidcSubject
	}
	return u
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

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
	b := u.Bytes
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}
