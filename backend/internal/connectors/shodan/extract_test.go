package shodan

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// TestExtractFixture checks the Observables of a recorded-shape /shodan/host/search response (documentation
// addresses only): every type, normalized and de-duplicated across Results.
func TestExtractFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/host_search_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Matches []json.RawMessage `json:"matches"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	var set inteldomain.ObservableSet
	for _, m := range page.Matches {
		if err := Extract(m, &set); err != nil {
			t.Fatal(err)
		}
	}
	ip, port, domainType := inteldomain.IP, inteldomain.Port, inteldomain.Domain
	asn, url := inteldomain.ASN, inteldomain.URL
	want := []inteldomain.Observable{
		obs(ip, "198.51.100.7"), obs(port, "443/tcp"), obs(domainType, "portal.example.org"),
		obs(domainType, "example.org"), obs(asn, "AS64500"), obs(url, "https://portal.example.org/"),
		obs(ip, "192.0.2.10"), obs(port, "8080/tcp"), obs(asn, "AS64501"), obs(url, "http://192.0.2.10:8080/"),
		obs(ip, "2001:db8::1"), obs(port, "22/tcp"), obs(domainType, "ssh.example.net"), obs(asn, "AS64502"),
		obs(port, "161/udp"),
	}
	got := set.Items()
	if len(got) != len(want) {
		t.Fatalf("got %d Observables %v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Observable %d = %v, want %v", i, got[i], want[i])
		}
	}
	if c := set.Counts(); c[inteldomain.IP] != 3 || c[inteldomain.Domain] != 3 || c[inteldomain.Port] != 4 ||
		c[inteldomain.ASN] != 3 ||
		c[inteldomain.URL] != 2 ||
		c[inteldomain.Hash] != 0 {
		t.Errorf("counts %v", c)
	}
	if err := Extract([]byte("{not json"), &set); err == nil {
		t.Error("invalid JSON: want an error")
	}
}

// TestNew pins what cmd/intelcron registers: the extractor's name is stored with every sighting and must not change.
func TestNew(t *testing.T) {
	c := New(connectors.Options{})
	x, ok := c.Extractors.For(Schema)
	if !ok || x.Name != "shodan.host-search.v1/1" || c.ID != domain.Shodan || c.Client == nil {
		t.Errorf("Shodan Connector: %+v, extractor %+v %v", c, x, ok)
	}
}

// obs is an Observable of type t with value v.
func obs(t inteldomain.ObservableType, v string) inteldomain.Observable {
	return inteldomain.Observable{Type: t, Value: v}
}
