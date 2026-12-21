package domain

import (
	"slices"
	"testing"
	"time"
)

func TestVolumeChanged(t *testing.T) {
	for _, c := range []struct {
		name              string
		v                 Volume
		previous, current int
		want              bool
	}{
		{"rise above 50%", Volume{Direction: "increase", Unit: "pct", Threshold: 50}, 100, 151, true},
		{
			"rise of exactly 50% is not more than",
			Volume{Direction: "increase", Unit: "pct", Threshold: 50}, 100, 150, false,
		},
		{"a drop is not a rise", Volume{Direction: "increase", Unit: "pct", Threshold: 10}, 100, 10, false},
		{"drop above 30%", Volume{Direction: "decrease", Unit: "pct", Threshold: 30}, 100, 60, true},
		{"either way, by count", Volume{Direction: "either", Unit: "count", Threshold: 20}, 100, 79, true},
		{"either way, small", Volume{Direction: "either", Unit: "count", Threshold: 20}, 100, 115, false},
		{"rise from 0 is unlimited", Volume{Direction: "increase", Unit: "pct", Threshold: 500}, 0, 1, true},
		{"no change", Volume{Direction: "either", Unit: "count", Threshold: 1}, 7, 7, false},
	} {
		got, details := VolumeChanged(c.v, c.previous, c.current)
		if got != c.want || *details.Previous != c.previous || *details.Current != c.current {
			t.Errorf("%s: %v %+v, want %v", c.name, got, details, c.want)
		}
	}
	_, d := VolumeChanged(Volume{Direction: "either", Unit: "pct", Threshold: 1}, 120, 250)
	if d.ChangePct == nil || *d.ChangePct != 108 {
		t.Errorf("change in percent: %+v", d)
	}
	if _, d := VolumeChanged(Volume{Direction: "either", Unit: "pct", Threshold: 1}, 0, 5); d.ChangePct != nil {
		t.Errorf("no percentage from 0: %+v", d)
	}
}

func TestAnomaly(t *testing.T) {
	steady := []int{100, 102, 98, 101, 99, 100, 103, 97, 100, 101, 99, 100, 102, 98}
	if _, _, ready := AnomalyRange("medium", steady[:13]); ready {
		t.Error("13 earlier Runs: still learning")
	}
	if fires, _ := Anomalous("high", steady[:13], 10_000); fires {
		t.Error("never fires while learning")
	}
	low, high, ready := AnomalyRange("medium", steady)
	// median 100, MAD 1 → 3 × 1.4826 = 4.45, but at least 5% of 100: ±5.
	if !ready || low != 95 || high != 105 {
		t.Errorf("medium range: %v–%v %v", low, high, ready)
	}
	if fires, d := Anomalous("medium", steady, 106); !fires || *d.Low != 95 || *d.High != 105 || *d.Current != 106 {
		t.Errorf("above the range: %v %+v", fires, d)
	}
	if fires, _ := Anomalous("medium", steady, 96); fires {
		t.Error("inside the range")
	}

	noisy := []int{100, 140, 60, 120, 80, 100, 130, 70, 110, 90, 100, 150, 50, 100}
	lowL, highL, _ := AnomalyRange("low", noisy)
	lowH, highH, _ := AnomalyRange("high", noisy)
	if !(lowL < lowH && highL > highH) {
		t.Errorf("low sensitivity has the wider range: low %v–%v, high %v–%v", lowL, highL, lowH, highH)
	}

	zeros := make([]int, AnomalyRuns)
	if low, high, _ := AnomalyRange("high", zeros); low != 0 || high != 1 {
		t.Errorf("all zero: at least ±1 Result: %v–%v", low, high)
	}
	if fires, _ := Anomalous("high", zeros, 1); fires {
		t.Error("1 Result after only zeros is within ±1")
	}
	if fires, _ := Anomalous("high", zeros, 2); !fires {
		t.Error("2 Results after only zeros fires")
	}
}

func TestRuleApplies(t *testing.T) {
	finished := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	rule := AlertRule{Type: NewHit, Enabled: true, CreatedAt: finished.Add(-time.Hour)}
	if !rule.Applies(finished) {
		t.Error("an older rule that is on applies")
	}
	if !(AlertRule{Type: AssetHit, Enabled: true, CreatedAt: finished.Add(-time.Hour)}).Applies(finished) {
		t.Error("an Asset hit rule applies")
	}
	for name, r := range map[string]AlertRule{
		"off":   {Type: NewHit, Enabled: false, CreatedAt: finished.Add(-time.Hour)},
		"newer": {Type: NewHit, Enabled: true, CreatedAt: finished.Add(time.Minute)},
	} {
		if r.Applies(finished) {
			t.Errorf("%s: should not apply", name)
		}
	}
	tracked := []string{"ip", "port"}
	if got := (AlertRule{}).FiresOnTypes(tracked); !slices.Equal(got, tracked) {
		t.Errorf("no narrowing: %v", got)
	}
	got := (AlertRule{NewHitTypes: []string{"port", "url"}}).FiresOnTypes(tracked)
	if !slices.Equal(got, []string{"port"}) {
		t.Errorf("narrowed, never widened: %v", got)
	}
}

