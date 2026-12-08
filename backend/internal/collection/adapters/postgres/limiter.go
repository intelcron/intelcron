package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/intelcron/intelcron/internal/collection/adapters/postgres/db"
	"github.com/intelcron/intelcron/internal/collection/domain"
)

// Limiter is the rate limit per Connector shared by every process, in PostgreSQL
// (docs/design/run-pipeline.md §3): about one round trip per platform call.
type Limiter struct{ pool *pgxpool.Pool }

// NewLimiter returns a Limiter on pool.
func NewLimiter(pool *pgxpool.Pool) Limiter { return Limiter{pool: pool} }

// Wait takes the next slot for connector and sleeps until it. When the slot is further away than maxWait it
// returns domain.RateLimitBusyError at once (the slot is then lost, which only slows callers down a little).
func (l Limiter) Wait(ctx context.Context, connector domain.ConnectorID, maxWait time.Duration) error {
	slot, err := db.New(l.pool).AcquireConnectorSlot(ctx, string(connector))
	if err != nil {
		return err
	}
	wait := time.Until(slot.Time)
	if wait <= 0 {
		return nil
	}
	if wait > maxWait {
		return domain.RateLimitBusyError{RetryAfter: wait}
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Throttled reports a 429 or timeout: every caller pauses for pause, and the penalty grows.
func (l Limiter) Throttled(ctx context.Context, connector domain.ConnectorID, pause time.Duration) error {
	return db.New(l.pool).ReportConnectorThrottled(ctx, db.ReportConnectorThrottledParams{
		PauseSecs: pause.Seconds(),
		Connector: string(connector),
	})
}

// Succeeded reports a successful call: the penalty shrinks.
func (l Limiter) Succeeded(ctx context.Context, connector domain.ConnectorID) error {
	return db.New(l.pool).ReportConnectorSuccess(ctx, string(connector))
}
