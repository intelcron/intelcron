package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// maxMessageLines is how many Observables a message lists; the rest is "And N more…" (ADR-0014).
const maxMessageLines = 20

// firstSeenLayout is how a message shows when an Observable was first seen, in UTC (a Channel has many readers, so
// no local time), e.g. "4 Dec 2026 10:42".
const firstSeenLayout = "2 Jan 2006 15:04"

// ObservableLink returns the address of an Observable's page on the Query's platform (its Connector package's
// ObservableURL), from its type, value and ref (ObservableRef.Ref); empty when there is none.
type ObservableLink func(observableType, value, ref string) string

// AlertMessage is the one message for the Alerts a rule fired for a Run (ADR-0014; layout in docs/alerts/*.md of
// the code repository): the Query's name, its TLP marking, Confidence and Connector, what happened, a table of the
// first Observables and a link to the Query. link may be nil (no platform links).
func AlertMessage(r AlertRule, f RunFacts, fired []Alert, publicURL string, link ObservableLink) Notification {
	n := Notification{
		Heading:  f.QueryName,
		Meta:     meta(f),
		TLP:      TLPLabel(f.TLP),
		Link:     publicURL + "/queries/" + f.QueryID + "/overview",
		LinkText: "View query",
	}
	switch r.Type {
	case NewHit:
		n.Title = "New hit on " + f.QueryName
		n.Text = fmt.Sprintf("🎯 New hit: **%d** observable(s) seen for the first time.", len(fired))
		n.Table, n.More = observableTable(f, fired, newHitColumns(link), func(o ObservableRef) []Cell {
			if link == nil {
				return nil
			}
			if u := link(o.Type, o.Value, o.Ref); u != "" {
				return []Cell{{Text: "View", Link: u}}
			}
			return []Cell{{Text: "—"}}
		})
	case VolumeChange:
		n.Title = "Volume change on " + f.QueryName
		n.Text = volumeText(fired)
	case Anomaly:
		n.Title = "Anomaly on " + f.QueryName
		n.Text = anomalyText(r, fired)
	case AssetHit:
		n.Title = "Asset hit on " + f.QueryName
		n.Text = fmt.Sprintf("🏢 Asset hit: **%d** observable(s) matched with known asset(s).", len(fired))
		n.Table, n.More = assetHitTable(f, fired)
	}
	return n
}

// meta is the line under a message's heading, e.g. "tlp:amber, confidence:low, shodan".
func meta(f RunFacts) string {
	var parts []string
	if f.TLP != "" {
		parts = append(parts, "tlp:"+strings.ReplaceAll(f.TLP, "-", "+"))
	}
	if f.Confidence != "" {
		parts = append(parts, "confidence:"+f.Confidence)
	}
	if f.Connector != "" {
		parts = append(parts, f.Connector)
	}
	return strings.Join(parts, ", ")
}

// typeLabel names an Observable type in a message, e.g. "IP" for ip.
func typeLabel(t string) string {
	if l, ok := observableTypeLabels[t]; ok {
		return l
	}
	return t
}

func newHitColumns(link ObservableLink) []string {
	cols := []string{"Type", "Value", "First seen (UTC)"}
	if link != nil {
		cols = append(cols, "Open in platform")
	}
	return cols
}

// observableTable lists the first maxMessageLines Observables of fired (type, value as code, first seen: the Run,
// which saw them first) with the cells extra adds, and how many more there are.
func observableTable(f RunFacts, fired []Alert, columns []string, extra func(ObservableRef) []Cell) (*Table, int) {
	t := &Table{Columns: columns}
	firstSeen := ""
	if !f.FinishedAt.IsZero() {
		firstSeen = f.FinishedAt.UTC().Format(firstSeenLayout)
	}
	shown := 0
	for _, a := range fired {
		if a.Observable == nil {
			continue
		}
		if shown == maxMessageLines {
			break
		}
		o := *a.Observable
		more := extra(o)
		row := make([]Cell, 0, 3+len(more))
		row = append(
			row,
			Cell{Text: typeLabel(o.Type)},
			Cell{Text: o.Value, Code: true},
			Cell{Text: firstSeen},
		)
		t.Rows = append(t.Rows, append(row, more...))
		shown++
	}
	return t, len(fired) - shown
}

// assetHitTable lists the first maxMessageLines Asset hits: type, value as code, when the Query first saw the
// Observable, the most specific Asset it matched and whose Asset that is.
func assetHitTable(f RunFacts, fired []Alert) (*Table, int) {
	t := &Table{Columns: []string{"Type", "Value", "First seen (UTC)", "Matched on", "Organization"}}
	shown := 0
	for _, a := range fired {
		if a.Observable == nil {
			continue
		}
		if shown == maxMessageLines {
			break
		}
		o := *a.Observable
		seen := o.FirstSeen
		if seen.IsZero() {
			seen = f.FinishedAt
		}
		first := ""
		if !seen.IsZero() {
			first = seen.UTC().Format(firstSeenLayout)
		}
		matched, org := "—", "—"
		if a.Details.AssetValue != "" {
			matched, org = assetLabel(a.Details.AssetType, a.Details.AssetValue), a.Details.AssetOrganization
		}
		t.Rows = append(t.Rows, []Cell{
			{Text: typeLabel(o.Type)},
			{Text: o.Value, Code: true},
			{Text: first},
			{Text: matched},
			{Text: org},
		})
		shown++
	}
	return t, len(fired) - shown
}

func volumeText(fired []Alert) string {
	if len(fired) == 0 || !fired[0].Details.hasCounts() {
		return "📈 Volume change: the Result count changed since the previous run."
	}
	d := fired[0].Details
	icon, verb := "📈", "rose"
	if *d.Current < *d.Previous {
		icon, verb = "📉", "dropped"
	}
	change := ""
	if d.ChangePct != nil {
		change = fmt.Sprintf(" (%+d%%)", *d.ChangePct)
	}
	return fmt.Sprintf(
		"%s Volume change: Results %s from **%d** to **%d**%s since the previous run.",
		icon, verb, *d.Previous, *d.Current, change,
	)
}

func anomalyText(r AlertRule, fired []Alert) string {
	if len(fired) == 0 || !fired[0].Details.hasRange() {
		return "🔎 Anomaly detected: the Result count is outside of its normal range."
	}
	d := fired[0].Details
	return fmt.Sprintf(
		"🔎 Anomaly detected: Result count (**%d**) is outside of the normal range of **%s-%s** "+
			"(based on prev. %d runs, %s sensitivity).",
		*d.Current,
		strconv.FormatFloat(*d.Low, 'f', -1, 64),
		strconv.FormatFloat(*d.High, 'f', -1, 64),
		AnomalyRuns,
		r.Sensitivity,
	)
}
