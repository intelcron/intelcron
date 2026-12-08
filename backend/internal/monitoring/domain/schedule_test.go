package domain

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

var from = time.Date(2026, 11, 27, 10, 15, 0, 0, time.UTC) // a Friday

func TestPresets(t *testing.T) {
	for preset, want := range map[string]int{
		"every-30-minutes": 1440,
		"hourly":           720,
		"every-2-hours":    360,
		"every-4-hours":    180,
		"every-6-hours":    120,
		"every-8-hours":    90,
		"every-12-hours":   60,
		"daily":            30,
		"weekly":           4, // or 5, when the picked weekday comes 5 times in the 30 days
	} {
		s := Schedule{Kind: SchedulePreset, Value: preset}
		if !s.Spread() {
			t.Errorf("%s is not spread", preset)
		}
		// The same for a Query not saved yet and for any Query.
		ids := []string{"", "019b0000-0000-7000-8000-000000000001", "019b0000-0000-7000-8000-00000000abcd"}
		for _, id := range ids {
			c, err := s.Cron(id)
			if n := c.RunsIn(from, 30); err != nil || (n != want && (preset != "weekly" || n != 5)) {
				t.Errorf("%s (%q): %d Runs per month %v, want %d", preset, id, c.RunsIn(from, 30), err, want)
			}
		}
	}
	if len(Presets) != len(PresetOrder) {
		t.Error("PresetOrder must list every preset")
	}
	var invalid InvalidScheduleError
	if err := (Schedule{Kind: SchedulePreset, Value: "monthly"}).Check(); !errors.As(err, &invalid) {
		t.Errorf("unknown preset: %v", err)
	}
}

func TestCron(t *testing.T) {
	c, err := Schedule{Kind: ScheduleCron, Value: "0 6 * * 1-5"}.Cron("q")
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
	c, _ = ParseCron("0 0 1 * 0", "")
	if n := c.RunsIn(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), 30); n != 1+4 {
		t.Errorf("1st (a Wednesday) or Sunday in April 2026: %d Runs, want 5", n)
	}
	// 7 is Sunday too; steps from a number run to the end of the range.
	c, _ = ParseCron("10/20 9 * * 7", "")
	if next := c.Next(from, 3); len(next) != 3 || next[0].Weekday() != time.Sunday || next[0].Minute() != 10 ||
		next[2].Minute() != 50 {
		t.Errorf("Sundays at 09:10, 09:30, 09:50: %v", next)
	}

	for expr, reason := range map[string]string{
		"0 6 * *":           "5 fields",
		"60 * * * *":        "Minute must be between 0 and 59.",
		"* * 0 * *":         "Day of month must be between 1 and 31.",
		"*/0 * * * *":       "Invalid step",
		"a * * * *":         "is not valid in minute",
		"5-1 * * * *":       "Minute must be between 0 and 59.",
		"H/90 * * * *":      "larger than minute allows (at most 60)",
		"H(0-9)/20 * * * *": "larger than minute allows (at most 10)",
		"H(5) * * * *":      "use H, H/n, H(a-b) or H(a-b)/n",
		"Hx * * * *":        "use H, H/n, H(a-b) or H(a-b)/n",
		"0 H(20-30) * * *":  "Hour must be between 0 and 23.",
	} {
		_, err := ParseCron(expr, "q")
		var invalid InvalidScheduleError
		if !errors.As(err, &invalid) || !contains(invalid.Reason, reason) {
			t.Errorf("%q: %v, want %q", expr, err, reason)
		}
	}
	if n := (Schedule{Kind: ScheduleCron, Value: "  0   6 * *  1-5 "}).Normalize().Value; n != "0 6 * * 1-5" {
		t.Errorf("normalized CRON %q", n)
	}
}

// TestSpread checks H: a fixed pick per Query and field, within the field, spread over Queries (ADR-0018).
func TestSpread(t *testing.T) {
	c, err := ParseCron("H H/4 H(1-5) * H", "query-1")
	if err != nil {
		t.Fatal(err)
	}
	again, _ := ParseCron("H H/4 H(1-5) * H", "query-1")
	if !slices.Equal(c.Next(from, 5), again.Next(from, 5)) {
		t.Error("the same Query must get the same times")
	}
	for _, next := range c.Next(from, 5) {
		if next.Hour()%4 != c.Next(from, 1)[0].Hour()%4 || next.Day() < 1 {
			t.Errorf("H/4 hours: %v", c.Next(from, 5))
		}
	}
	if n := count(c.daysOfMonth); n != 1 || slices.Index(c.daysOfMonth, true) > 5 {
		t.Errorf("H(1-5) picks one day of the month from 1 to 5: %v", c.daysOfMonth)
	}
	if c.daysOfWeek[7] {
		t.Error("H in day of week picks from 0 to 6")
	}
	// Without H a Schedule is not spread, and its times do not depend on the Query.
	plain := Schedule{Kind: ScheduleCron, Value: "0 */4 * * *"}
	a, _ := plain.Cron("query-1")
	b, _ := plain.Cron("query-2")
	if plain.Spread() || !slices.Equal(a.Next(from, 3), b.Next(from, 3)) {
		t.Error("a CRON expression without H runs at its exact times")
	}

	// 148 Queries every 4 hours (the data that asked for this): spread over the 240 minutes of the interval
	// instead of all at once. Picked at random, 148 in 240 minutes fill about 110 of them, a few at most in one.
	perSlot := map[int]int{}
	s := Schedule{Kind: SchedulePreset, Value: "every-4-hours"}
	for i := range 148 {
		c, err := s.Cron(fmt.Sprintf("019b%04x-0000-7000-8000-%012x", i, i*7919))
		if err != nil {
			t.Fatal(err)
		}
		first := c.Next(from, 1)[0]
		perSlot[(first.Hour()%4)*60+first.Minute()]++
	}
	most := 0
	for _, n := range perSlot {
		most = max(most, n)
	}
	if len(perSlot) < 90 || most > 5 {
		t.Errorf("148 Queries in %d of 240 minutes, at most %d in one; want them spread", len(perSlot), most)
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
