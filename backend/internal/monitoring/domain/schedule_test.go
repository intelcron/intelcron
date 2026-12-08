package domain

import (
	"errors"
	"testing"
	"time"
)

var from = time.Date(2026, 11, 27, 10, 15, 0, 0, time.UTC) // a Friday

func TestPresets(t *testing.T) {
	for preset, want := range map[string]int{
		"every-30-minutes": 1440,
		"hourly":           720,
		"every-6-hours":    120,
		"every-12-hours":   60,
		"daily":            30,
	} {
		c, err := Schedule{Kind: SchedulePreset, Value: preset}.Parse()
		if err != nil || c.RunsIn(from, 30) != want {
			t.Errorf("%s: %d Runs per month %v, want %d", preset, c.RunsIn(from, 30), err, want)
		}
	}
	if len(Presets) != len(PresetOrder) {
		t.Error("PresetOrder must list every preset")
	}
	var invalid InvalidScheduleError
	if _, err := (Schedule{Kind: SchedulePreset, Value: "weekly"}).Parse(); !errors.As(err, &invalid) {
		t.Errorf("unknown preset: %v", err)
	}
}

func TestCron(t *testing.T) {
	c, err := Schedule{Kind: ScheduleCron, Value: "0 6 * * 1-5"}.Parse()
	if err != nil {
		t.Fatal(err)
	}
	if n := c.RunsIn(from, 30); n < 20 || n > 23 {
		t.Errorf("weekdays at 06:00: %d Runs in 30 days", n)
	}
	next := c.Next(from, 3)
	want := []time.Time{
		time.Date(2026, 11, 30, 6, 0, 0, 0, time.UTC), // Monday
		time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 2, 6, 0, 0, 0, time.UTC),
	}
	if len(next) != 3 || !next[0].Equal(want[0]) || !next[2].Equal(want[2]) {
		t.Errorf("next Runs %v, want %v", next, want)
	}

	// Day of month and day of week both restricted: either matches (standard CRON).
	c, _ = ParseCron("0 0 1 * 0")
	if n := c.RunsIn(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), 30); n != 1+4 {
		t.Errorf("1st (a Wednesday) or Sunday in April 2026: %d Runs, want 5", n)
	}
	// 7 is Sunday too; steps from a number run to the end of the range.
	c, _ = ParseCron("10/20 9 * * 7")
	if next := c.Next(from, 3); len(next) != 3 || next[0].Weekday() != time.Sunday || next[0].Minute() != 10 ||
		next[2].Minute() != 50 {
		t.Errorf("Sundays at 09:10, 09:30, 09:50: %v", next)
	}

	for expr, reason := range map[string]string{
		"0 6 * *":     "5 fields",
		"60 * * * *":  "Minute must be between 0 and 59.",
		"* * 0 * *":   "Day of month must be between 1 and 31.",
		"*/0 * * * *": "Invalid step",
		"a * * * *":   "is not valid in minute",
		"5-1 * * * *": "Minute must be between 0 and 59.",
	} {
		_, err := ParseCron(expr)
		var invalid InvalidScheduleError
		if !errors.As(err, &invalid) || !contains(invalid.Reason, reason) {
			t.Errorf("%q: %v, want %q", expr, err, reason)
		}
	}
	if n := (Schedule{Kind: ScheduleCron, Value: "  0   6 * *  1-5 "}).Normalize().Value; n != "0 6 * * 1-5" {
		t.Errorf("normalized CRON %q", n)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
