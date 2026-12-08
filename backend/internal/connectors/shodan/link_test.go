package shodan

import (
	"testing"

	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

func TestObservableURL(t *testing.T) {
	for _, tc := range []struct {
		typ   inteldomain.ObservableType
		value string
		want  string
	}{
		{inteldomain.IP, "198.51.100.7", "https://www.shodan.io/host/198.51.100.7"},
		{inteldomain.IP, "2001:db8::1", "https://www.shodan.io/host/2001:db8::1"},
		{inteldomain.Domain, "example.org", ""},
		{inteldomain.URL, "https://example.org/", ""},
		{inteldomain.Hash, "44d88612fea8a8f36de82e1278abb02f", ""},
		{inteldomain.ASN, "AS64496", ""},
		{inteldomain.Port, "443/tcp", ""},
	} {
		if got := ObservableURL(tc.typ, tc.value, "ref-ignored"); got != tc.want {
			t.Errorf("ObservableURL(%s, %q) = %q, want %q", tc.typ, tc.value, got, tc.want)
		}
	}
}
