package command

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// AssetGenerations reads the Organization's Asset generation and the Assets of one generation (adapters/postgres,
// ADR-0021). Every Asset change that can change matches bumps the generation in its own transaction.
type AssetGenerations interface {
	// AssetGeneration returns the current generation and the newest one whose rescan finished; 0 and 0 when the
	// Organization never changed an Asset.
	AssetGeneration(ctx context.Context, orgID string) (generation, matched int64, err error)
	// MatchableAssets returns the generation and its Assets, read together (one snapshot).
	MatchableAssets(ctx context.Context, orgID string) (int64, []domain.Asset, error)
	// SetMatchedGeneration records that the rescan of this generation finished; it never lowers what is recorded.
	SetMatchedGeneration(ctx context.Context, orgID string, generation int64) error
}

// AssetMatchStore holds the Organization's Asset matches (adapters/clickhouse: asset_matches, ADR-0021).
type AssetMatchStore interface {
	// WriteMatches adds the matches in add and removes those in remove, all with this version.
	WriteMatches(ctx context.Context, orgID string, version time.Time, add, remove []domain.AssetMatch) error
	// StoredMatches returns the Organization's current matches.
	StoredMatches(ctx context.Context, orgID string) ([]domain.AssetMatch, error)
}

// OrgLock serializes writes of an Organization's Observable data: the intel context's lock on its Observable state
// (ADR-0013), held by the extract step while it adds new Observables (adapted in cmd/intelcron).
type OrgLock interface {
	// WithOrgLock runs fn while holding the Organization's lock; version is a clock reading taken under the lock.
	WithOrgLock(ctx context.Context, orgID string, fn func(version time.Time) error) error
}

// MatchableObservables streams the Organization's Observables that an Asset can match (IP, domain and URL) from the
// intel context (ADR-0007), adapted in cmd/intelcron. An Observable may come more than once.
type MatchableObservables interface {
	EachMatchable(ctx context.Context, orgID string, each func(domain.ObservableRef) error) error
}

// Matchers caches one Matcher per Organization, built for its current Asset generation (ADR-0021): the Assets are
// read again only when the generation moved on. Safe for concurrent use.
type Matchers struct {
	gens AssetGenerations

	mu    sync.Mutex
	byOrg map[string]generationMatcher
}

type generationMatcher struct {
	generation int64
	matcher    *domain.Matcher
}

// NewMatchers returns an empty cache reading from gens.
func NewMatchers(gens AssetGenerations) *Matchers {
	return &Matchers{gens: gens, byOrg: map[string]generationMatcher{}}
}

// Current returns the Organization's current generation and its Matcher. Two callers may build the same Matcher at
// once; both are right.
func (m *Matchers) Current(ctx context.Context, orgID string) (int64, *domain.Matcher, error) {
	gen, _, err := m.gens.AssetGeneration(ctx, orgID)
	if err != nil {
		return 0, nil, err
	}
	if gen == 0 { // the Organization never had an Asset
		return 0, domain.NewMatcher(nil), nil
	}
	m.mu.Lock()
	cached, ok := m.byOrg[orgID]
	m.mu.Unlock()
	if ok && cached.generation == gen {
		return gen, cached.matcher, nil
	}
	gen, assets, err := m.gens.MatchableAssets(ctx, orgID)
	if err != nil {
		return 0, nil, err
	}
	matcher := domain.NewMatcher(assets)
	m.mu.Lock()
	if c, ok := m.byOrg[orgID]; !ok || c.generation < gen {
		m.byOrg[orgID] = generationMatcher{generation: gen, matcher: matcher}
	}
	m.mu.Unlock()
	return gen, matcher, nil
}

// MatchNewObservables matches Observables that are new to the Organization against its current Assets and stores
// their matches (ADR-0021). The extract step calls it under the Organization's lock, before it adds them to the
// Organization's Observable state, so a rescan either sees them there or finds their matches stored. Safe to repeat.
type MatchNewObservables struct {
	Matchers *Matchers
	Store    AssetMatchStore
}

// Handle matches the Observables and writes their matches with version (the lock's clock reading).
func (c MatchNewObservables) Handle(
	ctx context.Context,
	orgID string,
	version time.Time,
	observables []domain.ObservableRef,
) error {
	observables = slices.DeleteFunc(slices.Clone(observables), func(o domain.ObservableRef) bool {
		return !slices.Contains(domain.MatchableTypes, o.Type)
	})
	if len(observables) == 0 {
		return nil
	}
	gen, matcher, err := c.Matchers.Current(ctx, orgID)
	if err != nil || gen == 0 {
		return err
	}
	return c.Store.WriteMatches(ctx, orgID, version, domain.MatchAll(matcher, observables), nil)
}

// RematchAssets brings an Organization's stored matches up to one Asset generation after an Asset change (the
// rematch_assets job, ADR-0021): it matches every IP, domain and URL Observable of the Organization and, under the
// Organization's lock, writes only the differences with what is stored. A job for an older generation than the
// current one does nothing: the newer generation's job is queued.
type RematchAssets struct {
	Matchers    *Matchers
	Generations AssetGenerations
	Store       AssetMatchStore
	Lock        OrgLock
	Observables MatchableObservables
}

// Rematch is what a rescan did, for the worker's log line.
type Rematch struct {
	// Outdated: a newer generation exists, so nothing was written.
	Outdated bool
	// Observables is how many Observables were scanned; Added and Removed the matches written.
	Observables, Added, Removed int
}

// errGenerationAhead reports a job for a generation the database does not have yet (it is queued in the
// transaction that bumps it, so this means a stale read): the job is retried.
var errGenerationAhead = errors.New("asset generation not committed yet")

// Handle rescans for generation. Safe to repeat: a second run finds nothing to change.
func (r RematchAssets) Handle(ctx context.Context, orgID string, generation int64) (Rematch, error) {
	gen, matcher, err := r.Matchers.Current(ctx, orgID)
	switch {
	case err != nil:
		return Rematch{}, err
	case gen > generation:
		return Rematch{Outdated: true}, nil
	case gen < generation:
		return Rematch{}, errGenerationAhead
	}
	// Wait for extract steps that hold the lock now: they may have matched their new Observables with an older
	// generation, and their rows must be in the Organization's state before the scan reads it. Later ones match
	// with this generation or a newer one.
	if err := r.Lock.WithOrgLock(ctx, orgID, func(time.Time) error { return nil }); err != nil {
		return Rematch{}, err
	}
	var (
		out   Rematch
		found []domain.AssetMatch
	)
	err = r.Observables.EachMatchable(ctx, orgID, func(o domain.ObservableRef) error {
		out.Observables++
		for _, id := range matcher.Match(o.Type, o.Value) {
			found = append(found, domain.AssetMatch{Type: o.Type, Value: o.Value, AssetID: id})
		}
		return nil
	})
	if err != nil {
		return Rematch{}, err
	}
	err = r.Lock.WithOrgLock(ctx, orgID, func(version time.Time) error {
		current, _, err := r.Generations.AssetGeneration(ctx, orgID)
		if err != nil {
			return err
		}
		if current != generation {
			out.Outdated = true
			return nil
		}
		stored, err := r.Store.StoredMatches(ctx, orgID)
		if err != nil {
			return err
		}
		add, remove := domain.MatchChanges(matcher, found, stored)
		out.Added, out.Removed = len(add), len(remove)
		return r.Store.WriteMatches(ctx, orgID, version, add, remove)
	})
	if err != nil || out.Outdated {
		return out, err
	}
	return out, r.Generations.SetMatchedGeneration(ctx, orgID, generation)
}
