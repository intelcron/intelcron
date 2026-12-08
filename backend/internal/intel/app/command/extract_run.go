// Package command holds the intel context's write use cases.
package command

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"time"

	"github.com/intelcron/intelcron/internal/intel/domain"
)

// ErrRunNotExtractable reports that the Run is not waiting for extraction (already completed or failed), or unknown.
var ErrRunNotExtractable = errors.New("run is not extracting")

// ExtractTarget is what extracting a Run needs; FetchedAt becomes the sightings' seen_at.
type ExtractTarget struct {
	RunID, OrgID, QueryID, Connector string
	FetchedAt                        time.Time
	// QueryDeleted: the Query was deleted after this Run was fetched; the Run fails.
	QueryDeleted bool
}

// Completion is what a complete Run records: its unique Observables and the Observables it saw first, per type (all
// types; the Query's Tracked Observable types are applied when reading).
type Completion struct {
	UniqueObservables int
	NewByType         map[string]int
}

// Runs is the Run lifecycle owned by monitoring (ADR-0007), adapted in cmd/intelcron.
type Runs interface {
	// StartExtract returns ErrRunNotExtractable when the Run is not extracting.
	StartExtract(ctx context.Context, runID string) (ExtractTarget, error)
	CompleteRun(ctx context.Context, runID string, c Completion) error
	FailExtract(ctx context.Context, runID, reason string) error
}

// RawResult is one stored raw Result of a Run.
type RawResult struct {
	Page, Index int
	Schema      string
	Raw         []byte
}

// RawResults streams a Run's raw Results from the collection context (ADR-0007), adapted in cmd/intelcron.
type RawResults interface {
	StreamRun(ctx context.Context, orgID, queryID, runID string) iter.Seq2[RawResult, error]
}

// Sightings stores Observable sightings, the source of truth for Observable data (adapters/clickhouse).
type Sightings interface {
	RunHasSightings(ctx context.Context, orgID, queryID, runID string) (bool, error)
	// InsertRun stores all Observables of one Run in one insert.
	InsertRun(
		ctx context.Context,
		t ExtractTarget,
		extractor string,
		observables []domain.Observable,
		refs map[domain.Observable]string,
	) error
}

// ObservableState keeps one finished row per Observable per Query and per Organization (adapters/clickhouse, ADR-0013).
type ObservableState interface {
	// QueryStates returns the Query's current rows of these Observables, by domain.Key.
	QueryStates(
		ctx context.Context,
		orgID, queryID string,
		observables []domain.Observable,
	) (map[string]domain.QueryObservableState, error)
	// WriteQueryStates writes rows with a version (newer versions replace older ones).
	WriteQueryStates(
		ctx context.Context,
		orgID, queryID string,
		version time.Time,
		rows []domain.QueryObservableState,
	) error
	// OrgStates returns the Organization's current rows of these Observables, by domain.Key.
	OrgStates(
		ctx context.Context,
		orgID string,
		observables []domain.Observable,
	) (map[string]domain.OrgObservableState, error)
	WriteOrgStates(ctx context.Context, orgID string, version time.Time, rows []domain.OrgObservableState) error
	// RemoveQuery takes a deleted Query out of the Organization's rows (their Queries and number of Queries).
	RemoveQuery(ctx context.Context, orgID, queryID string, version time.Time) error
}

// DeletedQueries tells whether a Query was deleted (monitoring's app layer, ADR-0007).
type DeletedQueries interface {
	QueryDeleted(ctx context.Context, queryID string) (bool, error)
}

// OrgLock serializes updates of an Organization's Observable state (adapters/postgres): two Runs of different Queries
// that share an Observable must not write a stale row last.
type OrgLock interface {
	// WithOrgLock runs fn while holding the Organization's lock; version is a clock reading taken under the lock.
	WithOrgLock(ctx context.Context, orgID string, fn func(version time.Time) error) error
}

// ExtractRun extracts the Observables of a fetched Run, stores its sightings and completes the Run
// (docs/design/run-pipeline.md §4). Safe to retry: a Run's sightings are inserted once, and a completed
// Run is left alone.
type ExtractRun struct {
	Runs      Runs
	Raw       RawResults
	Sightings Sightings
	State     ObservableState
	Lock      OrgLock
	Deleted   DeletedQueries
	// Extractors read the Results per format (from the Connector packages, ADR-0015).
	Extractors domain.Extractors
	Log        *slog.Logger
}

