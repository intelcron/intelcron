package urlscan

import (
	"os"
	"slices"
	"testing"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

func TestExtractFixtures(t *testing.T) {
	ip, domainType, asn, url := inteldomain.IP, inteldomain.Domain, inteldomain.ASN, inteldomain.URL
	for _, c := range []struct {
		file string
		want []inteldomain.Observable
	}{
		{"redirected_off_domain.json", []inteldomain.Observable{
			obs(url, "https://phish.example.org/"), obs(domainType, "phish.example.org"),
			obs(url, "https://example.com/"), obs(domainType, "example.com"), obs(ip, "192.0.2.10"),
			obs(asn, "AS13335"),
		}},
		{"ipv6_subdomain.json", []inteldomain.Observable{
			obs(url, "https://captcha.casino.example.org/"), obs(domainType, "captcha.casino.example.org"),
			obs(url, "https://example.com/"), obs(domainType, "example.com"), obs(ip, "2001:db8::6814:179a"),
			obs(asn, "AS13335"),
		}},
		{"path_and_404.json", []inteldomain.Observable{
			obs(url, "https://redirect.example.net/"), obs(domainType, "redirect.example.net"),
			obs(url, "https://example.com/fallback"), obs(domainType, "example.com"), obs(ip, "198.51.100.20"),
			obs(asn, "AS13335"),
		}},
		{"http_to_https.json", []inteldomain.Observable{
			obs(url, "http://example.com/"), obs(domainType, "example.com"), obs(url, "https://example.com/"),
			obs(ip, "192.0.2.10"), obs(asn, "AS13335"),
		}},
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
		// Every Observable links to the scan it came from.
		for _, o := range c.want {
			if ref := set.Refs()[o]; !scanID.MatchString(ref) {
				t.Errorf("%s: %v has ref %q, want the scan id", c.file, o, ref)
			}
		}
	}

	// Missing or odd fields add nothing for that field; broken JSON is an error.
	var set inteldomain.ObservableSet
	err := Extract(
		[]byte(`{"task":{"url":"ftp://example.org/","domain":"EXAMPLE.org."},"page":{"ip":"not-an-ip"}}`),
		&set,
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := set.Items(); !slices.Equal(
		got,
		[]inteldomain.Observable{{Type: inteldomain.Domain, Value: "example.org"}},
	) {
		t.Errorf("odd fields: %v", got)
	}
	if err := Extract([]byte("{not json"), &set); err == nil {
		t.Error("invalid JSON: want an error")
	}
	c := New(connectors.Options{})
	x, ok := c.Extractors.For(
		Schema,
	)
	if !ok || x.Name != "urlscan.search.v1/2" || c.ID != domain.URLScan ||
		c.Client == nil {
		t.Errorf("registered extractor (its name is stored with sightings and must not change): %+v %v", x, ok)
	}
}

// obs is an Observable of type t with value v.
func obs(t inteldomain.ObservableType, v string) inteldomain.Observable {
	return inteldomain.Observable{Type: t, Value: v}
}
