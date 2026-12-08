package command_test

import (
	"context"
	"errors"
	"testing"

	"github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

type oneQuery struct{ q domain.Query }

func (o oneQuery) Query(_ context.Context, _, id string) (domain.Query, error) {
	if id != o.q.ID {
		return domain.Query{}, domain.ErrNotFound
	}
	return o.q, nil
}

// manualRuns queues at most one active Run and remembers Idempotency-Keys, like the PostgreSQL store.
type manualRuns struct {
	active bool
	byKey  map[string]domain.Run
	queued int
}

func (m *manualRuns) QueueManualRun(_ context.Context, _ domain.Query, by, key string) (domain.Run, error) {
	if r, ok := m.byKey[key]; ok {
		return r, nil
	}
	if m.active {
		return domain.Run{}, domain.ErrRunActive
	}
	m.active, m.queued = true, m.queued+1
	r := domain.Run{ID: key + "-run", Status: domain.RunQueued, Trigger: domain.TriggerManual}
	if m.byKey == nil {
		m.byKey = map[string]domain.Run{}
	}
	m.byKey[key] = r
	_ = by
	return r, nil
}

type connectors map[string]bool

func (c connectors) Enabled(context.Context, string) (map[string]bool, error) { return c, nil }

func TestRunNow(t *testing.T) {
	as := func(user string, role auth.Role) context.Context {
		return auth.WithPrincipal(context.Background(), auth.Principal{UserID: user, OrgID: "org", Role: role})
	}
	query := domain.Query{ID: "q1", OrgID: "org", AuthorID: "ana", Connector: "shodan", Status: domain.Active}
	newRunNow := func(q domain.Query, runs *manualRuns, on bool) command.RunNow {
		return command.RunNow{Queries: oneQuery{q}, Runs: runs, Connectors: connectors{"shodan": on}}
	}

	// The author queues a Run; the same key returns the same Run; another key while it runs is refused.
	runs := &manualRuns{}
	run, err := newRunNow(query, runs, true).Handle(as("ana", auth.RoleAnalyst), "q1", "k1")
	if err != nil || run.Status != domain.RunQueued || run.Trigger != domain.TriggerManual {
		t.Fatalf("Run now: %+v %v", run, err)
	}
	if again, err := newRunNow(
		query,
		runs,
		true,
	).Handle(as("ana", auth.RoleAnalyst), "q1", "k1"); err != nil || again.ID != run.ID ||
		runs.queued != 1 {
		t.Errorf("same Idempotency-Key: %+v %v (queued %d)", again, err, runs.queued)
	}
	if _, err := newRunNow(query, runs, true).Handle(as("ana", auth.RoleAnalyst), "q1", "k2"); !errors.Is(
		err,
		domain.ErrRunActive,
	) {
		t.Errorf("while a Run is active: %v", err)
	}

	// Who may: Admins any Query, Analysts their own, Viewers never.
	for name, c := range map[string]struct {
		ctx  context.Context
		want error
	}{
		"admin":         {as("ada", auth.RoleAdmin), nil},
		"other analyst": {as("bob", auth.RoleAnalyst), auth.ErrForbidden},
		"viewer":        {as("vic", auth.RoleViewer), auth.ErrForbidden},
	} {
		if _, err := newRunNow(query, &manualRuns{}, true).Handle(c.ctx, "q1", "k"); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}

	// Not while paused or with the Connector disabled; a key is required; unknown Query 404.
	paused := query
	paused.Status = domain.Paused
	var cannot domain.CannotRunError
	if _, err := newRunNow(paused, &manualRuns{}, true).Handle(as("ana", auth.RoleAnalyst), "q1", "k"); !errors.As(
		err,
		&cannot,
	) {
		t.Errorf("paused: %v", err)
	}
	if _, err := newRunNow(query, &manualRuns{}, false).Handle(as("ana", auth.RoleAnalyst), "q1", "k"); !errors.As(
		err,
		&cannot,
	) {
		t.Errorf("Connector disabled: %v", err)
	}
	var invalid domain.InvalidFieldError
	if _, err := newRunNow(query, &manualRuns{}, true).Handle(as("ana", auth.RoleAnalyst), "q1", ""); !errors.As(
		err,
		&invalid,
	) {
		t.Errorf("no key: %v", err)
	}
	if _, err := newRunNow(query, &manualRuns{}, true).Handle(as("ana", auth.RoleAnalyst), "nope", "k"); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Errorf("unknown Query: %v", err)
	}
}
