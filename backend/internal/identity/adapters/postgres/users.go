package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/intelcron/intelcron/internal/identity/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/identity/domain"
)

// ListUsers implements query.UsersStore.
func (s Store) ListUsers(ctx context.Context, orgID string, limit, offset int) ([]domain.User, int, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, 0, err
	}
	q := s.q()
	rows, err := q.ListUsers(ctx, db.ListUsersParams{
		OrgID:  oid,
		Limit:  int32(limit),  //nolint:gosec // G115: bounded by query.MaxPageSize
		Offset: int32(offset), //nolint:gosec // G115: bounded by query.MaxPageSize and the page
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list users: %w", err)
	}
	total, err := q.CountUsers(ctx, oid)
	if err != nil {
		return nil, 0, fmt.Errorf("count users: %w", err)
	}
	users := make([]domain.User, len(rows))
	for i, r := range rows {
		users[i] = listedUser(r)
	}
	return users, int(total), nil
}

// InviteUser implements command.UsersStore in one transaction.
func (s Store) InviteUser(ctx context.Context, u domain.User, link command.SetupLink) (domain.User, error) {
	oid, err := toUUID(u.OrgID)
	if err != nil {
		return domain.User{}, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		row, err := q.CreateUser(
			ctx,
			db.CreateUserParams{OrgID: oid, Email: u.Email, DisplayName: u.DisplayName, Role: string(u.Role)},
		)
		if isUniqueViolation(err) {
			return domain.ErrEmailTaken
		}
		if err != nil {
			return err
		}
		u.ID, u.CreatedAt = uuidString(row.ID), row.CreatedAt.Time
		return q.CreatePasswordSetupToken(ctx, db.CreatePasswordSetupTokenParams{
			TokenHash: link.TokenHash, UserID: row.ID, Purpose: string(link.Purpose), ExpiresAt: ts(link.ExpiresAt),
		})
	})
	if err != nil {
		return domain.User{}, fmt.Errorf("invite user: %w", err)
	}
	return u, nil
}

// ChangeUser implements command.UsersStore: the Organization's active Admins are locked first (in id
// order), then the user, so two concurrent changes cannot both remove the last Admin.
func (s Store) ChangeUser(
	ctx context.Context,
	orgID, userID string,
	change func(domain.User, int) (domain.User, error),
) (domain.User, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return domain.User{}, err
	}
	uid, err := toUUID(userID)
	if err != nil {
		return domain.User{}, domain.ErrNotFound
	}
	var next domain.User
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		admins, err := q.LockActiveAdmins(ctx, oid)
		if err != nil {
			return err
		}
		r, err := q.UserInOrgForUpdate(ctx, db.UserInOrgForUpdateParams{OrgID: oid, ID: uid})
		if err != nil {
			return notFound(err)
		}
		u := listedUser(r)
		if next, err = change(u, int(admins)); err != nil {
			return err
		}
		if err := q.UpdateUserRoleActive(
			ctx,
			db.UpdateUserRoleActiveParams{OrgID: oid, ID: uid, Role: string(next.Role), Active: next.Active},
		); err != nil {
			return err
		}
		if domain.EndsSessions(u, next) {
			if err := q.DeleteUserSessions(ctx, uid); err != nil {
				return err
			}
		}
		if u.Active && !next.Active {
			return q.DeleteUnusedPasswordSetupTokens(ctx, uid)
		}
		return nil
	})
	if err != nil {
		return domain.User{}, fmt.Errorf("change user: %w", err)
	}
	return next, nil
}

// CreateSetupLink implements command.UsersStore in one transaction.
func (s Store) CreateSetupLink(
	ctx context.Context,
	orgID, userID string,
	tokenHash []byte,
	decide func(domain.User) (domain.SetupPurpose, time.Time, error),
) (domain.User, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return domain.User{}, err
	}
	uid, err := toUUID(userID)
	if err != nil {
		return domain.User{}, domain.ErrNotFound
	}
	var u domain.User
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		r, err := q.UserInOrgForUpdate(ctx, db.UserInOrgForUpdateParams{OrgID: oid, ID: uid})
		if err != nil {
			return notFound(err)
		}
		u = listedUser(r)
		purpose, expires, err := decide(u)
		if err != nil {
			return err
		}
		if err := q.DeleteUnusedPasswordSetupTokens(ctx, uid); err != nil {
			return err
		}
		return q.CreatePasswordSetupToken(ctx, db.CreatePasswordSetupTokenParams{
			TokenHash: tokenHash, UserID: uid, Purpose: string(purpose), ExpiresAt: ts(expires),
		})
	})
	if err != nil {
		return domain.User{}, fmt.Errorf("create setup link: %w", err)
	}
	return u, nil
}

// UserNames implements query.NamesStore.
func (s Store) UserNames(ctx context.Context, orgID string, ids []string) (map[string]string, error) {
	oid, err := toUUID(orgID)
	if err != nil {
		return nil, err
	}
	uids := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		if u, err := toUUID(id); err == nil {
			uids = append(uids, u)
		}
	}
	rows, err := s.q().UserNamesByIDs(ctx, db.UserNamesByIDsParams{OrgID: oid, Ids: uids})
	if err != nil {
		return nil, fmt.Errorf("user names: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[uuidString(r.ID)] = r.DisplayName
	}
	return out, nil
}
