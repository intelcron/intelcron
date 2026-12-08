package command_test

import (
	"context"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/alerting/app/command"
	"github.com/intelcron/intelcron/internal/alerting/domain"
)

type fakeRunFacts struct {
	f   domain.RunFacts
	err error
}

func (f fakeRunFacts) RunFacts(context.Context, string) (domain.RunFacts, error) { return f.f, f.err }

type fakeObservables struct{ asked [][]string }

func (f *fakeObservables) NewObservables(
	_ context.Context,
	_, _, _ string,
	types []string,
) ([]domain.ObservableRef, error) {
	f.asked = append(f.asked, types)
	return []domain.ObservableRef{{Type: "ip", Value: "192.0.2.3"}}, nil
}

type fakeAlerts struct {
	rules  []domain.AlertRule
	firing []command.AlertFiring
}

func (f *fakeAlerts) ListAlertRules(context.Context, string, string) ([]domain.AlertRule, error) {
	return f.rules, nil
}

func (f *fakeAlerts) FireAlerts(_ context.Context, a command.AlertFiring) (int, error) {
	f.firing = append(f.firing, a)
	return len(a.Alerts), nil
}

// fakeLinks links every Observable to the Connector's site.
type fakeLinks struct{}

func (fakeLinks) ObservableLink(connector string) domain.ObservableLink {
	return func(typ, _, _ string) string { return "https://" + connector + ".example/" + typ }
}

func TestEvaluateRun(t *testing.T) {
	finished := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	older := finished.Add(-time.Hour)
	facts := domain.RunFacts{
		RunID:        "r2",
		OrgID:        "org",
		QueryID:      "q1",
		QueryName:    "S7",
		Connector:    "shodan",
		TrackedTypes: []string{"ip", "port"},
		Complete:     true,
		Results:      30,
		FinishedAt:   finished,
		Previous:     []int{10},
	}
	rules := []domain.AlertRule{
		{ID: "hit", Type: domain.NewHit, Enabled: true, CreatedAt: older, NewHitTypes: []string{"ip"}},
		{ID: "vol", Type: domain.VolumeChange, Enabled: true, CreatedAt: older,
			Volume: &domain.Volume{Direction: "increase", Unit: "count", Threshold: 5}},
		{ID: "off", Type: domain.NewHit, Enabled: false, CreatedAt: older},
		{ID: "asset", Type: domain.AssetHit, Enabled: true, CreatedAt: older},
	}
	var evaluated command.Evaluation
	run := func(f domain.RunFacts) (*fakeAlerts, *fakeObservables) {
		alerts, obs := &fakeAlerts{rules: rules}, &fakeObservables{}
		e := command.EvaluateRun{
			Runs: fakeRunFacts{f: f}, Observables: obs, Alerts: alerts, Links: fakeLinks{}, PublicURL: "https://x",
		}
		var err error
		if evaluated, err = e.Handle(t.Context(), f.RunID); err != nil {
			t.Fatal(err)
		}
		return alerts, obs
	}

	alerts, obs := run(facts)
	if len(alerts.firing) != 2 || alerts.firing[0].Rule.ID != "hit" || alerts.firing[1].Rule.ID != "vol" {
		t.Fatalf("fired: %+v", alerts.firing)
	}
	if evaluated != (command.Evaluation{QueryID: "q1", Alerts: 2, Rules: 2}) {
		t.Errorf("evaluation: %+v", evaluated)
	}
	if len(obs.asked) != 1 || len(obs.asked[0]) != 1 || obs.asked[0][0] != "ip" {
		t.Errorf("New hit asks only for its narrowed types: %v", obs.asked)
	}
	msg := alerts.firing[0].Message(alerts.firing[0].Alerts)
	if msg.Title != "New hit on S7" || msg.Table == nil || len(msg.Table.Rows) != 1 ||
		msg.Table.Rows[0][3].Link != "https://shodan.example/ip" {
		t.Errorf("message with the Query's platform link: %+v", msg)
	}

	baseline := facts
	baseline.Previous = nil
	if alerts, obs := run(baseline); len(alerts.firing) != 0 || len(obs.asked) != 0 {
		t.Errorf("baseline Run: %+v", alerts.firing)
	}
	failed := facts
	failed.Complete = false
	if alerts, _ := run(failed); len(alerts.firing) != 0 {
		t.Errorf("a Run that is not complete: %+v", alerts.firing)
	}
	e := command.EvaluateRun{Runs: fakeRunFacts{err: domain.ErrNotFound}, Alerts: &fakeAlerts{}}
	if _, err := e.Handle(t.Context(), "gone"); err != nil {
		t.Errorf("a Run that is gone: %v", err)
	}
}
