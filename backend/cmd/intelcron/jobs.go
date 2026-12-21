package main

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	alertingpg "github.com/intelcron/intelcron/internal/alerting/adapters/postgres"
	alertingcmd "github.com/intelcron/intelcron/internal/alerting/app/command"
	alertingdomain "github.com/intelcron/intelcron/internal/alerting/domain"
	alertingports "github.com/intelcron/intelcron/internal/alerting/ports"
	collectionch "github.com/intelcron/intelcron/internal/collection/adapters/clickhouse"
	collectionpg "github.com/intelcron/intelcron/internal/collection/adapters/postgres"
	collectioncmd "github.com/intelcron/intelcron/internal/collection/app/command"
	collectionquery "github.com/intelcron/intelcron/internal/collection/app/query"
	collectiondomain "github.com/intelcron/intelcron/internal/collection/domain"
	collectionports "github.com/intelcron/intelcron/internal/collection/ports"
	intelch "github.com/intelcron/intelcron/internal/intel/adapters/clickhouse"
	intelpg "github.com/intelcron/intelcron/internal/intel/adapters/postgres"
	intelcmd "github.com/intelcron/intelcron/internal/intel/app/command"
	intelquery "github.com/intelcron/intelcron/internal/intel/app/query"
	intelports "github.com/intelcron/intelcron/internal/intel/ports"
	monitoringpg "github.com/intelcron/intelcron/internal/monitoring/adapters/postgres"
	monitoringcmd "github.com/intelcron/intelcron/internal/monitoring/app/command"
	monitoringquery "github.com/intelcron/intelcron/internal/monitoring/app/query"
	monitoringdomain "github.com/intelcron/intelcron/internal/monitoring/domain"
	monitoringports "github.com/intelcron/intelcron/internal/monitoring/ports"
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/jobs"
	"github.com/intelcron/intelcron/internal/platform/secrets"
)

// connectorStates adapts collection's ConnectorStates use case to monitoring's interface (ADR-0007).
type connectorStates struct {
	q collectionquery.ConnectorStates
}

// Enabled implements monitoring's ConnectorStates: whether each Connector is on for the Organization (the scheduler
// queues no Runs for a disabled one).
func (c connectorStates) Enabled(ctx context.Context, orgID string) (map[string]bool, error) {
	return c.q.Handle(ctx, orgID)
}

