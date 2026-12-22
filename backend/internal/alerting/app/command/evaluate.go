package command

import (
	"context"
	"errors"
	"time"

	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// RunFactsReader reads a Run with its Query and earlier complete Runs (the monitoring context's app layer, ADR-0007).
type RunFactsReader interface {
	// RunFacts returns domain.ErrNotFound when there is no such Run.
	RunFacts(ctx context.Context, runID string) (domain.RunFacts, error)
}

// RunObservables reads the Observables a Run saw first, without False positives (the intel context's app layer).
type RunObservables interface {
	NewObservables(ctx context.Context, orgID, queryID, runID string, types []string) ([]domain.ObservableRef, error)
}

// RunSeenObservables reads every Observable a Run saw, new or not, with when its Query first saw it, without False
// positives (the intel context's app layer).
type RunSeenObservables interface {
	SeenObservables(ctx context.Context, orgID, queryID, runID string, types []string) ([]domain.ObservableRef, error)
}

// AlertableAssets reads the Assets that may cause Asset hit Alerts for a Run: not silenced, with a value set before
// the Run started (adapters/postgres).
type AlertableAssets interface {
	AlertableAssets(ctx context.Context, orgID string, before time.Time) ([]domain.Asset, error)
}

// PlatformLinks gives the link from an Observable to its page on a Connector's platform (the Connector packages,
// wired in cmd: ADR-0015).
type PlatformLinks interface {
	// ObservableLink returns nil for a Connector without links.
	ObservableLink(connector string) domain.ObservableLink
}

// AlertFiring is what one rule fired for one Run: the Alerts, and how to word the message for those that are new.
type AlertFiring struct {
	Rule    domain.AlertRule
	RunID   string
	Alerts  []domain.Alert
	Message func(fired []domain.Alert) domain.Notification
}

// AlertStore is the persistence of Alert rules and Alerts (adapters/postgres).
type AlertStore interface {
	ListAlertRules(ctx context.Context, orgID, queryID string) ([]domain.AlertRule, error)
	// FireAlerts stores the Alerts the rule does not have yet and, when there are any, queues one delivery with the
	// message for them, in one transaction (ADR-0014). It returns how many Alerts were new.
	FireAlerts(ctx context.Context, f AlertFiring) (int, error)
}

// EvaluateRun evaluates a complete Run's Alert rules (docs/design/run-pipeline.md §6; the evaluate_run job): New hit
// on the Observables the Run saw first (never on the Query's first complete Run, its baseline), Volume change vs the
// previous complete Run, Anomaly vs the previous 14, and Asset hit on every IP, domain and URL Observable the Run saw
// against the Assets that may cause Alerts (matched in Go, not with the stored matches: ADR-0021). Rules that are off
// or newer than the Run are skipped. Safe to repeat: Alerts are stored exactly once.
type EvaluateRun struct {
	Runs        RunFactsReader
	Observables RunObservables
	// Seen and Assets are for Asset hit; with either nil, Asset hit rules fire nothing.
	Seen   RunSeenObservables
	Assets AlertableAssets
	Alerts AlertStore
	// Links may be nil: messages then have no platform links.
	Links     PlatformLinks
	PublicURL string
}

// Evaluation is what evaluating a Run did, for the log line: its Query, and how many new Alerts how many rules fired.
type Evaluation struct {
	QueryID string
	Alerts  int
	Rules   int
}

// Handle evaluates runID; a Run that is gone or not complete is skipped (a zero Evaluation).
func (e EvaluateRun) Handle(ctx context.Context, runID string) (Evaluation, error) {
	f, err := e.Runs.RunFacts(ctx, runID)
	if errors.Is(err, domain.ErrNotFound) {
		return Evaluation{}, nil
	}
	if err != nil {
		return Evaluation{}, err
	}
	if !f.Complete {
		return Evaluation{}, nil
	}
	rules, err := e.Alerts.ListAlertRules(ctx, f.OrgID, f.QueryID)
	if err != nil {
		return Evaluation{}, err
	}
	out := Evaluation{QueryID: f.QueryID}
	for _, r := range rules {
		if !r.Applies(f.FinishedAt) {
			continue
		}
		alerts, err := e.evaluate(ctx, r, f)
		if err != nil {
			return out, err
		}
		if len(alerts) == 0 {
			continue
		}
		rule := r
		var link domain.ObservableLink
		if e.Links != nil {
			link = e.Links.ObservableLink(f.Connector)
		}
		fired, err := e.Alerts.FireAlerts(ctx, AlertFiring{
			Rule:   rule,
			RunID:  f.RunID,
			Alerts: alerts,
			Message: func(fired []domain.Alert) domain.Notification {
				return domain.AlertMessage(rule, f, fired, e.PublicURL, link)
			},
		})
		if err != nil {
			return out, err
		}
		if fired > 0 {
			out.Alerts += fired
			out.Rules++
		}
	}
	return out, nil
}

// evaluate returns the Alerts one rule fires for the Run (none when it does not fire).
func (e EvaluateRun) evaluate(ctx context.Context, r domain.AlertRule, f domain.RunFacts) ([]domain.Alert, error) {
	base := domain.Alert{OrgID: f.OrgID, QueryID: f.QueryID, RuleID: r.ID, RunID: f.RunID, Type: r.Type}
	switch r.Type {
	case domain.NewHit:
		isBaseline := len(f.Previous) == 0
		types := r.FiresOnTypes(f.TrackedTypes)
		if isBaseline || len(types) == 0 {
			return nil, nil
		}
		found, err := e.Observables.NewObservables(ctx, f.OrgID, f.QueryID, f.RunID, types)
		if err != nil {
			return nil, err
		}
		alerts := make([]domain.Alert, len(found))
		for i, o := range found {
			alerts[i] = base
			alerts[i].Observable = &domain.ObservableRef{Type: o.Type, Value: o.Value, Ref: o.Ref}
		}
		return alerts, nil
	case domain.VolumeChange:
		if len(f.Previous) == 0 || r.Volume == nil {
			return nil, nil
		}
		fires, details := domain.VolumeChanged(*r.Volume, f.Previous[0], f.Results)
		if !fires {
			return nil, nil
		}
		base.Details = details
		return []domain.Alert{base}, nil
	case domain.Anomaly:
		fires, details := domain.Anomalous(r.Sensitivity, f.Previous, f.Results)
		if !fires {
			return nil, nil
		}
		base.Details = details
		return []domain.Alert{base}, nil
	case domain.AssetHit:
		if e.Seen == nil || e.Assets == nil {
			return nil, nil
		}
		// Only the Query's Tracked Observable types match an Asset (docs/PRODUCT.md: Asset hit, ADR-0021).
		types := domain.TrackedMatchableTypes(f.TrackedTypes)
		if len(types) == 0 {
			return nil, nil
		}
		assets, err := e.Assets.AlertableAssets(ctx, f.OrgID, f.StartedAt)
		if err != nil || len(assets) == 0 {
			return nil, err
		}
		seen, err := e.Seen.SeenObservables(ctx, f.OrgID, f.QueryID, f.RunID, types)
		if err != nil {
			return nil, err
		}
		return domain.AssetHits(base, assets, seen), nil
	}
	return nil, nil
}
