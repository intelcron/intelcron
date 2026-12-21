package domain

import (
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"
)

// checked returns the Assets as CheckAsset leaves them, with ids a1, a2, … in order.
func checked(t *testing.T, assets ...Asset) []Asset {
	t.Helper()
	out := make([]Asset, len(assets))
	for i, a := range assets {
		a.Organization = "Acme"
		c, err := CheckAsset(a)
		if err != nil {
			t.Fatalf("asset %v: %v", a, err)
		}
		c.ID = fmt.Sprintf("a%d", i+1)
		out[i] = c
	}
	return out
}

func TestMatcher(t *testing.T) {
	m := NewMatcher(checked(t,
		Asset{Type: AssetIP, Value: "192.0.2.10"},                     // a1
		Asset{Type: AssetIPRange, Value: "192.0.2.0-192.0.2.255"},     // a2
		Asset{Type: AssetIPRange, Value: "192.0.0.0-192.0.255.255"},   // a3: covers a2
		Asset{Type: AssetIPRange, Value: "192.0.2.100-192.0.3.10"},    // a4: overlaps a2's end
		Asset{Type: AssetDomain, Value: "Mail.Acme.example."},         // a5
		Asset{Type: AssetIP, Value: "2001:db8::1"},                    // a6
		Asset{Type: AssetIPRange, Value: "2001:db8::-2001:db8::ffff"}, // a7
		Asset{Type: AssetIPRange, Value: "10.0.0.0-10.0.0.255"},       // a8
		Asset{Type: AssetDomain, Value: "acme.example"},               // a9
		Asset{Type: AssetIPRange, Value: "0.0.0.0-0.0.0.10"},          // a10: an IPv4 range below everything
		Asset{Type: AssetIPRange, Value: "::-::ffff"},                 // a11: IPv6, not IPv4-mapped
		Asset{Type: AssetIPRange, Value: "198.51.100.7-198.51.100.7"}, // a12: a range of one address
	))
	cases := []struct {
		typ, value string
		want       []string
	}{
		{"ip", "192.0.2.10", []string{"a1", "a2", "a3"}},
		{"ip", "192.0.2.150", []string{"a2", "a3", "a4"}},
		{"ip", "192.0.3.5", []string{"a3", "a4"}},
		{"ip", "192.0.3.11", []string{"a3"}},
		{"ip", "192.1.0.0", nil},
		{"ip", "192.0.1.255", []string{"a3"}},
		{"ip", "10.0.0.0", []string{"a8"}},
		{"ip", "10.0.0.255", []string{"a8"}},
		{"ip", "10.0.1.0", nil},
		{"ip", "0.0.0.5", []string{"a10"}},
		{"ip", "198.51.100.7", []string{"a12"}},
		{"ip", "198.51.100.8", nil},
		{"ip", "::ffff:192.0.2.10", []string{"a1", "a2", "a3"}}, // IPv4-mapped is the IPv4 address
		{"ip", "2001:db8::1", []string{"a6", "a7"}},
		{"ip", "2001:DB8::abcd", []string{"a7"}},
		{"ip", "2001:db8::1:0", nil},
		{"ip", "::5", []string{"a11"}},
		{"ip", "fe80::1%eth0", nil},
		{"ip", "not an ip", nil},
		{"domain", "mail.acme.example", []string{"a5"}},
		{"domain", "MAIL.ACME.EXAMPLE.", []string{"a5"}},
		{"domain", "acme.example", []string{"a9"}},
		{"domain", "www.acme.example", nil}, // exact: a subdomain is its own Asset
		{"domain", "192.0.2.10", nil},
		{"url", "https://Mail.Acme.Example./login?x=1", []string{"a5"}},
		{"url", "http://192.0.2.10:8080/", []string{"a1", "a2", "a3"}},
		{"url", "http://[2001:db8::1]/admin", []string{"a6", "a7"}},
		{"url", "https://www.acme.example/", nil},
		{"url", "::not a url", nil},
		{"port", "443/tcp", nil},
		{"asn", "AS64500", nil},
		{"hash", "abc", nil},
	}
	for _, c := range cases {
		if got := m.Match(c.typ, c.value); !slices.Equal(got, c.want) {
			t.Errorf("Match(%s, %s) = %v, want %v", c.typ, c.value, got, c.want)
		}
	}
	if !m.Matches("ip", "192.0.2.10", "a3") || m.Matches("ip", "192.0.2.10", "a4") {
		t.Error("Matches disagrees with Match")
	}
	if got := NewMatcher(nil).Match("ip", "192.0.2.1"); got != nil {
		t.Errorf("no Assets: %v", got)
	}
}

// TestMatcherRanges compares range lookups with a linear scan over random, nested and overlapping ranges.
func TestMatcherRanges(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404: test data, not secrets
	addr := func(n uint32) netip.Addr {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], 10<<24|n)
		return netip.AddrFrom4(b)
	}
	var assets []Asset
	for i := range 300 {
		a, b := rnd.Uint32N(4096), rnd.Uint32N(4096)
		if i%10 == 0 {
			b = a + rnd.Uint32N(2000) // some wide ranges
		}
		if b < a {
			a, b = b, a
		}
		assets = append(assets, Asset{
			ID: fmt.Sprintf("r%03d", i), Type: AssetIPRange, Start: addr(a), End: addr(min(b, 4095)),
		})
	}
	m := NewMatcher(assets)
	for n := range uint32(4200) {
		ip := addr(n)
		var want []string
		for _, a := range assets {
			if !ip.Less(a.Start) && !a.End.Less(ip) {
				want = append(want, a.ID)
			}
		}
		slices.Sort(want)
		if got := m.Match("ip", ip.String()); !slices.Equal(got, want) {
			t.Fatalf("Match(%s) = %v, want %v", ip, got, want)
		}
	}
}

func TestMatchChanges(t *testing.T) {
	m := NewMatcher(checked(t,
		Asset{Type: AssetIPRange, Value: "192.0.2.0-192.0.2.255"}, // a1
		Asset{Type: AssetDomain, Value: "acme.example"},           // a2
	))
	found := MatchAll(m, []ObservableRef{
		{Type: "ip", Value: "192.0.2.1"},
		{Type: "ip", Value: "192.0.2.1"}, // seen twice (the scan need not be distinct)
		{Type: "domain", Value: "acme.example"},
		{Type: "ip", Value: "198.51.100.1"},
	})
	stored := []AssetMatch{
		{Type: "domain", Value: "acme.example", AssetID: "a2"}, // stays
		{Type: "ip", Value: "198.51.100.1", AssetID: "a9"},     // the Asset is gone
		{Type: "ip", Value: "192.0.2.200", AssetID: "a1"},      // not in the scan, still matches: kept
		{Type: "url", Value: "http://other.example/", AssetID: "a2"},
	}
	add, remove := MatchChanges(m, found, stored)
	wantAdd := []AssetMatch{{Type: "ip", Value: "192.0.2.1", AssetID: "a1"}}
	wantRemove := []AssetMatch{
		{Type: "ip", Value: "198.51.100.1", AssetID: "a9"},
		{Type: "url", Value: "http://other.example/", AssetID: "a2"},
	}
	if !slices.Equal(add, wantAdd) || !slices.Equal(remove, wantRemove) {
		t.Errorf("MatchChanges: add %v remove %v, want %v and %v", add, remove, wantAdd, wantRemove)
	}
	if add, remove := MatchChanges(m, found, append(stored[:1:1], wantAdd...)); len(add)+len(remove) != 0 {
		t.Errorf("nothing changed: add %v remove %v", add, remove)
	}
}
