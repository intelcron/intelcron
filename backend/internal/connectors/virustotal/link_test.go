package virustotal

import (
	"strings"
	"testing"

	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

func TestObservableURL(t *testing.T) {
	const gui = "https://www.virustotal.com/gui/"
	for _, tc := range []struct {
		typ   inteldomain.ObservableType
		value string
		want  string
	}{
		{inteldomain.IP, "198.51.100.7", gui + "ip-address/198.51.100.7"},
		{inteldomain.Domain, "example.org", gui + "domain/example.org"},
		{inteldomain.Hash, "44d88612fea8a8f36de82e1278abb02f", gui + "file/44d88612fea8a8f36de82e1278abb02f"},
		// sha256("https://example.org/")
		{
			inteldomain.URL,
			"https://example.org/",
			gui + "url/8198d1bac40a1033653a78e48800cefc9e6b974ff075c66e5548b5c1e145a2b0",
		},
		{inteldomain.ASN, "AS64496", ""},
		{inteldomain.Port, "443/tcp", ""},
	} {
		if got := ObservableURL(tc.typ, tc.value, ""); got != tc.want {
			t.Errorf("ObservableURL(%s, %q) = %q, want %q", tc.typ, tc.value, got, tc.want)
		}
	}
	// A URL with the id Extract recorded links by that id; a ref that is not an id is ignored.
	id := strings.Repeat("ab", 32)
	if got := ObservableURL(inteldomain.URL, "https://example.org/", id); got != gui+"url/"+id {
		t.Errorf("URL with its id: %q", got)
	}
	if got := ObservableURL(inteldomain.URL, "https://example.org/", "../evil"); !strings.HasSuffix(got,
		"8198d1bac40a1033653a78e48800cefc9e6b974ff075c66e5548b5c1e145a2b0") {
		t.Errorf("URL with a bad ref: %q", got)
	}
}
