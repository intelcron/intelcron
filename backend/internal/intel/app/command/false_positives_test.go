package command_test

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/intel/app/command"
	"github.com/intelcron/intelcron/internal/intel/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

type fakeQueryFacts map[string]domain.QueryFacts

func (f fakeQueryFacts) Query(_ context.Context, id string) (domain.QueryFacts, error) {
	q, ok := f[id]
	if !ok {
		return q, domain.ErrNotFound
	}
	return q, nil
}

// fakeMarkStore returns one change per Observable.
type fakeMarkStore struct{ by string }

func (s *fakeMarkStore) Mark(
	_ context.Context,
	orgID, queryID string,
	r domain.MarkRequest,
	by string,
) ([]domain.MarkChange, error) {
	s.by = by
	out := make([]domain.MarkChange, len(r.Observables))
	for i, observable := range r.Observables {
		out[i] = domain.MarkChange{
			OrgID:      orgID,
			Observable: observable,
			QueryID:    queryID,
			Reason:     r.Reason,
			Version:    time.Now(),
		}
	}
	return out, nil
}

func (s *fakeMarkStore) Unmark(
	_ context.Context,
	orgID, queryID string,
	observables []domain.Observable,
	by string,
) ([]domain.MarkChange, error) {
	s.by = by
	out := make([]domain.MarkChange, len(observables))
	for i, observable := range observables {
		out[i] = domain.MarkChange{
			OrgID:      orgID,
			Observable: observable,
			QueryID:    queryID,
			Removed:    true,
			Version:    time.Now(),
		}
	}
	return out, nil
}

type fakeIndex struct {
	written []domain.MarkChange
	err     error
}

func (f *fakeIndex) WriteMarks(_ context.Context, changes []domain.MarkChange) error {
	if f.err != nil {
		return f.err
	}
	f.written = append(f.written, changes...)
	return nil
}

// discard is the required logger of the use cases that log.
var discard = slog.New(slog.DiscardHandler)

func TestMarkWritesClickHouseRightAway(t *testing.T) {
	queries := fakeQueryFacts{"q": {ID: "q", AuthorID: "author"}}
	observable := domain.Observable{Type: domain.IP, Value: "198.51.100.7"}
	author := auth.WithPrincipal(
		t.Context(),
		auth.Principal{UserID: "author", OrgID: "org", Role: auth.RoleAnalyst},
	)

	store, index := &fakeMarkStore{}, &fakeIndex{}
	mark := command.MarkFalsePositives{Queries: queries, Store: store, Index: index, Log: discard}
	if err := mark.Handle(
		author,
		"q",
		domain.MarkRequest{Observables: []domain.Observable{observable}, Reason: "honeypot"},
	); err != nil {
		t.Fatal(err)
	}
	if len(index.written) != 1 || index.written[0].Removed || store.by != "author" {
		t.Errorf("mark: written %+v by %q", index.written, store.by)
	}
	unmark := command.UnmarkFalsePositives{Queries: queries, Store: store, Index: index, Log: discard}
	if err := unmark.Handle(author, "q", []domain.Observable{observable}); err != nil || len(index.written) != 2 ||
		!index.written[1].Removed {
		t.Errorf("unmark: %v %+v", err, index.written)
	}

	// ClickHouse down: the change is stored (the outbox job copies it later), so the request still succeeds.
	failing := command.MarkFalsePositives{
		Queries: queries,
		Store:   store,
		Index:   &fakeIndex{err: errors.New("clickhouse down")},
		Log:     discard,
	}
	if err := failing.Handle(
		author,
		"q",
		domain.MarkRequest{Observables: []domain.Observable{observable}, Reason: "cdn"},
	); err != nil {
		t.Errorf("a failed copy is not the user's error: %v", err)
	}

	// Another Analyst may not mark on this Query; nothing is written.
	other := auth.WithPrincipal(
		t.Context(),
		auth.Principal{UserID: "other", OrgID: "org", Role: auth.RoleAnalyst},
	)
	index = &fakeIndex{}
	mark.Index = index
	if err := mark.Handle(
		other,
		"q",
		domain.MarkRequest{Observables: []domain.Observable{observable}, Reason: "honeypot"},
	); !errors.Is(err, auth.ErrForbidden) ||
		len(index.written) != 0 {
		t.Errorf("other Analyst: %v %+v", err, index.written)
	}
}

// fakeHistory has n changes with ids "1".."n".
type fakeHistory struct{ n int }

func (h fakeHistory) ChangesAfter(_ context.Context, after string, limit int) ([]domain.MarkChange, string, error) {
	start := 0
	if after != "" {
		start, _ = strconv.Atoi(after)
	}
	var out []domain.MarkChange
	last := after
	for i := start + 1; i <= h.n && len(out) < limit; i++ {
		out = append(
			out,
			domain.MarkChange{OrgID: "org", Observable: domain.Observable{Type: domain.IP, Value: strconv.Itoa(i)}},
		)
		last = strconv.Itoa(i)
	}
	return out, last, nil
}

func TestCopyMarksCopiesEveryChangeInPages(t *testing.T) {
	index := &fakeIndex{}
	n, err := command.CopyMarks{History: fakeHistory{n: 25_001}, Index: index}.Handle(t.Context())
	if err != nil || n != 25_001 || len(index.written) != 25_001 || index.written[25_000].Observable.Value != "25001" {
		t.Errorf("copied %d (%d written): %v", n, len(index.written), err)
	}
	if _, err := (command.CopyMarks{History: fakeHistory{n: 1}, Index: &fakeIndex{err: errors.New("down")}}).Handle(
		t.Context(),
	); err == nil {
		t.Error("a failed copy is an error for migrate")
	}
}