// Handle extracts one Run. A Result that cannot be read is skipped and logged; Results in a format without
// an extractor fail the Run. Other errors are returned, so the job is retried.
func (e ExtractRun) Handle(ctx context.Context, runID string) error {
	t, err := e.Runs.StartExtract(ctx, runID)
	if errors.Is(err, ErrRunNotExtractable) {
		return nil // already completed or failed
	}
	if err != nil {
		return err
	}
	if t.QueryDeleted {
		return e.Runs.FailExtract(ctx, runID, "The Query was deleted.")
	}
	var (
		set       domain.ObservableSet
		extractor string
		skipped   int
	)
	for row, err := range e.Raw.StreamRun(ctx, t.OrgID, t.QueryID, t.RunID) {
		if err != nil {
			return err
		}
		ex, ok := e.Extractors.For(row.Schema)
		if !ok {
			return e.Runs.FailExtract(
				ctx,
				runID,
				fmt.Sprintf("Results in the format %q cannot be read yet.", row.Schema),
			)
		}
		extractor = ex.Name
		set.SetRef("") // a ref belongs to one Result: the extractor sets it for each
		if err := ex.Extract(row.Raw, &set); err != nil {
			skipped++
			if e.Log != nil && skipped <= 5 {
				e.Log.WarnContext(
					ctx,
					"skipped a Result that could not be read",
					"run_id",
					runID,
					"page",
					row.Page,
					"index",
					row.Index,
					"error",
					err,
				)
			}
		}
	}
	if skipped > 0 && e.Log != nil {
		e.Log.WarnContext(ctx, "Results skipped during extraction", "run_id", runID, "skipped", skipped)
	}
	c := Completion{UniqueObservables: len(set.Items()), NewByType: map[string]int{}}
	if len(set.Items()) > 0 {
		has, err := e.Sightings.RunHasSightings(ctx, t.OrgID, t.QueryID, t.RunID)
		if err != nil {
			return err
		}
		if !has { // a retry after the insert went through must not insert again
			if err := e.Sightings.InsertRun(ctx, t, extractor, set.Items(), set.Refs()); err != nil {
				return err
			}
		}
		record := RecordObservables{State: e.State, Lock: e.Lock, Deleted: e.Deleted}
		news, err := record.Handle(ctx, t, set.Items(), set.Refs())
		if err != nil {
			return err
		}
		for typ, n := range news {
			c.NewByType[string(typ)] = n
		}
	}
	err = e.Runs.CompleteRun(ctx, runID, c)
	if errors.Is(err, ErrRunNotExtractable) {
		return nil
	}
	return err
}

// RecordObservables writes a complete Run's Observables into the Observable state tables (ADR-0013) and returns its
// New Observables per type: per Query without a lock (a Query's Runs come one at a time, in order; the version is
// the Run's fetch time, so a retry writes the same rows), per Organization under the Organization's lock. Both steps
// are safe to repeat.
type RecordObservables struct {
	State ObservableState
	Lock  OrgLock
	// Deleted, when set, is asked under the lock: a deleted Query is not added to the Organization's rows (its
	// removal job, queued when it was deleted, runs under the same lock, so either order ends without it).
	Deleted DeletedQueries
}

// Handle records the Observables a Run saw at t.FetchedAt, with their refs (domain.ObservableSet.Refs; may be nil).
func (r RecordObservables) Handle(
	ctx context.Context,
	t ExtractTarget,
	observables []domain.Observable,
	refs map[domain.Observable]string,
) (map[domain.ObservableType]int, error) {
	run := domain.RunRef{ID: t.RunID, SeenAt: t.FetchedAt}
	current, err := r.State.QueryStates(ctx, t.OrgID, t.QueryID, observables)
	if err != nil {
		return nil, err
	}
	changed, news := domain.ApplyRun(current, run, observables, refs)
	if err := r.State.WriteQueryStates(ctx, t.OrgID, t.QueryID, t.FetchedAt, changed); err != nil {
		return nil, err
	}
	err = r.Lock.WithOrgLock(ctx, t.OrgID, func(version time.Time) error {
		if r.Deleted != nil {
			if deleted, err := r.Deleted.QueryDeleted(ctx, t.QueryID); err != nil || deleted {
				return err
			}
		}
		org, err := r.State.OrgStates(ctx, t.OrgID, observables)
		if err != nil {
			return err
		}
		return r.State.WriteOrgStates(ctx, t.OrgID, version, domain.MergeOrg(org, t.QueryID, t.FetchedAt, observables))
	})
	return news, err
}

// RemoveDeletedQuery takes a deleted Query out of the Organization's Observable rows (docs/PRODUCT.md: Query), under
// the Organization's lock, so it no longer counts in Found in or the facets; the Observables themselves stay. Queued
// when the Query is deleted; safe to repeat.
type RemoveDeletedQuery struct {
	State ObservableState
	Lock  OrgLock
}

// Handle removes the Query from every row of the Organization that lists it.
func (r RemoveDeletedQuery) Handle(ctx context.Context, orgID, queryID string) error {
	return r.Lock.WithOrgLock(ctx, orgID, func(version time.Time) error {
		return r.State.RemoveQuery(ctx, orgID, queryID, version)
	})
}
