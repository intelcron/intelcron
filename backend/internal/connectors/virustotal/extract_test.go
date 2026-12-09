package virustotal

import (
	"os"
	"slices"
	"testing"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

func obs(t inteldomain.ObservableType, v string) inteldomain.Observable {
	return inteldomain.Observable{Type: t, Value: v}
}

func TestExtractFixtures(t *testing.T) {
	ip, dom, asn, u, hash := inteldomain.IP, inteldomain.Domain, inteldomain.ASN, inteldomain.URL, inteldomain.Hash
	for _, c := range []struct {
		file string
		want []inteldomain.Observable
		// ref is the id the first URL links by ("" for none).
		ref string
	}{
		{"file.json", []inteldomain.Observable{
			obs(hash, "5da3b5aeced5d09b5b1c66e44a11b5a0cd3645786e5636e9c9db25e338efdcbc"),
		}, ""},
		{"url_redirect.json", []inteldomain.Observable{
			obs(u, "https://login.example.org/"), obs(dom, "login.example.org"),
			obs(u, "https://www.example.com/landing"), obs(dom, "www.example.com"),
		}, "4142ffeb2e315ac000b81780e1b6cbbeb8989927005bac15965ecd7160a785b6"},
		{"url_plain.json", []inteldomain.Observable{
			obs(u, "https://shop.example.com/item?id=42"), obs(dom, "shop.example.com"),
		}, "5e8aa95fe8acfd95136d6fd8e35b09de9b8193ef8b71eba645c2951312056e0a"},
		{"url_ip_host.json", []inteldomain.Observable{
			obs(u, "http://203.0.113.7/kit/index.php?q=1"), obs(ip, "203.0.113.7"),
			obs(u, "https://portal.example.net/session?id=7"), obs(dom, "portal.example.net"),
		}, "d184647e05870621faa95cffd9a966070964479b9f5197f0d2263d035631dc79"},
		{"ip.json", []inteldomain.Observable{obs(ip, "192.0.2.10"), obs(asn, "AS64496")}, ""},
		{"domain.json", []inteldomain.Observable{obs(dom, "a1b2c3d4e5f6.example.org")}, ""},
	} {
		raw, err := os.ReadFile("testdata/results/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		var set inteldomain.ObservableSet
		if err := Extract(raw, &set); err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if got := set.Items(); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %v\nwant %v", c.file, got, c.want)
		}
		// Only the submitted URL gets the object's id; the final URL and other types get none.
		for i, o := range c.want {
			want := ""
			if i == 0 && o.Type == u {
				want = c.ref
			}
			if got := set.Refs()[o]; got != want {
				t.Errorf("%s: %v has ref %q, want %q", c.file, o, got, want)
			}
		}
	}
}

func TestExtractOddResults(t *testing.T) {
	for _, c := range []struct {
		name string
		raw  string
		want []inteldomain.Observable
	}{
		{"IPv6 address", `{"type":"ip_address","id":"2001:DB8:0::1","attributes":{"asn":64500}}`,
			[]inteldomain.Observable{obs(inteldomain.IP, "2001:db8::1"), obs(inteldomain.ASN, "AS64500")}},
		{"IP without ASN", `{"type":"ip_address","id":"192.0.2.1","attributes":{}}`,
			[]inteldomain.Observable{obs(inteldomain.IP, "192.0.2.1")}},
		{"URL with an IPv6 host", `{"type":"url","id":"x","attributes":{"url":"http://[2001:DB8::2]:8080/a"}}`,
			[]inteldomain.Observable{
				obs(inteldomain.URL, "http://[2001:db8::2]:8080/a"), obs(inteldomain.IP, "2001:db8::2"),
			}},
		{"URL without url", `{"type":"url","id":"x","attributes":{"last_final_url":"https://example.org/"}}`,
			[]inteldomain.Observable{
				obs(inteldomain.URL, "https://example.org/"), obs(inteldomain.Domain, "example.org"),
			}},
		{"upper-case hash", `{"type":"file","id":"ABCDEF0123456789"}`,
			[]inteldomain.Observable{obs(inteldomain.Hash, "abcdef0123456789")}},
		{"not a hash", `{"type":"file","id":"not-hex"}`, nil},
		{"domain with a trailing dot", `{"type":"domain","id":"Example.ORG."}`,
			[]inteldomain.Observable{obs(inteldomain.Domain, "example.org")}},
		{"unknown type", `{"type":"collection","id":"abc"}`, nil},
		{"no type", `{"id":"192.0.2.1"}`, nil},
	} {
		var set inteldomain.ObservableSet
		if err := Extract([]byte(c.raw), &set); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := set.Items(); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %v\nwant %v", c.name, got, c.want)
		}
	}
	var set inteldomain.ObservableSet
	for _, raw := range []string{`not json`, `{"type":"ip_address","attributes":{"asn":"64500"}}`} {
		if err := Extract([]byte(raw), &set); err == nil {
			t.Errorf("%s: want an error", raw)
		}
	}
}

// TestNewRegistersExtract: New hands intel the extractor under the format the client stores.
func TestNewRegistersExtract(t *testing.T) {
	c := New(connectors.Options{})
	if c.ID != domain.VirusTotal || c.Client == nil || c.ObservableURL == nil {
		t.Fatalf("New: %+v", c)
	}
	if e, ok := c.Extractors[Schema]; !ok || e.Name != extractorName || e.Extract == nil {
		t.Errorf("extractor for %s: %+v", Schema, e)
	}
}
