package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCheckAsset(t *testing.T) {
	ok := map[string]struct {
		in         Asset
		value      string
		start, end string
	}{
		"IPv4": {Asset{Type: AssetIP, Value: " 192.0.2.10 "}, "192.0.2.10", "192.0.2.10", "192.0.2.10"},
		"IPv6 canonical": {
			Asset{Type: AssetIP, Value: "2001:DB8:0::1"},
			"2001:db8::1",
			"2001:db8::1",
			"2001:db8::1",
		},
		"IPv4-mapped IPv6": {Asset{Type: AssetIP, Value: "::ffff:192.0.2.1"}, "192.0.2.1", "192.0.2.1", "192.0.2.1"},
		"range with spaces": {
			Asset{Type: AssetIPRange, Value: "62.45.0.0 - 62.45.255.255"},
			"62.45.0.0-62.45.255.255",
			"62.45.0.0",
			"62.45.255.255",
		},
		"range of one": {
			Asset{Type: AssetIPRange, Value: "192.0.2.1-192.0.2.1"},
			"192.0.2.1-192.0.2.1",
			"192.0.2.1",
			"192.0.2.1",
		},
		"IPv6 range": {
			Asset{Type: AssetIPRange, Value: "2001:db8::-2001:db8::ffff"},
			"2001:db8::-2001:db8::ffff",
			"2001:db8::",
			"2001:db8::ffff",
		},
		"domain lower, dot": {Asset{Type: AssetDomain, Value: "Mail.Example.ORG."}, "mail.example.org", "", ""},
		"punycode domain": {
			Asset{Type: AssetDomain, Value: "xn--bcher-kva.example"},
			"xn--bcher-kva.example",
			"",
			"",
		},
	}
	for name, tc := range ok {
		t.Run(name, func(t *testing.T) {
			tc.in.Organization = "Acme Inc."
			got, err := CheckAsset(tc.in)
			if err != nil {
				t.Fatalf("CheckAsset: %v", err)
			}
			if got.Value != tc.value {
				t.Errorf("value = %q, want %q", got.Value, tc.value)
			}
			if tc.start == "" {
				if got.Start.IsValid() || got.End.IsValid() {
					t.Errorf("a domain covers no addresses: %v-%v", got.Start, got.End)
				}
				return
			}
			if got.Start.String() != tc.start || got.End.String() != tc.end {
				t.Errorf("covers %v-%v, want %s-%s", got.Start, got.End, tc.start, tc.end)
			}
		})
	}

	bad := map[string]struct {
		in    Asset
		field string
	}{
		"unknown type":        {Asset{Type: "asn", Value: "AS1"}, "/type"},
		"not an IP":           {Asset{Type: AssetIP, Value: "192.0.2"}, "/value"},
		"IP with zone":        {Asset{Type: AssetIP, Value: "fe80::1%eth0"}, "/value"},
		"CIDR as IP":          {Asset{Type: AssetIP, Value: "192.0.2.0/24"}, "/value"},
		"range without dash":  {Asset{Type: AssetIPRange, Value: "192.0.2.0"}, "/value"},
		"range of families":   {Asset{Type: AssetIPRange, Value: "192.0.2.0-2001:db8::1"}, "/value"},
		"range backwards":     {Asset{Type: AssetIPRange, Value: "192.0.2.9-192.0.2.1"}, "/value"},
		"wildcard domain":     {Asset{Type: AssetDomain, Value: "*.example.org"}, "/value"},
		"single-label domain": {Asset{Type: AssetDomain, Value: "localhost"}, "/value"},
		"domain with space":   {Asset{Type: AssetDomain, Value: "exa mple.org"}, "/value"},
		"no organization":     {Asset{Type: AssetIP, Value: "192.0.2.1", Organization: " "}, "/organization"},
		"long organization": {
			Asset{Type: AssetIP, Value: "192.0.2.1", Organization: strings.Repeat("a", 201)},
			"/organization",
		},
		"long description": {
			Asset{Type: AssetIP, Value: "192.0.2.1", Organization: "Acme", Description: strings.Repeat("a", 2001)},
			"/description",
		},
		"long Label": {
			Asset{Type: AssetIP, Value: "192.0.2.1", Organization: "Acme", Labels: []string{strings.Repeat("a", 51)}},
			"/labels",
		},
	}
	for name, tc := range bad {
		t.Run(name, func(t *testing.T) {
			if tc.in.Organization == "" && tc.field != "/organization" {
				tc.in.Organization = "Acme"
			}
			_, err := CheckAsset(tc.in)
			var e InvalidFieldError
			if !errors.As(err, &e) || e.Field != tc.field {
				t.Errorf("CheckAsset = %v, want an InvalidFieldError on %s", err, tc.field)
			}
		})
	}

	got, err := CheckAsset(
		Asset{Type: AssetDomain, Value: "example.org", Organization: "Acme", Labels: []string{"OT", " ot ", "", "NL"}},
	)
	if err != nil || !slices.Equal(got.Labels, []string{"OT", "NL"}) {
		t.Errorf("Labels = %v, %v; want [OT NL]", got.Labels, err)
	}
}

func TestApplyAssetChange(t *testing.T) {
	a, err := CheckAsset(Asset{Type: AssetIP, Value: "192.0.2.1", Organization: "Acme", Labels: []string{"OT"}})
	if err != nil {
		t.Fatal(err)
	}
	rangeType, value, silenced := AssetIPRange, "192.0.2.0-192.0.2.255", true
	got, err := ApplyAssetChange(a, AssetChange{Type: &rangeType, Value: &value, Silenced: &silenced})
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != AssetIPRange || got.End.String() != "192.0.2.255" || !got.Silenced || got.Organization != "Acme" {
		t.Errorf("changed Asset = %+v", got)
	}
	// Changing only the type leaves a value that does not fit it.
	domainType := AssetDomain
	if _, err := ApplyAssetChange(a, AssetChange{Type: &domainType}); err == nil {
		t.Error("an IP value with the domain type was accepted")
	}
}

func TestCheckAssetFilter(t *testing.T) {
	f, err := CheckAssetFilter(AssetFilter{})
	if err != nil || f.Sort != "value.asc" || f.Page != 1 || f.PageSize != DefaultAssetPageSize {
		t.Errorf("defaults = %+v, %v", f, err)
	}
	for name, in := range map[string]AssetFilter{
		"type":      {Types: []AssetType{"asn"}},
		"sort":      {Sort: "type.asc"},
		"page":      {Page: -1},
		"page size": {PageSize: MaxAssetPageSize + 1},
	} {
		if _, err := CheckAssetFilter(in); err == nil {
			t.Errorf("%s: accepted %+v", name, in)
		}
	}
}

func TestParseSearchIP(t *testing.T) {
	if ip, ok := ParseSearchIP(" 62.45.10.10 "); !ok || ip.String() != "62.45.10.10" {
		t.Errorf("ParseSearchIP(IP) = %v, %v", ip, ok)
	}
	if _, ok := ParseSearchIP("acme"); ok {
		t.Error("a word parsed as an IP")
	}
}
