package ports

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestClientIP(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("172.18.0.0/16"), netip.MustParsePrefix("10.0.0.1/32")}
	for _, c := range []struct {
		name    string
		trusted []netip.Prefix
		peer    string
		xff     []string
		want    string
	}{
		{"no proxies: the peer, header ignored", nil, "203.0.113.9:4000", []string{"198.51.100.1"}, "203.0.113.9"},
		{"untrusted peer: header ignored", proxies, "203.0.113.9:4000", []string{"198.51.100.1"}, "203.0.113.9"},
		{"trusted peer: the client it saw", proxies, "172.18.0.2:4000", []string{"198.51.100.1"}, "198.51.100.1"},
		{
			"a spoofed left end is skipped",
			proxies,
			"172.18.0.2:4000",
			[]string{"1.2.3.4, 198.51.100.1"},
			"198.51.100.1",
		},
		{
			"two trusted hops, two headers",
			proxies,
			"172.18.0.2:4000",
			[]string{"198.51.100.1", "10.0.0.1"},
			"198.51.100.1",
		},
		{"malformed entry: the last trusted hop", proxies, "172.18.0.2:4000", []string{"nonsense"}, "172.18.0.2"},
		{"no header: the proxy", proxies, "172.18.0.2:4000", nil, "172.18.0.2"},
		{"IPv4-mapped peer", proxies, "[::ffff:172.18.0.2]:4000", []string{"198.51.100.1"}, "198.51.100.1"},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		r.RemoteAddr = c.peer
		for _, v := range c.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		if got := (HTTP{TrustedProxies: c.trusted}).clientIP(r); got.String() != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
