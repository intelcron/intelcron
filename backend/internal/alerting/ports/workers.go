package ports

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/domain"
	"github.com/intelcron/intelcron/internal/platform/jobs"
	"github.com/intelcron/intelcron/internal/platform/logging"
)

// Log keys of the workers' lines (ADR-0016: the fixed keys are in platform/logging).
const (
	keyDeliveryID  = "delivery_id"
	keyRuleID      = "rule_id"
	keyChannelKind = "channel_kind"
	keyAttempts    = "attempts"
	keyReason      = "reason"
	keyAlerts      = "alerts"
	keyRules       = "rules"
	keyGeneration  = "generation"
	keyObservables = "observables"
	keyAdded       = "added"
	keyRemoved     = "removed"
)

// SendAlertWorker sends one delivery to its Channel (ADR-0014). A temporary failure is retried: after the time
// the platform asked for, else with River's backoff; the last attempt marks the delivery failed. Each attempt
// logs a line: sent (info), to be retried (warn) or failed (error), with the Channel kind and the reason, never the
// message.
type SendAlertWorker struct {
	river.WorkerDefaults[jobs.SendAlertArgs]
	Send command.SendDelivery
	// Log is the process logger (required).
	Log *slog.Logger
}

// Work implements river.Worker.
func (w SendAlertWorker) Work(ctx context.Context, job *river.Job[jobs.SendAlertArgs]) error {
	res, err := w.Send.Handle(ctx, job.Args.DeliveryID, job.Attempt >= job.MaxAttempts)
	w.logResult(ctx, job.Args.DeliveryID, res)
	var retry command.RetryError
	if errors.As(err, &retry) && retry.After > 0 {
		return river.JobSnooze(retry.After)
	}
	return err
}

// logResult logs what an attempt did; nothing when there was nothing to send.
func (w SendAlertWorker) logResult(ctx context.Context, deliveryID string, res command.SendResult) {
	if res.Status == "" {
		return
	}
	attrs := []slog.Attr{
		slog.String(keyDeliveryID, deliveryID),
		slog.String(logging.KeyRunID, res.RunID),
		slog.String(keyRuleID, res.RuleID),
		slog.String(keyChannelKind, string(res.Kind)),
		slog.Int(keyAttempts, res.Attempts),
	}
	switch res.Status {
	case domain.DeliverySent:
		w.Log.LogAttrs(ctx, slog.LevelInfo, "alert message sent", attrs...)
	case domain.DeliveryQueued:
		w.Log.LogAttrs(ctx, slog.LevelWarn, "alert message not sent, retrying",
			append(attrs, slog.String(keyReason, res.Reason))...)
	case domain.DeliveryFailed:
		w.Log.LogAttrs(ctx, slog.LevelError, "alert message failed",
			append(attrs, slog.String(keyReason, res.Reason))...)
	}
}

// Timeout bounds one attempt (each send has its own, shorter timeout).
func (SendAlertWorker) Timeout(*river.Job[jobs.SendAlertArgs]) time.Duration { return time.Minute }

// EvaluateRunWorker evaluates a complete Run's Alert rules and logs how many Alerts it fired (info; debug when
// none). An error retries the job; it is safe to repeat.
type EvaluateRunWorker struct {
	river.WorkerDefaults[jobs.EvaluateRunArgs]
	Evaluate command.EvaluateRun
	// Log is the process logger (required).
	Log *slog.Logger
}

// Work implements river.Worker.
func (w EvaluateRunWorker) Work(ctx context.Context, job *river.Job[jobs.EvaluateRunArgs]) error {
	res, err := w.Evaluate.Handle(ctx, job.Args.RunID)
	if err != nil {
		return err
	}
	level := slog.LevelInfo
	if res.Alerts == 0 {
		level = slog.LevelDebug
	}
	w.Log.LogAttrs(ctx, level, "alert rules evaluated",
		slog.String(logging.KeyQueryID, res.QueryID),
		slog.String(logging.KeyRunID, job.Args.RunID),
		slog.Int(keyAlerts, res.Alerts),
		slog.Int(keyRules, res.Rules),
	)
	return nil
}

// RematchAssetsWorker brings an Organization's Asset matches up to one Asset generation after an Asset change
// (ADR-0021) and logs what it changed (info; debug when a newer generation made it skip). An error retries the job;
// it is safe to repeat.
type RematchAssetsWorker struct {
	river.WorkerDefaults[jobs.RematchAssetsArgs]
	Rematch command.RematchAssets
	// Log is the process logger (required).
	Log *slog.Logger
}

// Work implements river.Worker.
func (w RematchAssetsWorker) Work(ctx context.Context, job *river.Job[jobs.RematchAssetsArgs]) error {
	res, err := w.Rematch.Handle(ctx, job.Args.OrgID, job.Args.Generation)
	if err != nil {
		return err
	}
	org, gen := slog.String(logging.KeyOrgID, job.Args.OrgID), slog.Int64(keyGeneration, job.Args.Generation)
	if res.Outdated {
		w.Log.LogAttrs(ctx, slog.LevelDebug, "asset rescan skipped: a newer generation follows", org, gen)
		return nil
	}
	w.Log.LogAttrs(ctx, slog.LevelInfo, "assets rematched", org, gen,
		slog.Int(keyObservables, res.Observables),
		slog.Int(keyAdded, res.Added),
		slog.Int(keyRemoved, res.Removed),
	)
	return nil
}

// Timeout bounds one rescan: matching 10 million Observables takes about a minute (ADR-0021).
func (RematchAssetsWorker) Timeout(*river.Job[jobs.RematchAssetsArgs]) time.Duration {
	return 15 * time.Minute
}