func TestAlertMessage(t *testing.T) {
	at := time.Date(2026, 12, 4, 10, 42, 30, 0, time.UTC)
	f := RunFacts{
		QueryID:    "q1",
		QueryName:  "S7 (NL)",
		TLP:        "amber-strict",
		Confidence: "low",
		Connector:  "shodan",
		FinishedAt: at,
	}
	var fired []Alert
	for i := range 23 {
		fired = append(fired, Alert{Observable: &ObservableRef{Type: "ip", Value: "192.0.2." + string(rune('a'+i))}})
	}
	fired[0].Observable.Ref = "scan-1"
	fired[1].Observable.Type = "asn" // a type the platform has no page for
	link := func(typ, value, ref string) string {
		if typ != "ip" {
			return ""
		}
		return "https://platform.example/" + typ + "/" + value + "?scan=" + ref
	}
	n := AlertMessage(AlertRule{Type: NewHit}, f, fired, "https://intelcron.example.org", link)
	if n.Title != "New hit on S7 (NL)" || n.Heading != "S7 (NL)" ||
		n.Meta != "tlp:amber+strict, confidence:low, shodan" || n.TLP != "TLP:AMBER+STRICT" ||
		n.Text != "🎯 New hit: **23** observable(s) seen for the first time." ||
		n.Table == nil || len(n.Table.Rows) != 20 || n.More != 3 ||
		n.Link != "https://intelcron.example.org/queries/q1/overview" || n.LinkText != "View query" {
		t.Errorf("New hit: %+v", n)
	}
	wantRow := []Cell{
		{Text: "IP"}, {Text: "192.0.2.a", Code: true}, {Text: "4 Dec 2026 10:42"},
		{Text: "View", Link: "https://platform.example/ip/192.0.2.a?scan=scan-1"},
	}
	if !slices.Equal(n.Table.Columns, []string{"Type", "Value", "First seen (UTC)", "Open in platform"}) ||
		!slices.Equal(n.Table.Rows[0], wantRow) {
		t.Errorf("New hit table: %v %v", n.Table.Columns, n.Table.Rows[0])
	}
	if cell := n.Table.Rows[1][3]; cell != (Cell{Text: "—"}) {
		t.Errorf("no page on the platform: %+v", cell)
	}
	if noLinks := AlertMessage(AlertRule{Type: NewHit}, f, fired[:1], "", nil); len(noLinks.Table.Columns) != 3 ||
		len(noLinks.Table.Rows[0]) != 3 {
		t.Errorf("no platform links, no column: %+v", noLinks.Table)
	}
	asset := AlertMessage(AlertRule{Type: AssetHit}, f, fired[:2], "", link)
	if asset.Text != "🏢 Asset hit: **2** observable(s) matched with known asset(s)." ||
		!slices.Equal(
			asset.Table.Columns,
			[]string{"Type", "Value", "First seen (UTC)", "Matched on", "Organization"},
		) ||
		asset.Table.Rows[1][4].Text != "—" {
		t.Errorf("Asset hit: %+v", asset)
	}
	prev, cur, pct := 120, 250, 108
	vol := AlertMessage(
		AlertRule{Type: VolumeChange},
		f,
		[]Alert{{Details: AlertDetails{Previous: &prev, Current: &cur, ChangePct: &pct}}},
		"",
		nil,
	)
	if vol.Text != "📈 Volume change: Results rose from **120** to **250** (+108%) since the previous run." ||
		vol.Table != nil {
		t.Errorf("Volume change: %q", vol.Text)
	}
	down, downPct := 80, -33
	drop := AlertMessage(
		AlertRule{Type: VolumeChange},
		f,
		[]Alert{{Details: AlertDetails{Previous: &prev, Current: &down, ChangePct: &downPct}}},
		"",
		nil,
	)
	if drop.Text != "📉 Volume change: Results dropped from **120** to **80** (-33%) since the previous run." {
		t.Errorf("Volume drop: %q", drop.Text)
	}
	low, high, now := 95.0, 105.5, 40
	an := AlertMessage(
		AlertRule{Type: Anomaly, Sensitivity: "medium"},
		f,
		[]Alert{{Details: AlertDetails{Current: &now, Low: &low, High: &high}}},
		"",
		nil,
	)
	const want = "🔎 Anomaly detected: Result count (**40**) is outside of the normal range of **95-105.5** " +
		"(based on prev. 14 runs, medium sensitivity)."
	if an.Text != want || an.Title != "Anomaly on S7 (NL)" {
		t.Errorf("Anomaly: %q", an.Text)
	}
	hit := Alert{Type: NewHit, Observable: &ObservableRef{Type: "ip", Value: "192.0.2.1"}}
	matched := hit
	matched.Type = AssetHit
	if hit.Summary() != "192.0.2.1 (IP) seen for the first time" ||
		matched.Summary() != "192.0.2.1 (IP) matched an Asset" {
		t.Errorf("summaries: %q %q", hit.Summary(), matched.Summary())
	}
	if TLPLabel("clear") != "TLP:CLEAR" || TLPLabel("") != "" {
		t.Error("TLP labels")
	}
}
