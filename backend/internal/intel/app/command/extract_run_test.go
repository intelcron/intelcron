package command_test

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/intel/app/command"
	"github.com/intelcron/intelcron/internal/intel/domain"
)

type fakeRuns struct {
	deleted   bool   // the Query was deleted
	status    string // "extracting" until completed or failed
	completed *command.Completion
	failed    string
}

func (r *fakeRuns) StartExtract(_ context.Context, runID string) (command.ExtractTarget, error) {
	if r.status != "extracting" {
		return command.ExtractTarget{}, command.ErrRunNotExtractable
	}
	return command.ExtractTarget{
		RunID:        runID,
		OrgID:        "org",
		QueryID:      "q",
		Connector:    "shodan",
		FetchedAt:    time.Now(),
		QueryDeleted: r.deleted,
	}, nil
}

func (r *fakeRuns) CompleteRun(_ context.Context, _ string, c command.Completion) error {
	r.completed, r.status = &c, "succeeded"
	return nil
}

func (r *fakeRuns) FailExtract(_ context.Context, _, reason string) error {
	r.failed, r.status = reason, "failed"
	return nil
}

type fakeRaw struct {
	rows []command.RawResult
	err  error
}

func (f fakeRaw) StreamRun(context.Context, string, string, string) iter.Seq2[command.RawResult, error] {
	return func(yield func(command.RawResult, error) bool) {
		for _, r := range f.rows {
			if !yield(r, nil) {
				return
			}
		}
		if f.err != nil {
			yield(command.RawResult{}, f.err)
		}
	}
}

// fakeSightings keeps the Observables per Run; an Observable is new for the Run that inserted it first.
type fakeSightings struct {
	inserts   int
	firstRun  map[domain.Observable]string
	extractor string
}

func (s *fakeSightings) RunHasSightings(_ context.Context, _, _, runID string) (bool, error) {
	for _, r := range s.firstRun {
		if r == runID {
			return true, nil
		}
	}
	return false, nil
}

func (s *fakeSightings) InsertRun(
	_ context.Context,
	t command.ExtractTarget,
	extractor string,
	observables []domain.Observable,
	_ map[domain.Observable]string,
) error {
	s.inserts++
	s.extractor = extractor
	if s.firstRun == nil {
		s.firstRun = map[domain.Observable]string{}
	}
	for _, i := range observables {
		if _, ok := s.firstRun[i]; !ok {
			s.firstRun[i] = t.RunID
		}
	}
	return nil
}

// fakeState keeps the Observable state tables in memory, by key, newest write wins; fakeLock counts lock uses.
type fakeState struct {
	query      map[string]domain.QueryObservableState
	org        map[string]domain.OrgObservableState
	queryWrite int
}

func (f *fakeState) QueryStates(
	context.Context,
	string,
	string,
	[]domain.Observable,
) (map[string]domain.QueryObservableState, error) {
	return maps.Clone(f.query), nil
}

func (f *fakeState) WriteQueryStates(
	_ context.Context,
	_, _ string,
	_ time.Time,
	rows []domain.QueryObservableState,
) error {
	if f.query == nil {
		f.query = map[string]domain.QueryObservableState{}
	}
	f.queryWrite += len(rows)
	for _, r := range rows {
		f.query[domain.Key(r.Observable.Type, r.Observable.Value)] = r
	}
	return nil
}

func (f *fakeState) OrgStates(
	context.Context,
	string,
	[]domain.Observable,
) (map[string]domain.OrgObservableState, error) {
	return maps.Clone(f.org), nil
}

func (f *fakeState) WriteOrgStates(_ context.Context, _ string, _ time.Time, rows []domain.OrgObservableState) error {
	if f.org == nil {
		f.org = map[string]domain.OrgObservableState{}
	}
	for _, r := range rows {
		f.org[domain.Key(r.Observable.Type, r.Observable.Value)] = r
	}
	return nil
}

func (f *fakeState) RemoveQuery(_ context.Context, _, queryID string, _ time.Time) error {
	for k, r := range f.org {
		r.Queries = slices.DeleteFunc(slices.Clone(r.Queries), func(q string) bool { return q == queryID })
		f.org[k] = r
	}
	return nil
}

type fakeLock struct{ held int }

func (l *fakeLock) WithOrgLock(_ context.Context, _ string, fn func(time.Time) error) error {
	l.held++
	return fn(time.Now())
}

// testFormat is the Result format of the test extractor: a small Shodan-like object with ip_str, port, transport
// and asn. Platform extractors are tested in their Connector packages (ADR-0015).
const testFormat = "test.v1"

var testExtractors = domain.Extractors{testFormat: {Name: testFormat + "/1", Extract: extractTest}}

