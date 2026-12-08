package command_test

import (
	"context"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/monitoring/domain"
)

type fakeScheduler struct {
	due     []domain.DueQuery
	applied []domain.SchedulePlan
}

func (f *fakeScheduler) DueQueries(context.Context, time.Time, int) ([]domain.DueQuery, error) {
	out := f.due
	f.due = nil // a second round finds nothing
	return out, nil
}

func (f *fakeScheduler) Apply(_ context.Context, p domain.SchedulePlan) (command.ScheduleOutcome, error) {
	f.applied = append(f.applied, p)
	if p.RunAt != nil {
		return command.Queued, nil
	}
	return command.Advanced, nil
}

type states map[string]bool

func (s states) Enabled(context.Context, string) (map[string]bool, error) { return s, nil }

func TestScheduleDueRuns(t *testing.T) {
	now := time.Date(2026, 11, 27, 10, 15, 0, 0, time.UTC)
	due := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	hourly := domain.Schedule{Kind: domain.ScheduleCron, Value: "0 * * * *"} // on the hour (presets are spread)
	store := &fakeScheduler{due: []domain.DueQuery{
		{ID: "shodan-due", OrgID: "o", Connector: "shodan", Schedule: hourly, NextRunAt: &due},
		{ID: "censys-off", OrgID: "o", Connector: "censys", Schedule: hourly, NextRunAt: &due},
		{ID: "new", OrgID: "o", Connector: "shodan", Schedule: hourly},
		{
			ID:        "broken",
			OrgID:     "o",
			Connector: "shodan",
			Schedule:  domain.Schedule{Kind: domain.ScheduleCron, Value: "nope"},
		},
	}}
	sum, err := command.ScheduleDueRuns{
		Store:      store,
		Connectors: states{"shodan": true, "censys": false},
		Now:        func() time.Time { return now },
	}.Handle(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sum.Queued != 1 || sum.Advanced != 2 || sum.Skipped != 1 || len(store.applied) != 3 {
		t.Fatalf("summary %+v, applied %d", sum, len(store.applied))
	}
	for _, p := range store.applied {
		if (p.QueryID == "shodan-due") != (p.RunAt != nil) {
			t.Errorf("%s: Run %v (only the due Query on an enabled Connector gets one)", p.QueryID, p.RunAt)
		}
		if p.Next == nil || !p.Next.Equal(time.Date(2026, 11, 27, 11, 0, 0, 0, time.UTC)) {
			t.Errorf("%s: next %v, want 11:00", p.QueryID, p.Next)
		}
	}
}
