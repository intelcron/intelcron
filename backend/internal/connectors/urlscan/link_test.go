package urlscan

import (
	"testing"

	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

func TestObservableURL(t *testing.T) {
	const scan = "0193c7a2-5f1e-7c3b-9a41-2d6e8f0b1c34"
	for _, tc := range []struct {
		typ  inteldomain.ObservableType
		ref  string
		want string
	}{
		{inteldomain.URL, scan, "https://pro.urlscan.io/result/" + scan},
		{inteldomain.Domain, scan, "https://pro.urlscan.io/result/" + scan},
		{inteldomain.IP, scan, "https://pro.urlscan.io/result/" + scan},
		{inteldomain.ASN, scan, "https://pro.urlscan.io/result/" + scan},
		{inteldomain.URL, "", ""},
		{inteldomain.URL, "../../evil", ""},
		{inteldomain.URL, "0193C7A2-5F1E-7C3B-9A41-2D6E8F0B1C34", ""},
	} {
		if got := ObservableURL(tc.typ, "example.org", tc.ref); got != tc.want {
			t.Errorf("ObservableURL(%s, ref %q) = %q, want %q", tc.typ, tc.ref, got, tc.want)
		}
	}
}
