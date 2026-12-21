package domain

import (
	"net/netip"
	"slices"
	"testing"
	"time"
)

func TestAssetHits(t *testing.T) {
	ipAsset := func(id, v, org string) Asset {
		a := netip.MustParseAddr(v)
		return Asset{ID: id, Type: AssetIP, Value: v, Start: a, End: a, Organization: org}
	}
	rangeAsset := func(id, start, end, org string) Asset {
		return Asset{ID: id, Type: AssetIPRange, Value: start + "-" + end, Organization: org,
			Start: netip.MustParseAddr(start), End: netip.MustParseAddr(end)}
	}
	assets := []Asset{
		rangeAsset("wide", "192.0.0.0", "192.0.255.255", "Acme"),
		rangeAsset("narrow", "192.0.2.0", "192.0.2.255", "Acme NL"),
		ipAsset("one", "192.0.2.10", "Acme DC"),
		{ID: "dom", Type: AssetDomain, Value: "acme.example", Organization: "Acme Web"},
	}
	base := Alert{OrgID: "org", QueryID: "q", RuleID: "r", RunID: "run", Type: AssetHit}
	first := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	seen := []ObservableRef{
		{Type: "ip", Value: "192.0.2.10", FirstSeen: first},  // IP, narrow range and wide range: the IP
		{Type: "ip", Value: "192.0.2.77"},                    // narrow and wide range: the narrow one
		{Type: "ip", Value: "192.0.9.1"},                     // only the wide range
		{Type: "url", Value: "https://ACME.example./login"},  // the domain, by the URL's host
		{Type: "domain", Value: "www.acme.example"},          // a subdomain is no match
		{Type: "ip", Value: "198.51.100.1"},                  // nothing
		{Type: "url", Value: "http://192.0.2.10:8080/admin"}, // the IP, by the URL's host
	}
	got := AssetHits(base, assets, seen)
	var summary []string
	for _, a := range got {
		if a.RuleID != "r" || a.Type != AssetHit || a.Observable == nil {
			t.Fatalf("alert without its rule or Observable: %+v", a)
		}
		summary = append(summary, a.Observable.Value+" → "+a.Details.AssetValue+" ("+a.Details.AssetOrganization+")")
	}
	want := []string{
		"192.0.2.10 → 192.0.2.10 (Acme DC)",
		"192.0.2.77 → 192.0.2.0-192.0.2.255 (Acme NL)",
		"192.0.9.1 → 192.0.0.0-192.0.255.255 (Acme)",
		"https://ACME.example./login → acme.example (Acme Web)",
		"http://192.0.2.10:8080/admin → 192.0.2.10 (Acme DC)",
	}
	if !slices.Equal(summary, want) {
		t.Errorf("hits:\n%v\nwant\n%v", summary, want)
	}
	if !got[0].Observable.FirstSeen.Equal(first) {
		t.Errorf("first seen kept: %v", got[0].Observable.FirstSeen)
	}
	if AssetHits(base, nil, seen) != nil {
		t.Error("no Assets, no hits")
	}

	// IPv6: a /64 is narrower than a /48.
	wide6 := rangeAsset("w6", "2001:db8::", "2001:db8:0:ffff:ffff:ffff:ffff:ffff", "Acme")
	narrow6 := rangeAsset("n6", "2001:db8::", "2001:db8::ffff:ffff:ffff:ffff", "Acme NL")
	if CompareSpecificity(narrow6, wide6) >= 0 || CompareSpecificity(wide6, narrow6) <= 0 {
		t.Error("the narrower IPv6 range is the more specific")
	}
}

func TestAssetHitMessage(t *testing.T) {
	f := RunFacts{QueryID: "q1", QueryName: "S7 (NL)", FinishedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	first := time.Date(2026, 11, 4, 10, 42, 0, 0, time.UTC)
	fired := []Alert{
		{
			Type:       AssetHit,
			Observable: &ObservableRef{Type: "ip", Value: "192.0.2.77", FirstSeen: first},
			Details: AlertDetails{
				AssetType:         "ip-range",
				AssetValue:        "192.0.2.0-192.0.2.255",
				AssetOrganization: "Acme",
			},
		},
		{Type: AssetHit, Observable: &ObservableRef{Type: "domain", Value: "acme.example"},
			Details: AlertDetails{AssetType: "domain", AssetValue: "acme.example", AssetOrganization: "Acme Web"}},
	}
	n := AlertMessage(AlertRule{Type: AssetHit}, f, fired, "https://x", nil)
	row := func(i int) []string {
		var out []string
		for _, c := range n.Table.Rows[i] {
			out = append(out, c.Text)
		}
		return out
	}
	if n.Title != "Asset hit on S7 (NL)" ||
		!slices.Equal(row(0), []string{"IP", "192.0.2.77", "4 Nov 2026 10:42", "192.0.2.0 - 192.0.2.255", "Acme"}) ||
		!slices.Equal(row(1), []string{"Domain", "acme.example", "2 Dec 2026 10:00", "acme.example", "Acme Web"}) ||
		!n.Table.Rows[0][1].Code {
		t.Errorf("Asset hit message: %q %v %v", n.Title, row(0), row(1))
	}
	if got := fired[0].Summary(); got != "192.0.2.77 (IP) matched 192.0.2.0 - 192.0.2.255 of Acme" {
		t.Errorf("summary: %q", got)
	}
}