// EnabledConnectors implements intel's EnabledConnectors: the enabled Connectors in display order (the side panel's
// platform links).
func (c connectorStates) EnabledConnectors(ctx context.Context, orgID string) ([]string, error) {
	on, err := c.q.Handle(ctx, orgID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, conn := range collectiondomain.Catalog() {
		if on[string(conn.ID)] {
			out = append(out, string(conn.ID))
		}
	}
	return out, nil
}

// runs adapts monitoring's RunLifecycle to collection's Runs interface (ADR-0007).
type runs struct{ l monitoringcmd.RunLifecycle }

// StartFetch implements collection's Runs; monitoring's ErrRunNotFetchable becomes collection's.
func (r runs) StartFetch(ctx context.Context, runID string) (collectioncmd.FetchTarget, error) {
	t, err := r.l.StartFetch(ctx, runID)
	if errors.Is(err, monitoringdomain.ErrRunNotFetchable) {
		return collectioncmd.FetchTarget{}, collectioncmd.ErrRunNotFetchable
	}
	return collectioncmd.FetchTarget(t), err
}

// Checkpoint implements collection's Runs. Its five parameters follow that interface, so the style rule of at most
// four is not applied to this adapter.
func (r runs) Checkpoint(ctx context.Context, runID string, pagesDone, results int, cursor string) error {
	return r.l.Checkpoint(ctx, runID, pagesDone, results, cursor)
}

// FinishFetch implements collection's Runs.
func (r runs) FinishFetch(ctx context.Context, runID string, f collectioncmd.FetchResult) error {
	return r.l.FinishFetch(ctx, runID, monitoringdomain.FetchResult(f))
}

// FailRun implements collection's Runs.
func (r runs) FailRun(ctx context.Context, runID string, f collectioncmd.FetchFailure) error {
	return r.l.FailRun(ctx, runID, monitoringdomain.FetchFailure(f))
}

// SkipRun implements collection's Runs.
func (r runs) SkipRun(ctx context.Context, runID, reason string) error {
	return r.l.SkipRun(ctx, runID, reason)
}

// extractRuns adapts monitoring's RunLifecycle to intel's Runs interface (ADR-0007).
type extractRuns struct{ l monitoringcmd.RunLifecycle }

// StartExtract implements intel's Runs; monitoring's ErrRunNotExtractable becomes intel's.
func (r extractRuns) StartExtract(ctx context.Context, runID string) (intelcmd.ExtractTarget, error) {
	t, err := r.l.StartExtract(ctx, runID)
	if errors.Is(err, monitoringdomain.ErrRunNotExtractable) {
		return intelcmd.ExtractTarget{}, intelcmd.ErrRunNotExtractable
	}
	return intelcmd.ExtractTarget(t), err
}

// CompleteRun implements intel's Runs; monitoring's ErrRunNotExtractable becomes intel's.
func (r extractRuns) CompleteRun(ctx context.Context, runID string, c intelcmd.Completion) error {
	err := r.l.CompleteRun(ctx, runID, monitoringdomain.Completion(c))
	if errors.Is(err, monitoringdomain.ErrRunNotExtractable) {
		return intelcmd.ErrRunNotExtractable
	}
	return err
}

// FailExtract implements intel's Runs.
func (r extractRuns) FailExtract(ctx context.Context, runID, reason string) error {
	return r.l.FailExtract(ctx, runID, reason)
}

// rawResults adapts collection's RawResultsOfRun to intel's RawResults interface (ADR-0007).
type rawResults struct {
	q collectionquery.RawResultsOfRun
}

// StreamRun implements intel's RawResults with collection's raw Results of the Run, one at a time (intel never
// reads collection's tables).
func (r rawResults) StreamRun(ctx context.Context, orgID, queryID, runID string) iter.Seq2[intelcmd.RawResult, error] {
	return func(yield func(intelcmd.RawResult, error) bool) {
		for row, err := range r.q.Handle(ctx, orgID, queryID, runID) {
			if !yield(intelcmd.RawResult(row), err) {
				return
			}
		}
	}
}

// newExtractRun wires the extract use case: raw Results from collection, sightings in ClickHouse, Run state
// through monitoring.
func newExtractRun(pool *pgxpool.Pool, ch driver.Conn, inserter jobs.TxInserter) intelcmd.ExtractRun {
	return intelcmd.ExtractRun{
		Runs:      extractRuns{monitoringcmd.RunLifecycle{Store: monitoringpg.NewRunStore(pool, inserter)}},
		Raw:       rawResults{collectionquery.RawResultsOfRun{Store: collectionch.NewRawResults(ch)}},
		Sightings: intelch.NewSightings(ch),
		State:     intelch.NewObservableState(ch),
		Lock:      intelpg.NewOrgLocks(pool),
		Deleted:   deletedQueries{monitoringquery.QueryDeleted{Store: monitoringpg.New(pool)}},
	}
}

// sleep waits d unless ctx ends first.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// newFetchRun wires the fetch use case: Shodan for now, the shared rate limit, raw Results in ClickHouse,
// and Run state through monitoring.
func newFetchRun(
	pool *pgxpool.Pool,
	ch driver.Conn,
	cfg config.Config,
	inserter jobs.TxInserter,
	log *slog.Logger,
) (collectioncmd.FetchRun, error) {
	store := collectionpg.New(pool)
	resolver := collectionquery.ResolveAPIKey{Store: store, Env: os.Getenv}
	if len(cfg.SecretKey) > 0 {
		box, err := secrets.New(cfg.SecretKey)
		if err != nil {
			return collectioncmd.FetchRun{}, err
		}
		resolver.Opener = box
	}
	platforms := newConnectors(cfg, log)
	return collectioncmd.FetchRun{
		Runs:      runs{monitoringcmd.RunLifecycle{Store: monitoringpg.NewRunStore(pool, inserter)}},
		Raw:       collectionch.NewRawResults(ch),
		Usage:     store,
		Keys:      resolver,
		Limiter:   collectionpg.NewLimiter(pool),
		Searchers: platforms.searchers(),
		// Only Shodan's quota is read (docs/ROADMAP.md item 1d): other Connectors' Runs count one unit per page.
		Checkers: map[collectiondomain.ConnectorID]collectionquery.KeyChecker{
			collectiondomain.Shodan: platforms.keyCheckers()[collectiondomain.Shodan],
		},
		Now:   time.Now,
		Sleep: sleep,
	}, nil
}

// newJobsClient builds the River client for the scheduler and worker roles (nil for an api-only process):
// the scheduler role takes part in leader election and works the scheduler queue (the elected leader
// inserts the periodic scheduling job every interval, ADR-0006); the worker role works the Run queues (fetch,
// extract, evaluate) and the notify queue (ADR-0014). Returns an error when a worker cannot be built (e.g. an invalid
// INTELCRON_SECRET_KEY).
func newJobsClient(b backends, interval time.Duration) (*river.Client[pgx.Tx], error) {
	pool, ch, cfg, log := b.pool, b.ch, b.cfg, b.log
	scheduler, worker := cfg.Has(config.RoleScheduler), cfg.Has(config.RoleWorker)
	if !scheduler && !worker {
		return nil, nil //nolint:nilnil // no job work for an api-only process
	}
	inserter, err := jobs.NewInserter(pool)
	if err != nil {
		return nil, err
	}
	workers := river.NewWorkers()
	queues := map[string]int{}
	if scheduler {
		river.AddWorker(workers, monitoringports.ScheduleRunsWorker{
			Schedule: monitoringcmd.ScheduleDueRuns{
				Store:      monitoringpg.NewSchedulerStore(pool, inserter),
				Connectors: connectorStates{collectionquery.ConnectorStates{Store: collectionpg.New(pool)}},
				Now:        time.Now,
				Log:        log,
			},
			Log: log,
		})
		queues[jobs.QueueScheduler] = 1
	}
	if worker {
		fetch, err := newFetchRun(pool, ch, cfg, inserter, log)
		if err != nil {
			return nil, err
		}
		river.AddWorker(workers, collectionports.FetchRunWorker{Fetch: fetch})
		platforms := newConnectors(cfg, log)
		matching := newAssetMatching(pool, ch, inserter)
		extract := newExtractRun(pool, ch, inserter)
		extract.Extractors = platforms.extractors()
		extract.Assets = assetMatcher{matching.matchNew}
		river.AddWorker(workers, intelports.ExtractRunWorker{Extract: extract, Log: log})
		river.AddWorker(workers, intelports.RemoveDeletedQueryWorker{Remove: intelcmd.RemoveDeletedQuery{
			State: intelch.NewObservableState(ch), Lock: intelpg.NewOrgLocks(pool),
		}})
		river.AddWorker(workers, intelports.WriteFalsePositivesWorker{
			Write: intelcmd.WriteMarkChanges{Index: intelch.NewFalsePositives(ch)},
			Log:   log,
		})
		send, err := newSendDelivery(pool, cfg, inserter)
		if err != nil {
			return nil, err
		}
		river.AddWorker(workers, alertingports.SendAlertWorker{Send: send, Log: log})
		evaluate := newEvaluateRun(pool, ch, cfg, inserter)
		evaluate.Links = platforms.links()
		river.AddWorker(workers, alertingports.EvaluateRunWorker{Evaluate: evaluate, Log: log})
		river.AddWorker(workers, alertingports.RematchAssetsWorker{Rematch: matching.rematch, Log: log})
		queues[jobs.QueueRuns] = 10
		queues[jobs.QueueExtract] = 4
		queues[jobs.QueueNotify] = 4
	}
	return jobs.NewClient(pool, jobs.Options{
		Scheduler:         scheduler,
		Queues:            queues,
		Workers:           workers,
		SchedulerInterval: interval,
		Log:               log,
	})
}

// copyMarks copies the history of False positive marks to ClickHouse after the migrations (ADR-0012): safe to
// repeat, so ClickHouse always has every current mark, also when its database was set up again.
func copyMarks(ctx context.Context, pool *pgxpool.Pool, ch driver.Conn, log *slog.Logger) error {
	n, err := intelcmd.CopyMarks{
		History: intelpg.New(pool, nil),
		Index:   intelch.NewFalsePositives(ch),
	}.Handle(ctx)
	if err != nil {
		return fmt.Errorf("copy False positive marks to ClickHouse: %w", err)
	}
	log.InfoContext(ctx, "False positive marks copied to ClickHouse", "changes", n)
	return nil
}

// deletedQueries adapts monitoring's QueryDeleted to intel's DeletedQueries (ADR-0007).
type deletedQueries struct{ q monitoringquery.QueryDeleted }

// QueryDeleted implements intel's DeletedQueries: whether the Query was deleted, so its Run is not recorded.
func (d deletedQueries) QueryDeleted(ctx context.Context, queryID string) (bool, error) {
	return d.q.Handle(ctx, queryID)
}

// newSendDelivery wires sending one delivery (ADR-0014), with the same credentials and senders as Test.
func newSendDelivery(
	pool *pgxpool.Pool,
	cfg config.Config,
	inserter jobs.TxInserter,
) (alertingcmd.SendDelivery, error) {
	store := alertingpg.New(pool)
	integrations, _, err := newIntegrations(store, cfg)
	if err != nil {
		return alertingcmd.SendDelivery{}, err
	}
	return alertingcmd.SendDelivery{
		Deliveries:   alertingpg.NewDeliveries(pool, inserter),
		Channels:     store,
		Integrations: integrations,
		Senders:      newSenders(cfg),
		MaxAttempts:  jobs.SendAlertMaxAttempts,
	}, nil
}

// newEvaluateRun wires evaluating a complete Run's Alert rules; it asks monitoring about the Run and intel about its
// new Observables through their app layers (ADR-0007).
func newEvaluateRun(
	pool *pgxpool.Pool,
	ch driver.Conn,
	cfg config.Config,
	inserter jobs.TxInserter,
) alertingcmd.EvaluateRun {
	return alertingcmd.EvaluateRun{
		Runs: runFacts{monitoringquery.RunForEvaluation{Store: monitoringpg.NewRunStore(pool, inserter)}},
		Observables: runObservables{intelquery.NewObservablesOfRun{
			Store: intelch.NewQueryObservables(ch),
		}},
		Seen:      seenObservables{intelquery.SeenObservablesOfRun{Store: intelch.NewQueryObservables(ch)}},
		Assets:    alertingpg.New(pool),
		Alerts:    alertingpg.NewAlerts(pool, inserter),
		PublicURL: strings.TrimRight(cfg.PublicURL, "/"),
	}
}

// runFacts adapts monitoring's RunForEvaluation to alerting's RunFactsReader.
type runFacts struct {
	q monitoringquery.RunForEvaluation
}

// RunFacts implements alerting's RunFactsReader; monitoring's ErrNotFound becomes alerting's.
func (r runFacts) RunFacts(ctx context.Context, runID string) (alertingdomain.RunFacts, error) {
	f, err := r.q.Handle(ctx, runID)
	if errors.Is(err, monitoringdomain.ErrNotFound) {
		return alertingdomain.RunFacts{}, alertingdomain.ErrNotFound
	}
	if err != nil {
		return alertingdomain.RunFacts{}, err
	}
	return alertingdomain.RunFacts{
		RunID:        f.RunID,
		OrgID:        f.OrgID,
		QueryID:      f.QueryID,
		QueryName:    f.QueryName,
		TLP:          string(f.TLP),
		Confidence:   string(f.Confidence),
		Connector:    f.Connector,
		TrackedTypes: f.TrackedTypes,
		Complete:     f.Complete,
		Results:      f.Results,
		StartedAt:    f.StartedAt,
		FinishedAt:   f.FinishedAt,
		Previous:     f.Previous,
	}, nil
}

// runObservables adapts intel's NewObservablesOfRun to alerting's RunObservables.
type runObservables struct {
	q intelquery.NewObservablesOfRun
}

// NewObservables implements alerting's RunObservables: the Observables of the given types that the Run saw first,
// without False positives.
func (r runObservables) NewObservables(
	ctx context.Context,
	orgID, queryID, runID string,
	types []string,
) ([]alertingdomain.ObservableRef, error) {
	found, err := r.q.Handle(ctx, orgID, queryID, runID, types)
	if err != nil {
		return nil, err
	}
	out := make([]alertingdomain.ObservableRef, len(found))
	for i, o := range found {
		out[i] = alertingdomain.ObservableRef{Type: string(o.Observable.Type), Value: o.Observable.Value, Ref: o.Ref}
	}
	return out, nil
}

// seenObservables adapts intel's SeenObservablesOfRun to alerting's RunSeenObservables (Asset hit).
type seenObservables struct {
	q intelquery.SeenObservablesOfRun
}

// SeenObservables implements alerting's RunSeenObservables: every Observable of the given types the Run saw, with
// when its Query first saw it, without False positives.
func (s seenObservables) SeenObservables(
	ctx context.Context,
	orgID, queryID, runID string,
	types []string,
) ([]alertingdomain.ObservableRef, error) {
	found, err := s.q.Handle(ctx, orgID, queryID, runID, types)
	if err != nil {
		return nil, err
	}
	out := make([]alertingdomain.ObservableRef, len(found))
	for i, o := range found {
		out[i] = alertingdomain.ObservableRef{
			Type: string(o.Observable.Type), Value: o.Observable.Value, FirstSeen: o.FirstSeen,
		}
	}
	return out, nil
}