func extractTest(raw []byte, set *domain.ObservableSet) error {
	var r struct {
		IP        string `json:"ip_str"`
		Port      int    `json:"port"`
		Transport string `json:"transport"`
		ASN       string `json:"asn"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	set.Put(domain.IP)(domain.NormalizeIP(r.IP))
	set.Put(domain.Port)(domain.NormalizePort(r.Port, r.Transport))
	set.Put(domain.ASN)(domain.NormalizeASN(r.ASN))
	return nil
}

func row(raw string) command.RawResult {
	return command.RawResult{Schema: testFormat, Raw: []byte(raw)}
}

func TestExtractRun(t *testing.T) {
	rows := []command.RawResult{
		row(`{"ip_str":"198.51.100.7","port":102,"transport":"tcp","asn":"AS64500"}`),
		row(`{"ip_str":"198.51.100.8","port":102,"transport":"tcp","asn":"AS64500"}`),
		row(`not json`), // skipped, the Run still succeeds
		row(`{"ip_str":"198.51.100.7","port":102,"transport":"tcp","asn":"AS64500"}`), // a duplicate
	}
	runs, sightings := &fakeRuns{status: "extracting"}, &fakeSightings{}
	state, lock := &fakeState{}, &fakeLock{}
	e := command.ExtractRun{
		Runs:       runs,
		Raw:        fakeRaw{rows: rows},
		Sightings:  sightings,
		State:      state,
		Lock:       lock,
		Extractors: testExtractors,
	}
	res, err := e.Handle(t.Context(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != command.ExtractionCompleted || res.Observables != 4 || res.New != 4 || res.Skipped != 1 ||
		len(res.SkippedErrors) != 1 {
		t.Errorf("extraction: %+v", res)
	}
	c := runs.completed
	if c == nil || c.UniqueObservables != 4 || c.NewByType["ip"] != 2 || c.NewByType["port"] != 1 ||
		c.NewByType["asn"] != 1 {
		t.Errorf("first Run: %+v", c)
	}
	if sightings.inserts != 1 || sightings.extractor != "test.v1/1" {
		t.Errorf("one insert per Run with the extractor name: %d %q", sightings.inserts, sightings.extractor)
	}
	if state.queryWrite != 4 || len(state.org) != 4 || lock.held != 1 {
		t.Errorf(
			"state: %d Query rows written, %d Organization rows, lock taken %d times",
			state.queryWrite,
			len(state.org),
			lock.held,
		)
	}

	// A retry of a completed Run does nothing.
	if res, err := e.Handle(t.Context(), "run"); err != nil || res.Status != command.ExtractionNone ||
		sightings.inserts != 1 {
		t.Errorf("retry after completion: %v, inserts %d", err, sightings.inserts)
	}

	// A retry after the insert but before completion: no second insert, the same new Observables.
	runs.status = "extracting"
	_, err = e.Handle(t.Context(), "run")
	if err != nil || sightings.inserts != 1 || runs.completed.NewByType["ip"] != 2 ||
		state.queryWrite != 4 {
		t.Errorf(
			"retry after insert: %v, inserts %d, %+v, Query rows written %d",
			err,
			sightings.inserts,
			runs.completed,
			state.queryWrite,
		)
	}

	// The next Run sees one IP again and one new one: only the new one counts as new.
	next := &fakeRuns{status: "extracting"}
	e2 := command.ExtractRun{Runs: next, Raw: fakeRaw{rows: []command.RawResult{
		row(`{"ip_str":"198.51.100.8","port":102}`), row(`{"ip_str":"198.51.100.9","port":102}`),
	}}, Sightings: sightings, State: state, Lock: lock, Extractors: testExtractors}
	if _, err := e2.Handle(t.Context(), "run-2"); err != nil {
		t.Fatal(err)
	}
	if c := next.completed; c == nil || c.UniqueObservables != 3 || c.NewByType["ip"] != 1 || c.NewByType["port"] != 0 {
		t.Errorf("second Run: %+v", next.completed)
	}
	if r := state.query[domain.Key(domain.IP, "198.51.100.8")]; r.RunsSeen != 2 || r.FirstRun != "run" ||
		r.LastRun != "run-2" {
		t.Errorf("seen in both Runs: %+v", r)
	}

	// No Results: complete with zero counts, nothing inserted.
	empty := &fakeRuns{status: "extracting"}
	inserts := sightings.inserts
	_, _ = command.ExtractRun{
		Runs:       empty,
		Raw:        fakeRaw{},
		Sightings:  sightings,
		State:      state,
		Lock:       lock,
		Extractors: testExtractors,
	}.Handle(t.Context(), "run-3")
	if empty.completed == nil || empty.completed.UniqueObservables != 0 || sightings.inserts != inserts {
		t.Errorf("empty Run: %+v", empty.completed)
	}

	// A format without an extractor fails the Run with the reason.
	unknown := &fakeRuns{status: "extracting"}
	_, _ = command.ExtractRun{
		Runs:       unknown,
		Raw:        fakeRaw{rows: []command.RawResult{{Schema: "censys.v9", Raw: []byte(`{}`)}}},
		Sightings:  sightings,
		State:      state,
		Lock:       lock,
		Extractors: testExtractors,
	}.Handle(t.Context(), "run-4")
	if !strings.Contains(unknown.failed, "censys.v9") || unknown.completed != nil {
		t.Errorf("unknown format: %q", unknown.failed)
	}

	// A read error is returned, so the job is retried; the Run stays extracting.
	broken := &fakeRuns{status: "extracting"}
	_, err = command.ExtractRun{
		Runs:       broken,
		Raw:        fakeRaw{err: errors.New("clickhouse down")},
		Sightings:  sightings,
		State:      state,
		Lock:       lock,
		Extractors: testExtractors,
	}.Handle(t.Context(), "run-5")
	if err == nil || broken.status != "extracting" {
		t.Errorf("read error: %v, status %s", err, broken.status)
	}

	// The Query was deleted after the fetch: the Run fails and nothing is recorded.
	gone := &fakeRuns{status: "extracting", deleted: true}
	before := state.queryWrite
	deletedRun := command.ExtractRun{
		Runs:       gone,
		Raw:        fakeRaw{rows: rows},
		Sightings:  sightings,
		State:      state,
		Lock:       lock,
		Extractors: testExtractors,
	}
	res, err = deletedRun.Handle(t.Context(), "run-6")
	if err != nil || gone.failed != "The Query was deleted." || res.Status != command.ExtractionFailed ||
		state.queryWrite != before {
		t.Errorf("deleted Query: %v %q, %d rows written", err, gone.failed, state.queryWrite-before)
	}
}

type fakeDeleted bool

func (d fakeDeleted) QueryDeleted(context.Context, string) (bool, error) { return bool(d), nil }

func TestRecordObservablesLeavesDeletedQueriesOutOfTheOrganization(t *testing.T) {
	state := &fakeState{}
	observable := domain.Observable{Type: domain.IP, Value: "192.0.2.1"}
	target := command.ExtractTarget{RunID: "r", OrgID: "org", QueryID: "q", FetchedAt: time.Now()}
	_, err := (command.RecordObservables{State: state, Lock: &fakeLock{}, Deleted: fakeDeleted(true)}).Handle(
		t.Context(),
		target,
		[]domain.Observable{observable},
		nil,
	)
	if !errors.Is(err, command.ErrQueryDeleted) {
		t.Fatalf("deleted Query: %v, want ErrQueryDeleted", err)
	}
	if len(state.query) != 1 || len(state.org) != 0 {
		t.Errorf("deleted Query: %d Query rows, %d Organization rows; want 1 and 0", len(state.query), len(state.org))
	}
	state.org = map[string]domain.OrgObservableState{
		domain.Key(observable.Type, observable.Value): {Observable: observable, Queries: []string{"q", "other"}},
	}
	err = (command.RemoveDeletedQuery{State: state, Lock: &fakeLock{}}).Handle(
		t.Context(),
		"org",
		"q",
	)
	if err != nil ||
		!slices.Equal(state.org[domain.Key(observable.Type, observable.Value)].Queries, []string{"other"}) {
		t.Errorf("removal: %v %+v", err, state.org)
	}
}

// insideLock is a lock that knows whether fn is running.
type insideLock struct{ inside bool }

func (l *insideLock) WithOrgLock(_ context.Context, _ string, fn func(time.Time) error) error {
	l.inside = true
	defer func() { l.inside = false }()
	return fn(time.Now())
}

// fakeAssets records the Observables MatchNew was called with; outside the lock it fails.
type fakeAssets struct {
	lock *insideLock
	got  [][]domain.Observable
}

func (f *fakeAssets) MatchNew(_ context.Context, _ string, _ time.Time, observables []domain.Observable) error {
	if !f.lock.inside {
		return errors.New("MatchNew outside the Organization lock")
	}
	f.got = append(f.got, observables)
	return nil
}

func TestRecordObservablesMatchesObservablesNewToTheOrganization(t *testing.T) {
	state, lock := &fakeState{}, &insideLock{}
	assets := &fakeAssets{lock: lock}
	record := command.RecordObservables{State: state, Lock: lock, Assets: assets}
	a := domain.Observable{Type: domain.IP, Value: "192.0.2.1"}
	b := domain.Observable{Type: domain.Domain, Value: "acme.example"}
	run := func(queryID string, observables ...domain.Observable) {
		t.Helper()
		target := command.ExtractTarget{RunID: "r-" + queryID, OrgID: "org", QueryID: queryID, FetchedAt: time.Now()}
		if _, err := record.Handle(t.Context(), target, observables, nil); err != nil {
			t.Fatal(err)
		}
	}
	run("q1", a)
	run("q2", a, b) // a is known to the Organization (another Query saw it): only b is new
	run("q1", a, b) // nothing new
	want := [][]domain.Observable{{a}, {b}, nil}
	if !slices.EqualFunc(assets.got, want, slices.Equal) {
		t.Errorf("MatchNew got %v, want %v", assets.got, want)
	}
}
