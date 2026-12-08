package domain

import (
	"testing"
	"time"
)

func TestPlanSchedule(t *testing.T) {
	now := time.Date(2026, 11, 27, 10, 15, 0, 0, time.UTC)
	hourly := Schedule{Kind: ScheduleCron, Value: "0 * * * *"} // on the hour; presets are spread (TestSpread)
	at := func(h, m int) *time.Time {
		v := time.Date(2026, 11, 27, h, m, 0, 0, time.UTC)
		return &v
	}

	p, _ := PlanSchedule(DueQuery{ID: "q", Schedule: hourly}, now, true)
	if p.RunAt != nil || !p.Next.Equal(*at(11, 0)) {
		t.Errorf("new Query: first Run at the next Schedule time, none now: %+v", p)
	}
	p, _ = PlanSchedule(DueQuery{ID: "q", Schedule: hourly, NextRunAt: at(10, 0)}, now, true)
	if p.RunAt == nil || !p.RunAt.Equal(*at(10, 0)) || !p.Next.Equal(*at(11, 0)) {
		t.Errorf("due Query: Run for 10:00, next 11:00: %+v", p)
	}
	p, _ = PlanSchedule(DueQuery{ID: "q", Schedule: hourly, NextRunAt: at(4, 0)}, now, true)
	if p.RunAt == nil || !p.RunAt.Equal(*at(4, 0)) || !p.Next.Equal(*at(11, 0)) {
		t.Errorf("after 6 hours of downtime: one catch-up Run, then on with the Schedule: %+v", p)
	}
	p, _ = PlanSchedule(DueQuery{ID: "q", Schedule: hourly, NextRunAt: at(10, 0)}, now, false)
	if p.RunAt != nil || !p.Next.Equal(*at(11, 0)) {
		t.Errorf("disabled Connector: no Run, next time moves on: %+v", p)
	}
	never := Schedule{Kind: ScheduleCron, Value: "0 0 30 2 *"} // 30 February
	if p, err := PlanSchedule(DueQuery{ID: "q", Schedule: never}, now, true); err != nil || p.Next != nil {
		t.Errorf("a Schedule without Runs: no next time: %+v %v", p, err)
	}
	// A spread Schedule is resolved with the Query's id: each Query gets its own minute.
	spread := Schedule{Kind: SchedulePreset, Value: "hourly"}
	c, _ := spread.Cron("query-a")
	p, _ = PlanSchedule(DueQuery{ID: "query-a", Schedule: spread}, now, true)
	if want := c.Next(now, 1)[0]; p.Next == nil || !p.Next.Equal(want) ||
		!NextRunTime(spread, "query-a", now).Equal(want) {
		t.Errorf("spread Schedule: next %v, want %v (the Query's own minute)", p.Next, want)
	}
	if NextRunTime(hourly, "q", now) == nil || !NextRunTime(hourly, "q", now).Equal(*at(11, 0)) {
		t.Error("NextRunTime")
	}
}
