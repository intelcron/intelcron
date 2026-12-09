// Package domain holds the monitoring context's rules (standard library only): Queries, Schedules and
// Folders (ADR-0007, docs/PRODUCT.md).
package domain

import (
	"crypto/sha256"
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
// Each is spread over its whole interval with H (ADR-0018), so Queries on the same preset do not all run at once.
var Presets = map[string]string{
	"every-30-minutes": "H/30 * * * *",
	"hourly":           "H * * * *",
	"every-2-hours":    "H H/2 * * *",
	"every-4-hours":    "H H/4 * * *",
	"every-6-hours":    "H H/6 * * *",
	"every-8-hours":    "H H/8 * * *",
	"every-12-hours":   "H H/12 * * *",
	"daily":            "H H * * *",
	"weekly":           "H H * * H",
}

// PresetOrder lists the presets from most to least frequent.
var PresetOrder = []string{
	"every-30-minutes", "hourly", "every-2-hours", "every-4-hours", "every-6-hours", "every-8-hours",
	"every-12-hours", "daily", "weekly",
}

// Schedule is how often a Query runs: a preset name or a 5-field CRON expression in UTC. An H in a field stands for
// one value that IntelCron picks per Query from its id (ADR-0018), so Queries with the same Schedule run at different
// times.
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

// cronField is one field of a CRON expression; hMin and hMax bound what a plain H picks (days of the month 1–28,
// so a Query runs every month; days of the week 0–6, as 7 is Sunday again).
type cronField struct {
	name       string
	min, max   int
	hMin, hMax int
}

var cronFields = [5]cronField{
	{"minute", 0, 59, 0, 59},
	{"hour", 0, 23, 0, 23},
	{"day of month", 1, 31, 1, 28},
	{"month", 1, 12, 1, 12},
	{"day of week", 0, 7, 0, 6},
}

// expression returns the CRON expression the Schedule runs on.
func (s Schedule) expression() (string, error) {
	switch s.Kind {
	case SchedulePreset:
		expr, ok := Presets[s.Value]
		if !ok {
			return "", InvalidScheduleError{Reason: fmt.Sprintf("%q is not a preset Schedule.", s.Value)}
		}
		return expr, nil
	case ScheduleCron:
		return s.Value, nil
	default:
		return "", InvalidScheduleError{Reason: "Choose a preset or a custom CRON Schedule."}
	}
}

// Check reports whether the Schedule is valid. Errors: InvalidScheduleError.
func (s Schedule) Check() error {
	_, err := s.Cron("")
	return err
}

// Spread reports whether the Schedule has an H, so its times depend on the Query (all presets do).
func (s Schedule) Spread() bool {
	expr, err := s.expression()
	return err == nil && strings.Contains(expr, "H")
}

// Cron returns the CRON the Schedule runs on for the Query with id queryID, which every H is picked from. An empty
// queryID picks the first value, for checks and previews of a Query that is not saved yet: its Runs per month are
// the same, except for an H/n step that does not divide its field, where they may differ by one per period.
func (s Schedule) Cron(queryID string) (Cron, error) {
	expr, err := s.expression()
	if err != nil {
		return Cron{}, err
	}
	return ParseCron(expr, queryID)
}

// ParseCron parses a 5-field CRON expression: `*`, numbers, ranges `a-b`, lists `a,b` and steps `*/n` or
// `a-b/n`, and H for a value picked from seed (the Query id): `H` (one value in the field), `H/n` (every n,
// starting at a picked offset below n), `H(a-b)` and `H(a-b)/n` (the same within a-b). Day of week 0–7 (0 and 7
// are Sunday). Same rules as the Create Query page (frontend mock/cron.ts).
func ParseCron(expression, seed string) (Cron, error) {
	parts := strings.Fields(expression)
	if len(parts) != 5 {
		return Cron{}, InvalidScheduleError{Reason: fmt.Sprintf(
			"A CRON expression has 5 fields (minute hour day-of-month month day-of-week); this one has %d.",
			len(parts),
		)}
	}
	sets := make([][]bool, 5)
	for i, raw := range parts {
		set, err := parseCronField(raw, cronFields[i], pick(seed, i))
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

// pick returns a number derived from seed for CRON field i: the same for the same Query and field, spread evenly
// over Queries, also over ids that differ in a few characters (SHA-256; FNV clustered them). An empty seed picks 0.
func pick(seed string, i int) int {
	if seed == "" {
		return 0
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s/%d", seed, i))
	// 3 bytes: 0 to 16,777,215, an int on every platform, so the modulo below needs no conversion.
	return int(sum[0])<<16 | int(sum[1])<<8 | int(sum[2])
}

func parseCronField(raw string, f cronField, hash int) ([]bool, error) {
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
		if strings.HasPrefix(rng, "H") {
			from, to, err := parseH(rng, part, f, step, hasStep, hash)
			if err != nil {
				return nil, err
			}
			for v := from; v <= to; v += step {
				set[v] = true
			}
			continue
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

// parseH returns the values from–to (with the step) that an H part of field f stands for: H, H(a-b), and with a
// step H/n or H(a-b)/n, which start at an offset below n.
func parseH(rng, part string, f cronField, step int, hasStep bool, hash int) (from, to int, err error) {
	lo, hi := f.hMin, f.hMax
	if rng != "H" {
		inner, ok := strings.CutPrefix(rng, "H(")
		inner, closed := strings.CutSuffix(inner, ")")
		a, b, isRange := strings.Cut(inner, "-")
		if !ok || !closed || !isRange || !digits(a) || !digits(b) {
			return 0, 0, InvalidScheduleError{Reason: fmt.Sprintf(
				"%q is not valid in %s: use H, H/n, H(a-b) or H(a-b)/n.", part, f.name,
			)}
		}
		lo, _ = strconv.Atoi(a)
		hi, _ = strconv.Atoi(b)
		if lo < f.min || hi > f.max || lo > hi {
			return 0, 0, InvalidScheduleError{
				Reason: fmt.Sprintf("%s must be between %d and %d.", capitalize(f.name), f.min, f.max),
			}
		}
	}
	size := hi - lo + 1
	if !hasStep {
		v := lo + hash%size
		return v, v, nil
	}
	if step > size {
		return 0, 0, InvalidScheduleError{Reason: fmt.Sprintf(
			"The step in %q is larger than %s allows (at most %d).", part, f.name, size,
		)}
	}
	return lo + hash%step, hi, nil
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
