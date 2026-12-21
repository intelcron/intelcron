package domain

import (
	"cmp"
	"encoding/binary"
	"slices"
	"strings"
)

// AssetHits returns the Asset hit Alerts for the Observables a Run saw (docs/PRODUCT.md: Alert rule, Asset hit): one
// per IP, domain or URL Observable that matches one of the Assets, with the most specific matching Asset in its
// details. The Assets are those that may cause Asset hit Alerts for the Run: not silenced, and with a value set before
// the Run started (the caller picks them). base holds the Alert's Organization, Query, rule, Run and type.
func AssetHits(base Alert, assets []Asset, seen []ObservableRef) []Alert {
	if len(assets) == 0 {
		return nil
	}
	m := NewMatcher(assets)
	byID := make(map[string]Asset, len(assets))
	for _, a := range assets {
		byID[a.ID] = a
	}
	var out []Alert
	for _, o := range seen {
		ids := m.Match(o.Type, o.Value)
		if len(ids) == 0 {
			continue
		}
		matched := make([]Asset, 0, len(ids))
		for _, id := range ids {
			matched = append(matched, byID[id])
		}
		best := slices.MinFunc(matched, CompareSpecificity)
		a := base
		obs := o
		a.Observable = &obs
		a.Details = AlertDetails{
			AssetType:         string(best.Type),
			AssetValue:        best.Value,
			AssetOrganization: best.Organization,
		}
		out = append(out, a)
	}
	return out
}

// CompareSpecificity orders Assets from the most specific: a single IP, then IP ranges from the narrowest, then
// domains; ties by value. An Asset hit message names the first Asset an Observable matches in this order.
func CompareSpecificity(a, b Asset) int {
	if c := cmp.Compare(specificityRank(a.Type), specificityRank(b.Type)); c != 0 {
		return c
	}
	if a.Type == AssetIPRange {
		ahi, alo := rangeSpan(a)
		bhi, blo := rangeSpan(b)
		if c := cmp.Compare(ahi, bhi); c != 0 {
			return c
		}
		if c := cmp.Compare(alo, blo); c != 0 {
			return c
		}
	}
	return cmp.Compare(a.Value, b.Value)
}

func specificityRank(t AssetType) int {
	switch t {
	case AssetIP:
		return 0
	case AssetIPRange:
		return 1
	default:
		return 2
	}
}

// rangeSpan is End - Start of an IP range as a 128-bit number (high, low).
func rangeSpan(a Asset) (hi, lo uint64) {
	s, e := a.Start.As16(), a.End.As16()
	shi, slo := binary.BigEndian.Uint64(s[:8]), binary.BigEndian.Uint64(s[8:])
	ehi, elo := binary.BigEndian.Uint64(e[:8]), binary.BigEndian.Uint64(e[8:])
	lo = elo - slo
	hi = ehi - shi
	if elo < slo {
		hi-- // borrow
	}
	return hi, lo
}

// assetLabel shows an Asset's value in a message: an IP range as "start - end".
func assetLabel(assetType, value string) string {
	if assetType == string(AssetIPRange) {
		return strings.Replace(value, "-", " - ", 1)
	}
	return value
}
