package domain

import (
	"math"
	"slices"
	"time"
)

// AnomalyRuns is how many earlier complete Runs Anomaly needs before it fires (docs/PRODUCT.md: the previous 14 Runs).
const AnomalyRuns = 14

// Anomaly range: median ± k × the scaled median absolute deviation of the previous Runs, at least ±5% of the median
// and ±1 Result, so steady or tiny counts do not fire on noise (decided 2026-12-02).
const (
	madScale     = 1.4826
	minRangePct  = 0.05
	minRangeSize = 1.0
)

// anomalyK is k per sensitivity: a higher sensitivity means a narrower range.
var anomalyK = map[string]float64{"low": 4, "medium": 3, "high": 2}

// Applies reports whether a rule is evaluated for a Run that finished at finishedAt: it is on, it existed before
// the Run finished (rules never look back), and its type can be evaluated (Asset hit waits for Assets).
func (r AlertRule) Applies(finishedAt time.Time) bool {
	return r.Enabled && r.CreatedAt.Before(finishedAt) && r.Type != AssetHit
}

// FiresOnTypes are the Observable types a New hit rule fires on: its own narrowing within the Query's Tracked
// Observable types, else all tracked types.
func (r AlertRule) FiresOnTypes(tracked []string) []string {
	if len(r.NewHitTypes) == 0 {
		return slices.Clone(tracked)
	}
	types := make([]string, 0, len(r.NewHitTypes))
	for _, t := range r.NewHitTypes {
		if slices.Contains(tracked, t) {
			types = append(types, t)
		}
	}
	return types
}

// VolumeChanged reports whether the Result count moved by more than the rule's threshold vs the previous complete
// Run, in its direction, with the details to show. A rise from 0 counts as an unlimited percentage.
func VolumeChanged(v Volume, previous, current int) (bool, AlertDetails) {
	details := AlertDetails{Previous: &previous, Current: &current}
	diff := current - previous
	if previous > 0 {
		pct := int(math.Round(float64(diff) * 100 / float64(previous)))
		details.ChangePct = &pct
	}
	rising, dropping := diff > 0, diff < 0
	wantsRise := v.Direction == "increase" && rising
	wantsDrop := v.Direction == "decrease" && dropping
	wanted := v.Direction == "either" || wantsRise || wantsDrop
	if !wanted || diff == 0 {
		return false, details
	}
	size := float64(abs(diff))
	if v.Unit == "pct" {
		if previous == 0 {
			return rising, details
		}
		size = size * 100 / float64(previous)
	}
	return size > float64(v.Threshold), details
}

// AnomalyRange is the normal range of the Result count after the given earlier Runs (newest first), and whether
// there are enough of them yet.
func AnomalyRange(sensitivity string, previous []int) (low, high float64, ready bool) {
	if len(previous) < AnomalyRuns {
		return 0, 0, false
	}
	k, ok := anomalyK[sensitivity]
	if !ok {
		k = anomalyK["medium"]
	}
	counts := make([]float64, AnomalyRuns)
	for i, c := range previous[:AnomalyRuns] {
		counts[i] = float64(c)
	}
	med := median(counts)
	deviations := make([]float64, len(counts))
	for i, c := range counts {
		deviations[i] = math.Abs(c - med)
	}
	width := max(k*madScale*median(deviations), minRangePct*med, minRangeSize)
	return math.Max(0, med-width), med + width, true
}

// Anomalous reports whether current falls outside the normal range, with the details to show.
func Anomalous(sensitivity string, previous []int, current int) (bool, AlertDetails) {
	low, high, ready := AnomalyRange(sensitivity, previous)
	if !ready {
		return false, AlertDetails{}
	}
	lo, hi := math.Round(low*10)/10, math.Round(high*10)/10
	details := AlertDetails{Current: &current, Low: &lo, High: &hi}
	outside := float64(current) < low || float64(current) > high
	return outside, details
}

func median(values []float64) float64 {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
