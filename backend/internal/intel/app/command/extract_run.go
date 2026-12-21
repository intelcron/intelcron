// Package command holds the intel context's write use cases.
package command

import (
	"context"
	"errors"
	"fmt"
	"iter"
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

// AssetMatcher matches Observables that are new to the Organization against its Assets and stores their matches
// (the alerting context, ADR-0021), adapted in cmd/intelcron.
type AssetMatcher interface {
	// MatchNew is called under the Organization's lock with its version, before the Observables are added to the
	// Organization's state.
	MatchNew(ctx context.Context, orgID string, version time.Time, observables []domain.Observable) error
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
	// Assets matches the Observables new to the Organization against its Assets (nil: no matching).
	Assets AssetMatcher
	// Extractors read the Results per format (from the Connector packages, ADR-0015).
	Extractors domain.Extractors
}

// What happened to a Run in ExtractRun.Handle.
const (
	ExtractionNone      = ""          // the Run was not extracting (already completed or failed): nothing done
	ExtractionCompleted = "completed" // the Run completed
	ExtractionFailed    = "failed"    // the Run failed; Extraction.Reason says why
)

// maxSkippedErrors is how many errors of unreadable Results an Extraction keeps, so a broken format does not log a
// line per Result.
const maxSkippedErrors = 5

// Extraction is what extracting a Run did, for the worker's log line (ADR-0016).
type Extraction struct {
	Status             string
	QueryID, Connector string
	// Reason is why the Run failed (ExtractionFailed).
	Reason string
	// Observables is the Run's unique Observables, New those it saw first (all types), Skipped the Results that
	// could not be read.
	Observables, New, Skipped int
	// SkippedErrors are the first errors of the skipped Results (at most maxSkippedErrors).
	SkippedErrors []SkippedResult
}

// SkippedResult is a Result that could not be read: where it is in the Run, and why.
type SkippedResult struct {
	Page, Index int
	Err         error
}

// Handle extracts one Run. A Result that cannot be read is skipped (reported in the Extraction); Results in a
// format without an extractor, or a Query deleted meanwhile, fail the Run. Other errors are returned, so the job is
// retried.
func (e ExtractRun) Handle(ctx context.Context, runID string) (Extraction, error) {
	t, err := e.Runs.StartExtract(ctx, runID)
	if errors.Is(err, ErrRunNotExtractable) {
		return Extraction{}, nil // already completed or failed
	}
	if err != nil {
		return Extraction{}, err
	}
	out := Extraction{QueryID: t.QueryID, Connector: t.Connector}
	if t.QueryDeleted {
		return e.fail(ctx, out, runID, reasonQueryDeleted)
	}
	var (
		set       domain.ObservableSet
		extractor string
	)
	for row, err := range e.Raw.StreamRun(ctx, t.OrgID, t.QueryID, t.RunID) {
		if err != nil {
			return Extraction{}, err
		}
		ex, ok := e.Extractors.For(row.Schema)
		if !ok {
			return e.fail(ctx, out, runID, fmt.Sprintf("Results in the format %q cannot be read yet.", row.Schema))
		}
		extractor = ex.Name
		set.SetRef("") // a ref belongs to one Result: the extractor sets it for each
		if err := ex.Extract(row.Raw, &set); err != nil {
			out.Skipped++
			if len(out.SkippedErrors) < maxSkippedErrors {
				out.SkippedErrors = append(out.SkippedErrors, SkippedResult{Page: row.Page, Index: row.Index, Err: err})
			}
		}
	}
	c := Completion{UniqueObservables: len(set.Items()), NewByType: map[string]int{}}
	if len(set.Items()) > 0 {
		news, err := e.record(ctx, t, extractor, &set)
		if errors.Is(err, ErrQueryDeleted) {
			return e.fail(ctx, out, runID, reasonQueryDeleted)
		}
		if err != nil {
			return Extraction{}, err
		}
		for typ, n := range news {
			c.NewByType[string(typ)] = n
			out.New += n
		}
	}
	err = e.Runs.CompleteRun(ctx, runID, c)
	if errors.Is(err, ErrRunNotExtractable) {
		return Extraction{}, nil
	}
	if err != nil {
		return Extraction{}, err
	}
	out.Status, out.Observables = ExtractionCompleted, c.UniqueObservables
	return out, nil
}

// reasonQueryDeleted is the failure reason of a Run whose Query was deleted before it completed (ADR-0013).
const reasonQueryDeleted = "The Query was deleted."

// record stores a Run's sightings once and writes its Observable state, returning its New Observables per type.
func (e ExtractRun) record(
	ctx context.Context,
	t ExtractTarget,
	extractor string,
	set *domain.ObservableSet,
) (map[domain.ObservableType]int, error) {
	has, err := e.Sightings.RunHasSightings(ctx, t.OrgID, t.QueryID, t.RunID)
	if err != nil {
		return nil, err
	}
	if !has { // a retry after the insert went through must not insert again
		if err := e.Sightings.InsertRun(ctx, t, extractor, set.Items(), set.Refs()); err != nil {
			return nil, err
		}
	}
	record := RecordObservables{State: e.State, Lock: e.Lock, Deleted: e.Deleted, Assets: e.Assets}
	return record.Handle(ctx, t, set.Items(), set.Refs())
}

// fail fails the Run with reason; a Run that is no longer extracting is left as it is.
func (e ExtractRun) fail(ctx context.Context, out Extraction, runID, reason string) (Extraction, error) {
	err := e.Runs.FailExtract(ctx, runID, reason)
	if errors.Is(err, ErrRunNotExtractable) {
		return Extraction{}, nil
	}
	if err != nil {
		return Extraction{}, err
	}
	out.Status, out.Reason = ExtractionFailed, reason
	return out, nil
}

// RecordObservables writes a complete Run's Observables into the Observable state tables (ADR-0013) and returns its
// New Observables per type: per Query without a lock (a Query's Runs come one at a time, in order; the version is
// the Run's fetch time, so a retry writes the same rows), per Organization under the Organization's lock. Both steps
// are safe to repeat.
type RecordObservables struct {
	State ObservableState
	Lock  OrgLock
	// Deleted, when set, is asked under the lock: a deleted Query is not added to the Organization's rows (its
	// removal job, queued when it was deleted, runs under the same lock, so either order ends without it), and
	// Handle returns ErrQueryDeleted.
	Deleted DeletedQueries
	// Assets, when set, matches the Observables that are new to the Organization against its Assets, under the lock
	// and before they are added to its rows (ADR-0021): a rescan then either sees them there or finds their matches.
	Assets AssetMatcher
}

// ErrQueryDeleted reports that the Query was deleted while its Run's Observables were recorded: the Organization's
// rows were left alone, and the Run fails (ADR-0013).
var ErrQueryDeleted = errors.New("query was deleted")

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
			deleted, err := r.Deleted.QueryDeleted(ctx, t.QueryID)
			if err != nil {
				return err
			}
			if deleted {
				return ErrQueryDeleted
			}
		}
		org, err := r.State.OrgStates(ctx, t.OrgID, observables)
		if err != nil {
			return err
		}
		if r.Assets != nil {
			if err := r.Assets.MatchNew(ctx, t.OrgID, version, newToOrg(org, observables)); err != nil {
				return err
			}
		}
		return r.State.WriteOrgStates(ctx, t.OrgID, version, domain.MergeOrg(org, t.QueryID, t.FetchedAt, observables))
	})
	if err != nil {
		return nil, err
	}
	return news, nil
}

// newToOrg returns the Observables that have no row in the Organization's state yet.
func newToOrg(org map[string]domain.OrgObservableState, observables []domain.Observable) []domain.Observable {
	var out []domain.Observable
	for _, o := range observables {
		if _, ok := org[domain.Key(o.Type, o.Value)]; !ok {
			out = append(out, o)
		}
	}
	return out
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
