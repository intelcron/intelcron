package urlscan

import (
	"strings"
	"testing"

	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

func TestObservableURL(t *testing.T) {
	const (
		scan = "0193c7a2-5f1e-7c3b-9a41-2d6e8f0b1c34"
		sha  = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	)
	for _, tc := range []struct {
		typ   inteldomain.ObservableType
		value string
		ref   string
		want  string
	}{
		// With a scan id (Alert messages of a urlscan Query): the scan, for every type.
		{inteldomain.URL, "https://example.org/", scan, "https://pro.urlscan.io/result/" + scan},
		{inteldomain.ASN, "AS64496", scan, "https://pro.urlscan.io/result/" + scan},
		// Without one, or with one that is not a scan id: the general page.
		{inteldomain.IP, "192.0.2.10", "", "https://urlscan.io/ip/192.0.2.10"},
		{inteldomain.IP, "2001:db8::1", "", "https://urlscan.io/ip/2001:db8::1"},
		{inteldomain.Domain, "example.org", "../../evil", "https://urlscan.io/domain/example.org"},
		{inteldomain.Domain, "example.org", strings.ToUpper(scan), "https://urlscan.io/domain/example.org"},
		{
			inteldomain.URL, `https://example.org/a b?q="x"\`, "",
			`https://urlscan.io/search/#page.url:%22https:%2F%2Fexample.org%2Fa%20b%3Fq=%5C%22x%5C%22%5C%5C%22`,
		},
		{inteldomain.Hash, sha, "", "https://urlscan.io/search/#hash:" + sha},
		{inteldomain.Hash, "d41d8cd98f00b204e9800998ecf8427e", "", ""}, // MD5: urlscan has SHA-256 only
		{inteldomain.ASN, "AS64496", "", ""},
		{inteldomain.Port, "443/tcp", "", ""},
	} {
		if got := ObservableURL(tc.typ, tc.value, tc.ref); got != tc.want {
			t.Errorf("ObservableURL(%s, %q, ref %q) = %q, want %q", tc.typ, tc.value, tc.ref, got, tc.want)
		}
	}
}
