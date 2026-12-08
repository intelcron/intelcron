package censys

import (
	"os"
	"slices"
	"testing"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors"
	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

func TestExtractFixtures(t *testing.T) {
	ip, domainType, asn, port := inteldomain.IP, inteldomain.Domain, inteldomain.ASN, inteldomain.Port
	for _, c := range []struct {
		file string
		want []inteldomain.Observable
	}{
		{"host.json", []inteldomain.Observable{
			obs(ip, "192.0.2.10"), obs(port, "102/tcp"), obs(port, "443/tcp"), obs(port, "161/udp"),
			obs(asn, "AS64500"),
		}},
		{"host_ipv6_quic_icmp.json", []inteldomain.Observable{
			obs(ip, "2001:db8::10"), obs(port, "443/udp"), obs(asn, "AS64501"),
		}},
		{"webproperty.json", []inteldomain.Observable{obs(domainType, "portal.example.com"), obs(port, "8443/tcp")}},
		{"webproperty_ip.json", []inteldomain.Observable{obs(ip, "198.51.100.7"), obs(port, "443/tcp")}},
		{"certificate.json", nil},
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
	}

	// Missing or odd fields add nothing for that field; broken JSON is an error.
	var set inteldomain.ObservableSet
	err := Extract([]byte(`{"host_v1":{"resource":{"ip":"not-an-ip","services":[{"port":70000}]}}}`), &set)
	if err != nil || len(set.Items()) != 0 {
		t.Errorf("odd fields: %v %v", set.Items(), err)
	}
	if err := Extract([]byte("{not json"), &set); err == nil {
		t.Error("invalid JSON: want an error")
	}
	if err := Extract([]byte(`{"host_v1":{"resource":{"ip":42}}}`), &set); err == nil {
		t.Error("a field of an unexpected JSON type: want an error")
	}

	c := New(connectors.Options{}, "")
	x, ok := c.Extractors.For(Schema)
	if !ok || x.Name != "censys.platform-search.v3/1" || c.ID != domain.Censys || c.Client == nil {
		t.Errorf("registered extractor (its name is stored with sightings and must not change): %+v %v", x, ok)
	}
}

// obs is an Observable of type t with value v.
func obs(t inteldomain.ObservableType, v string) inteldomain.Observable {
	return inteldomain.Observable{Type: t, Value: v}
}
