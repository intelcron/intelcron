package command_test

import (
	"context"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/domain"
)

// fakeGenerations holds one Organization's generation and Assets; reads counts how often the Assets were read.
type fakeGenerations struct {
	gen, matched int64
	assets       []domain.Asset
	reads        int
	// onGeneration, when set, runs before each AssetGeneration (to change things between steps).
	onGeneration func()
}

func (f *fakeGenerations) AssetGeneration(context.Context, string) (int64, int64, error) {
	if f.onGeneration != nil {
		f.onGeneration()
	}
	return f.gen, f.matched, nil
}

func (f *fakeGenerations) MatchableAssets(context.Context, string) (int64, []domain.Asset, error) {
	f.reads++
	return f.gen, slices.Clone(f.assets), nil
}

func (f *fakeGenerations) SetMatchedGeneration(_ context.Context, _ string, gen int64) error {
	f.matched = max(f.matched, gen)
	return nil
}

// fakeMatches keeps asset_matches in memory.
type fakeMatches struct{ rows map[domain.AssetMatch]bool }

func (f *fakeMatches) WriteMatches(_ context.Context, _ string, _ time.Time, add, remove []domain.AssetMatch) error {
	for _, m := range add {
		f.rows[m] = true
	}
	for _, m := range remove {
		delete(f.rows, m)
	}
	return nil
}

func (f *fakeMatches) StoredMatches(context.Context, string) ([]domain.AssetMatch, error) {
	out := make([]domain.AssetMatch, 0, len(f.rows))
	for m := range f.rows {
		out = append(out, m)
	}
	return out, nil
}

func (f *fakeMatches) sorted() []domain.AssetMatch {
	out, _ := f.StoredMatches(context.Background(), "org")
	domain.SortMatches(out)
	return out
}

type fakeLock struct{ locks int }

func (l *fakeLock) WithOrgLock(_ context.Context, _ string, fn func(time.Time) error) error {
	l.locks++
	return fn(time.Now())
}

type fakeScan []domain.ObservableRef

func (f fakeScan) EachMatchable(_ context.Context, _ string, each func(domain.ObservableRef) error) error {
	for _, o := range f {
		if err := each(o); err != nil {
			return err
		}
	}
	return nil
}

func ipRange(id, start, end string) domain.Asset {
	return domain.Asset{
		ID: id, Type: domain.AssetIPRange, Start: netip.MustParseAddr(start), End: netip.MustParseAddr(end),
	}
}

func TestRematchAssets(t *testing.T) {
	gens := &fakeGenerations{gen: 1, assets: []domain.Asset{
		ipRange("a1", "192.0.2.0", "192.0.2.255"),
		{ID: "a2", Type: domain.AssetDomain, Value: "acme.example"},
	}}
	matches := &fakeMatches{rows: map[domain.AssetMatch]bool{
		{Type: "ip", Value: "198.51.100.1", AssetID: "gone"}: true,
	}}
	lock := &fakeLock{}
	observables := fakeScan{
		{Type: "ip", Value: "192.0.2.1"},
		{Type: "ip", Value: "198.51.100.1"},
		{Type: "url", Value: "https://acme.example/x"},
		{Type: "port", Value: "443/tcp"},
	}
	matchers := command.NewMatchers(gens)
	rematch := command.RematchAssets{
		Matchers: matchers, Generations: gens, Store: matches, Lock: lock, Observables: observables,
	}
	res, err := rematch.Handle(t.Context(), "org", 1)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.AssetMatch{
		{Type: "ip", Value: "192.0.2.1", AssetID: "a1"},
		{Type: "url", Value: "https://acme.example/x", AssetID: "a2"},
	}
	if got := matches.sorted(); !slices.Equal(got, want) || res.Added != 2 || res.Removed != 1 ||
		res.Observables != 4 || gens.matched != 1 {
		t.Errorf("rematch: %+v, matches %v, matched generation %d; want %v", res, got, gens.matched, want)
	}
	if lock.locks != 2 {
		t.Errorf("took the lock %d times, want 2 (wait for extract steps, write)", lock.locks)
	}

	// Again: nothing to change, and the Assets are not read again for the same generation.
	if res, err := rematch.Handle(t.Context(), "org", 1); err != nil || res.Added+res.Removed != 0 || gens.reads != 1 {
		t.Errorf("again: %+v %v, %d Asset reads", res, err, gens.reads)
	}

	// A job for an older generation does nothing.
	gens.gen, gens.assets = 2, gens.assets[:1]
	if res, err := rematch.Handle(t.Context(), "org", 1); err != nil || !res.Outdated {
		t.Errorf("older generation: %+v %v", res, err)
	}
	if got := matches.sorted(); !slices.Equal(got, want) {
		t.Errorf("older generation wrote: %v", got)
	}

	// The generation moves on during the scan: nothing is written, and the generation stays unmatched.
	calls := 0
	gens.onGeneration = func() {
		calls++
		if calls == 2 { // the re-check under the lock
			gens.gen = 3
		}
	}
	if res, err := rematch.Handle(t.Context(), "org", 2); err != nil || !res.Outdated {
		t.Errorf("moved on: %+v %v", res, err)
	}
	if got := matches.sorted(); !slices.Equal(got, want) || gens.matched != 1 {
		t.Errorf("moved on wrote: %v, matched generation %d", got, gens.matched)
	}

	// The job of the newest generation removes the domain's match.
	gens.onGeneration = nil
	if _, err := rematch.Handle(t.Context(), "org", 3); err != nil {
		t.Fatal(err)
	}
	if got := matches.sorted(); !slices.Equal(got, want[:1]) || gens.matched != 3 {
		t.Errorf("generation 3: %v, matched generation %d", got, gens.matched)
	}
}

func TestMatchNewObservables(t *testing.T) {
	gens := &fakeGenerations{}
	matches := &fakeMatches{rows: map[domain.AssetMatch]bool{}}
	match := command.MatchNewObservables{Matchers: command.NewMatchers(gens), Store: matches}
	observables := []domain.ObservableRef{{Type: "ip", Value: "192.0.2.1"}, {Type: "hash", Value: "ab"}}
	if err := match.Handle(t.Context(), "org", time.Now(), observables); err != nil || len(matches.rows) != 0 ||
		gens.reads != 0 {
		t.Errorf("no Assets ever: %v, %v, %d reads", err, matches.rows, gens.reads)
	}
	gens.gen, gens.assets = 1, []domain.Asset{ipRange("a1", "192.0.2.0", "192.0.2.9")}
	if err := match.Handle(t.Context(), "org", time.Now(), observables); err != nil {
		t.Fatal(err)
	}
	if got := matches.sorted(); !slices.Equal(
		got,
		[]domain.AssetMatch{{Type: "ip", Value: "192.0.2.1", AssetID: "a1"}},
	) {
		t.Errorf("matches: %v", got)
	}
}
