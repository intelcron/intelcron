package domain

import (
	"cmp"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

// The Observable types an Asset can match (docs/PRODUCT.md: Asset): open port/service, ASN and hash never match.
const (
	ObservableIP     = "ip"
	ObservableDomain = "domain"
	ObservableURL    = "url"
)

// MatchableTypes are the Observable types an Asset can match.
var MatchableTypes = []string{ObservableIP, ObservableDomain, ObservableURL}

// TrackedMatchableTypes are the MatchableTypes among a Query's Tracked Observable types: only those match an Asset
// (docs/PRODUCT.md: Asset, ADR-0021).
func TrackedMatchableTypes(tracked []string) []string {
	var out []string
	for _, t := range MatchableTypes {
		if slices.Contains(tracked, t) {
			out = append(out, t)
		}
	}
	return out
}

// AssetMatch is one Observable (type, value) that matches one Asset: a row of asset_matches (ADR-0021).
type AssetMatch struct {
	Type, Value, AssetID string
}

// Matcher matches Observables against one generation of an Organization's Assets (ADR-0021). It is read-only once
// built, so one Matcher serves concurrent lookups.
type Matcher struct {
	ips     map[netip.Addr][]string
	domains map[string][]string
	ranges  rangeIndex
}

// NewMatcher builds a Matcher from Assets as CheckAsset leaves them: Start and End set for an IP or IP range, the
// canonical value for a domain.
func NewMatcher(assets []Asset) *Matcher {
	m := &Matcher{ips: map[netip.Addr][]string{}, domains: map[string][]string{}}
	var ranges []ipRange
	for _, a := range assets {
		switch a.Type {
		case AssetIP:
			ip := a.Start.Unmap()
			m.ips[ip] = append(m.ips[ip], a.ID)
		case AssetIPRange:
			ranges = append(ranges, ipRange{start: a.Start.Unmap(), end: a.End.Unmap(), id: a.ID})
		case AssetDomain:
			d := normalizeHost(a.Value)
			m.domains[d] = append(m.domains[d], a.ID)
		}
	}
	m.ranges = newRangeIndex(ranges)
	return m
}

// Match returns the ids of every Asset the Observable matches, sorted: for an IP Observable the IP and IP range
// Assets that cover it, for a domain Observable the domain Asset of that name, for a URL the Assets its host matches
// (an IP host as an IP, a name as a domain). Other types match nothing.
func (m *Matcher) Match(observableType, value string) []string {
	switch observableType {
	case ObservableIP:
		ip, err := netip.ParseAddr(strings.TrimSpace(value))
		if err != nil {
			return nil
		}
		return m.matchIP(ip)
	case ObservableDomain:
		return sorted(m.domains[normalizeHost(value)])
	case ObservableURL:
		return m.matchHost(urlHost(value))
	default:
		return nil
	}
}

// Matches reports whether the Observable matches the Asset with this id.
func (m *Matcher) Matches(observableType, value, assetID string) bool {
	return slices.Contains(m.Match(observableType, value), assetID)
}

// matchHost matches a host: an IP against the IP and IP range Assets, a name against the domain Assets.
func (m *Matcher) matchHost(host string) []string {
	host = normalizeHost(host)
	if host == "" {
		return nil
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return sorted(m.domains[host])
	}
	return m.matchIP(ip)
}

// matchIP matches an IP against the IP and IP range Assets; an address with a zone matches nothing.
func (m *Matcher) matchIP(ip netip.Addr) []string {
	if ip.Zone() != "" {
		return nil
	}
	ip = ip.Unmap()
	return sorted(m.ranges.appendCovering(slices.Clone(m.ips[ip]), ip))
}

// urlHost is a URL's host (an IPv6 address without its brackets); "" when it has none.
func urlHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// normalizeHost writes a host as a domain Asset stores it: lower case, without a trailing dot.
func normalizeHost(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}

func sorted(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}

// ipRange is one IP range Asset.
type ipRange struct {
	start, end netip.Addr
	id         string
}

// rangeIndex finds the ranges that cover an IP: the ranges sorted by start, each with the largest end among itself
// and the ranges before it. A lookup finds the last range that starts at or before the IP by binary search, then
// walks back while that running maximum still reaches the IP, so it returns every covering range, nested or
// overlapping. IPv4 sorts before IPv6 (netip.Addr.Compare), so both families share one index: an IPv6 address is
// above every IPv4 end, and an IPv4 address below every IPv6 start.
type rangeIndex struct {
	ranges []ipRange
	maxEnd []netip.Addr
}

func newRangeIndex(ranges []ipRange) rangeIndex {
	slices.SortFunc(ranges, func(a, b ipRange) int {
		return cmp.Or(a.start.Compare(b.start), a.end.Compare(b.end), cmp.Compare(a.id, b.id))
	})
	x := rangeIndex{ranges: ranges, maxEnd: make([]netip.Addr, len(ranges))}
	for i, r := range ranges {
		x.maxEnd[i] = r.end
		if i > 0 && x.maxEnd[i-1].Compare(r.end) > 0 {
			x.maxEnd[i] = x.maxEnd[i-1]
		}
	}
	return x
}

// appendCovering appends the ids of the ranges that cover ip.
func (x rangeIndex) appendCovering(ids []string, ip netip.Addr) []string {
	// n is the first range that starts after ip.
	n, _ := slices.BinarySearchFunc(x.ranges, ip, func(r ipRange, ip netip.Addr) int {
		if r.start.Compare(ip) <= 0 {
			return -1
		}
		return 1
	})
	for i := n - 1; i >= 0 && !x.maxEnd[i].Less(ip); i-- {
		if r := x.ranges[i]; !r.end.Less(ip) {
			ids = append(ids, r.id)
		}
	}
	return ids
}

// MatchAll returns the matches of the Observables (their Type and Value).
func MatchAll(m *Matcher, observables []ObservableRef) []AssetMatch {
	var out []AssetMatch
	for _, o := range observables {
		for _, id := range m.Match(o.Type, o.Value) {
			out = append(out, AssetMatch{Type: o.Type, Value: o.Value, AssetID: id})
		}
	}
	return out
}

// MatchChanges compares the matches a rescan found with the stored ones (ADR-0021): add are the found matches that
// are not stored yet, remove the stored ones m no longer returns. A stored match whose Observable the rescan did not
// see (the extract step added it meanwhile) stays as long as m still returns it.
func MatchChanges(m *Matcher, found, stored []AssetMatch) (add, remove []AssetMatch) {
	have := make(map[AssetMatch]struct{}, len(stored))
	for _, s := range stored {
		have[s] = struct{}{}
	}
	added := map[AssetMatch]struct{}{}
	for _, f := range found {
		if _, ok := have[f]; ok {
			continue
		}
		if _, ok := added[f]; !ok {
			added[f] = struct{}{}
			add = append(add, f)
		}
	}
	for s := range have {
		if !m.Matches(s.Type, s.Value, s.AssetID) {
			remove = append(remove, s)
		}
	}
	SortMatches(add)
	SortMatches(remove)
	return add, remove
}

// SortMatches sorts matches by type, value and Asset id.
func SortMatches(ms []AssetMatch) {
	slices.SortFunc(ms, func(a, b AssetMatch) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.Value, b.Value), cmp.Compare(a.AssetID, b.AssetID))
	})
}
