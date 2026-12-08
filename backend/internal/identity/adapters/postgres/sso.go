package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/intelcron/intelcron/internal/identity/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/identity/domain"
)

var _ command.SSOStore = Store{}

// CreateSSOSignIn implements command.SSOStore; it also removes expired sign-ins.
func (s Store) CreateSSOSignIn(ctx context.Context, a domain.SSOAttempt) error {
	q := s.q()
	if err := q.PruneOIDCSignIns(ctx); err != nil {
		return fmt.Errorf("prune single sign-ons: %w", err)
	}
	err := q.CreateOIDCSignIn(ctx, db.CreateOIDCSignInParams{
		StateHash: a.StateHash, BrowserHash: a.BrowserHash, Nonce: a.Nonce, CodeVerifier: a.CodeVerifier,
		ReturnUrl: a.ReturnURL, ExpiresAt: ts(a.ExpiresAt),
	})
	if err != nil {
		return fmt.Errorf("store single sign-on: %w", err)
	}
	return nil
}

// TakeSSOSignIn implements command.SSOStore.
func (s Store) TakeSSOSignIn(ctx context.Context, stateHash []byte) (domain.SSOAttempt, error) {
	r, err := s.q().TakeOIDCSignIn(ctx, stateHash)
	if err != nil {
		return domain.SSOAttempt{}, fmt.Errorf("take single sign-on: %w", notFound(err))
	}
	return domain.SSOAttempt{
		StateHash: stateHash, BrowserHash: r.BrowserHash, Nonce: r.Nonce, CodeVerifier: r.CodeVerifier,
		ReturnURL: r.ReturnUrl, ExpiresAt: r.ExpiresAt.Time,
	}, nil
}

// SSOUser implements command.SSOStore: in one transaction it finds the user linked to the subject, or links
// or creates one as domain.MatchSSOUser decides.
func (s Store) SSOUser(ctx context.Context, c domain.SSOClaims) (domain.User, error) {
	var user domain.User
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		org, err := q.FirstOrganization(ctx) // one Organization per instance (docs/PRODUCT.md)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("no Organization yet (run create-admin first): %w", err)
		}
		if err != nil {
			return err
		}
		var bySubject, byEmail *domain.User
		r, err := q.UserByOIDCSubjectForUpdate(
			ctx,
			db.UserByOIDCSubjectForUpdateParams{OrgID: org.ID, OidcSubject: &c.Subject},
		)
		switch {
		case err == nil:
			u := listedUser(r)
			bySubject = &u
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		email := domain.NormalizeEmail(c.Email)
		if bySubject == nil && email != "" {
			r, err := q.UserByEmailInOrgForUpdate(ctx, db.UserByEmailInOrgForUpdateParams{OrgID: org.ID, Email: email})
			switch {
			case err == nil:
				u := listedUser(r)
				byEmail = &u
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}
		match, err := domain.MatchSSOUser(bySubject, byEmail, c)
		if err != nil {
			return err
		}
		switch match {
		case domain.SSOUseExisting:
			user = *bySubject
			return nil
		case domain.SSOLinkExisting:
			user = *byEmail
		default:
			row, err := q.CreateUser(
				ctx,
				db.CreateUserParams{
					OrgID:       org.ID,
					Email:       email,
					DisplayName: domain.SSODisplayName(c),
					Role:        string(domain.Viewer),
				},
			)
			if isUniqueViolation(err) {
				// Trying again works: the other sign-in created the user.
				return fmt.Errorf("%w: concurrent first sign-in for this email", domain.ErrSSOFailed)
			}
			if err != nil {
				return err
			}
			user = domain.User{
				ID: uuidString(row.ID), OrgID: uuidString(org.ID), Email: email, DisplayName: domain.SSODisplayName(c),
				Role: domain.Viewer, Active: true, CreatedAt: row.CreatedAt.Time,
			}
		}
		uid, err := toUUID(user.ID)
		if err != nil {
			return err
		}
		if err := q.LinkOIDCSubject(
			ctx,
			db.LinkOIDCSubjectParams{OrgID: org.ID, ID: uid, OidcSubject: &c.Subject},
		); err != nil {
			if isUniqueViolation(err) {
				return fmt.Errorf("%w: subject already linked to another user", domain.ErrSSOFailed)
			}
			return err
		}
		user.OIDCSubject = c.Subject
		return nil
	})
	if err != nil {
		return domain.User{}, fmt.Errorf("single sign-on user: %w", err)
	}
	return user, nil
}
