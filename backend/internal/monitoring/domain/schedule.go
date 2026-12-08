// Package domain holds the monitoring context's rules (standard library only): Queries, Schedules and
// Folders (ADR-0007, docs/PRODUCT.md).
package domain

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ScheduleKind says whether a Schedule is a preset or a custom CRON expression.
type ScheduleKind string

// The ScheduleKind values.
const (
	SchedulePreset ScheduleKind = "preset"
	ScheduleCron   ScheduleKind = "cron"
)

// Presets are the preset Schedules (docs/PRODUCT.md, Schedule), with the CRON expression each one runs on (UTC).
var Presets = map[string]string{
	"every-30-minutes": "*/30 * * * *",
	"hourly":           "0 * * * *",
	"every-6-hours":    "0 */6 * * *",
	"every-12-hours":   "0 */12 * * *",
	"daily":            "0 0 * * *",
}

// PresetOrder lists the presets from most to least frequent.
var PresetOrder = []string{"every-30-minutes", "hourly", "every-6-hours", "every-12-hours", "daily"}

// Schedule is how often a Query runs: a preset name or a 5-field CRON expression in UTC.
type Schedule struct {
	Kind  ScheduleKind
	Value string
}

// InvalidScheduleError explains why a Schedule is not accepted.
type InvalidScheduleError struct{ Reason string }

func (e InvalidScheduleError) Error() string { return e.Reason }

// Cron is a parsed 5-field CRON expression (minute hour day-of-month month day-of-week), UTC.
type Cron struct {
	minutes, hours, daysOfMonth, months, daysOfWeek []bool
	domRestricted, dowRestricted                    bool
}

type cronField struct {
	name     string
	min, max int
}

var cronFields = [5]cronField{
	{"minute", 0, 59}, {"hour", 0, 23}, {"day of month", 1, 31}, {"month", 1, 12}, {"day of week", 0, 7},
}

// Parse checks a Schedule and returns the CRON it runs on.
func (s Schedule) Parse() (Cron, error) {
	switch s.Kind {
	case SchedulePreset:
		expr, ok := Presets[s.Value]
		if !ok {
			return Cron{}, InvalidScheduleError{Reason: fmt.Sprintf("%q is not a preset Schedule.", s.Value)}
		}
		return ParseCron(expr)
	case ScheduleCron:
		return ParseCron(s.Value)
	default:
		return Cron{}, InvalidScheduleError{Reason: "Choose a preset or a custom CRON Schedule."}
	}
}

// ParseCron parses a 5-field CRON expression: `*`, numbers, ranges `a-b`, lists `a,b` and steps `*/n` or
// `a-b/n`. Day of week 0–7 (0 and 7 are Sunday). Same rules as the Create Query page (frontend mock/cron.ts).
func ParseCron(expression string) (Cron, error) {
	parts := strings.Fields(expression)
	if len(parts) != 5 {
		return Cron{}, InvalidScheduleError{Reason: fmt.Sprintf(
			"A CRON expression has 5 fields (minute hour day-of-month month day-of-week); this one has %d.",
			len(parts),
		)}
	}
	sets := make([][]bool, 5)
	for i, raw := range parts {
		set, err := parseCronField(raw, cronFields[i])
		if err != nil {
			return Cron{}, err
		}
		sets[i] = set
	}
	if sets[4][7] {
		sets[4][0] = true
	}
	return Cron{
		minutes: sets[0], hours: sets[1], daysOfMonth: sets[2], months: sets[3], daysOfWeek: sets[4],
		domRestricted: parts[2] != "*", dowRestricted: parts[4] != "*",
	}, nil
}

func parseCronField(raw string, f cronField) ([]bool, error) {
	set := make([]bool, f.max+1)
	for _, part := range strings.Split(raw, ",") {
		rng, stepText, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepText)
			if err != nil || n < 1 {
				return nil, InvalidScheduleError{Reason: fmt.Sprintf("Invalid step %q in %s.", part, f.name)}
			}
			step = n
		}
		var from, to int
		switch a, b, isRange := strings.Cut(rng, "-"); {
		case rng == "*":
			from, to = f.min, f.max
		case isRange && digits(a) && digits(b):
			from, _ = strconv.Atoi(a)
			to, _ = strconv.Atoi(b)
		case digits(rng):
			from, _ = strconv.Atoi(rng)
			to = from
			if hasStep {
				to = f.max
			}
		default:
			return nil, InvalidScheduleError{Reason: fmt.Sprintf("%q is not valid in %s.", part, f.name)}
		}
		if from < f.min || to > f.max || from > to {
			return nil, InvalidScheduleError{
				Reason: fmt.Sprintf("%s must be between %d and %d.", capitalize(f.name), f.min, f.max),
			}
		}
		for v := from; v <= to; v += step {
			set[v] = true
		}
	}
	return set, nil
}

func digits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == "" && len(s) <= 3
}

func capitalize(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

func (c Cron) dayMatches(day time.Time) bool {
	if !c.months[int(day.Month())] {
		return false
	}
	dom, dow := c.daysOfMonth[day.Day()], c.daysOfWeek[int(day.Weekday())]
	switch {
	case c.domRestricted && c.dowRestricted:
		return dom || dow
	case c.domRestricted:
		return dom
	case c.dowRestricted:
		return dow
	}
	return true
}

func count(set []bool) int {
	n := 0
	for _, on := range set {
		if on {
			n++
		}
	}
	return n
}

// RunsIn counts the Runs in `days` days starting at the UTC day of from (30 days ≈ a month).
func (c Cron) RunsIn(from time.Time, days int) int {
	start := from.UTC().Truncate(24 * time.Hour)
	perDay := count(c.minutes) * count(c.hours)
	runs := 0
	for i := range days {
		if c.dayMatches(start.AddDate(0, 0, i)) {
			runs += perDay
		}
	}
	return runs
}

// Next returns the next n Run times strictly after from (within a year).
func (c Cron) Next(from time.Time, n int) []time.Time {
	var out []time.Time
	start := from.UTC().Truncate(24 * time.Hour)
	for i := 0; i < 366 && len(out) < n; i++ {
		day := start.AddDate(0, 0, i)
		if !c.dayMatches(day) {
			continue
		}
		for h, onH := range c.hours {
			for m, onM := range c.minutes {
				if !onH || !onM {
					continue
				}
				t := day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
				if t.After(from) && len(out) < n {
					out = append(out, t)
				}
			}
		}
	}
	return out
}

// Normalize trims a Schedule's value (a CRON expression keeps single spaces between fields).
func (s Schedule) Normalize() Schedule {
	if s.Kind == ScheduleCron {
		s.Value = strings.Join(strings.Fields(s.Value), " ")
	} else {
		s.Value = strings.TrimSpace(s.Value)
	}
	return s
}

// IsPreset reports whether name is a preset.
func IsPreset(name string) bool { return slices.Contains(PresetOrder, name) }
