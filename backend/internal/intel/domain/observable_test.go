package domain

import (
	"testing"
)

func TestNormalize(t *testing.T) {
	cases := []struct {
		name string
		got  func() (string, bool)
		want string
	}{
		{"IPv6 compressed", func() (string, bool) { return NormalizeIP("2001:DB8:0:0::1") }, "2001:db8::1"},
		{"IPv4-mapped", func() (string, bool) { return NormalizeIP("::ffff:192.0.2.1") }, "192.0.2.1"},
		{"domain", func() (string, bool) { return NormalizeDomain(" Portal.Example.ORG. ") }, "portal.example.org"},
		{"ASN", func() (string, bool) { return NormalizeASN("as64500") }, "AS64500"},
		{"port udp", func() (string, bool) { return NormalizePort(161, "UDP") }, "161/udp"},
		{"port default tcp", func() (string, bool) { return NormalizePort(443, "") }, "443/tcp"},
		{
			"URL default port",
			func() (string, bool) { return NormalizeURL("HTTPS://Example.ORG:443#x") },
			"https://example.org/",
		},
		{
			"URL IPv6 host compressed",
			func() (string, bool) { return NormalizeURL("http://[2001:DB8:0:0::1]/") },
			"http://[2001:db8::1]/",
		},
		{
			"URL IPv4-mapped host",
			func() (string, bool) { return NormalizeURL("http://[::ffff:192.0.2.1]:8080/") },
			"http://192.0.2.1:8080/",
		},
		{
			"URL trailing dot",
			func() (string, bool) { return NormalizeURL("https://Example.org./a") },
			"https://example.org/a",
		},
		{"domain wildcard", func() (string, bool) { return NormalizeDomain("*.Example.org") }, "*.example.org"},
		{
			"URL other port",
			func() (string, bool) { return NormalizeURL("http://[2001:db8::1]:8080/a?b=c") },
			"http://[2001:db8::1]:8080/a?b=c",
		},
	}
	for _, c := range cases {
		if got, ok := c.got(); !ok || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got, ok, c.want)
		}
	}
	for name, bad := range map[string]func() (string, bool){
		"IP":                 func() (string, bool) { return NormalizeIP("999.1.1.1") },
		"domain no dot":      func() (string, bool) { return NormalizeDomain("localhost") },
		"domain is IP":       func() (string, bool) { return NormalizeDomain("192.0.2.1") },
		"domain port":        func() (string, bool) { return NormalizeDomain("192.0.2.10:8080") },
		"domain empty label": func() (string, bool) { return NormalizeDomain("a..example.org") },
		"domain leading dot": func() (string, bool) { return NormalizeDomain(".example.org") },
		"domain control":     func() (string, bool) { return NormalizeDomain("exa\x00mple.org") },
		"URL no host":        func() (string, bool) { return NormalizeURL("http://./") },
		"ASN zero":           func() (string, bool) { return NormalizeASN("AS0") },
		"port":               func() (string, bool) { return NormalizePort(0, "tcp") },
		"URL scheme":         func() (string, bool) { return NormalizeURL("ftp://example.org/") },
	} {
		if v, ok := bad(); ok {
			t.Errorf("%s: accepted %q", name, v)
		}
	}
}

func TestObservableSetRefs(t *testing.T) {
	var set ObservableSet
	set.Put(IP)("192.0.2.10", true) // before any ref
	set.SetRef("scan-new")
	set.Put(URL)("https://example.org/", true)
	set.SetRef("scan-old")
	set.Put(URL)("https://example.org/", true) // keeps the first ref
	set.Put(IP)("192.0.2.10", true)            // added again, now with a ref
	set.SetRef("")
	set.Put(Domain)("example.org", true)

	refs := set.Refs()
	u := Observable{Type: URL, Value: "https://example.org/"}
	ip := Observable{Type: IP, Value: "192.0.2.10"}
	if len(set.Items()) != 3 || len(refs) != 2 || refs[u] != "scan-new" || refs[ip] != "scan-old" {
		t.Errorf("refs: %v of %v", refs, set.Items())
	}
}
