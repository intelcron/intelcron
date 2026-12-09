package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/intel/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/intel/app/command"
)

// OrgLocks is the per-Organization lock for Observable state updates: a PostgreSQL advisory lock held for one
// transaction; implements command.OrgLock.
type OrgLocks struct{ pool *pgxpool.Pool }

var _ command.OrgLock = OrgLocks{}

// NewOrgLocks returns OrgLocks on pool.
func NewOrgLocks(pool *pgxpool.Pool) OrgLocks { return OrgLocks{pool: pool} }

// WithOrgLock implements command.OrgLock: the lock ends with the transaction, also when fn fails.
func (l OrgLocks) WithOrgLock(ctx context.Context, orgID string, fn func(version time.Time) error) error {
	if _, err := toUUID(orgID); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		row, err := db.New(tx).LockOrgObservableState(ctx, orgID)
		if err != nil {
			return fmt.Errorf("lock org observable state: %w", err)
		}
		return fn(row.Version.Time)
	})
}
