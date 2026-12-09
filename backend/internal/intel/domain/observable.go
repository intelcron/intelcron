// Package domain holds the intel context's rules (standard library only): Observable types and their
// normalization, the Extractor type the Connector packages implement (ADR-0015), False positive marks and the
// Observable state rules (ADR-0007, ADR-0013, docs/PRODUCT.md: Observable).
package domain

import (
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

// ObservableType is a kind of Observable (docs/PRODUCT.md: Observable).
type ObservableType string

// The Observable types (docs/PRODUCT.md: Observable).
const (
	IP     ObservableType = "ip"
	Domain ObservableType = "domain"
	URL    ObservableType = "url"
	Hash   ObservableType = "hash"
	ASN    ObservableType = "asn"
	// Port is an open port/service, e.g. "443/tcp".
	Port ObservableType = "port"
)

// ObservableTypes lists all types in display order.
var ObservableTypes = []ObservableType{IP, Domain, URL, Hash, ASN, Port}

// Observable is a typed value extracted from Results, neutral about maliciousness (docs/PRODUCT.md: Observable),
// unique by (Type, Value) after normalization.
type Observable struct {
	Type  ObservableType
	Value string
}

// NormalizeIP returns the canonical form of an IPv4 or IPv6 address (IPv6 compressed, IPv4-mapped
// unmapped), or false.
func NormalizeIP(s string) (string, bool) {
	ip, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return "", false
	}
	return ip.Unmap().WithZone("").String(), true
}

// NormalizeDomain lower-cases a domain name and drops a trailing dot. It refuses IP literals, names without a dot,
// with an empty label ("a..b"), longer than 253 characters, or with spaces, control characters or URL delimiters.
// Wildcard names ("*.example.org", as in certificates) are kept.
func NormalizeDomain(s string) (string, bool) {
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	if d == "" || len(d) > 253 || !strings.Contains(d, ".") || strings.ContainsAny(d, " /:@?#") ||
		strings.Contains(d, "..") || strings.HasPrefix(d, ".") || strings.ContainsFunc(d, unicode.IsControl) {
		return "", false
	}
	if _, err := netip.ParseAddr(d); err == nil {
		return "", false
	}
	return d, true
}

// NormalizeASN returns "AS<number>" for "AS1234", "as1234" or "1234".
func NormalizeASN(s string) (string, bool) {
	n := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(s)), "AS")
	v, err := strconv.ParseUint(n, 10, 32)
	if err != nil || v == 0 {
		return "", false
	}
	return "AS" + strconv.FormatUint(v, 10), true
}

// NormalizePort returns "<port>/<transport>", e.g. "443/tcp" (transport defaults to tcp).
func NormalizePort(port int, transport string) (string, bool) {
	if port < 1 || port > 65535 {
		return "", false
	}
	t := strings.ToLower(strings.TrimSpace(transport))
	if t != "udp" {
		t = "tcp"
	}
	return strconv.Itoa(port) + "/" + t, true
}

// NormalizeURL lower-cases scheme and host, writes an IP host as NormalizeIP does and drops a host's trailing dot,
// drops default ports, user info and the fragment, and keeps path and query. url.Parse lower-cases the scheme.
func NormalizeURL(s string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	host, port := strings.TrimSuffix(strings.ToLower(u.Hostname()), "."), u.Port()
	if host == "" {
		return "", false
	}
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if ip, ok := NormalizeIP(host); ok {
		host = ip
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	u.Host = host
	if port != "" {
		u.Host += ":" + port
	}
	u.Fragment, u.RawFragment, u.User = "", "", nil
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), true
}

// NormalizeValue returns the canonical form of a value of type t, as the extractors store it, or false: a hash in
// lower-case hex, a port as "<port>/<transport>", the other types with their Normalize function.
func NormalizeValue(t ObservableType, value string) (string, bool) {
	switch t {
	case IP:
		return NormalizeIP(value)
	case Domain:
		return NormalizeDomain(value)
	case URL:
		return NormalizeURL(value)
	case ASN:
		return NormalizeASN(value)
	case Hash:
		h := strings.ToLower(strings.TrimSpace(value))
		if h == "" || strings.Trim(h, "0123456789abcdef") != "" {
			return "", false
		}
		return h, true
	case Port:
		port, transport, _ := strings.Cut(strings.TrimSpace(value), "/")
		n, err := strconv.Atoi(port)
		if err != nil {
			return "", false
		}
		return NormalizePort(n, transport)
	}
	return "", false
}

// ObservableSet collects unique Observables in the order they were first seen, with the Result each was first seen in
// where the extractor names it (SetRef).
type ObservableSet struct {
	seen  map[Observable]bool
	items []Observable
	ref   string
	refs  map[Observable]string
}

// SetRef names the Result whose Observables are added next (e.g. a urlscan scan id), so a Connector can link an
// Observable to that Result's page on its platform; "" for none. An Observable keeps the first ref it is added with:
// an extractor sets it for each Result, and a platform that lists the newest Results first so links the newest.
func (s *ObservableSet) SetRef(ref string) { s.ref = ref }

// Add adds an Observable when value is valid (ok) and new.
func (s *ObservableSet) Add(t ObservableType, value string, ok bool) {
	if !ok || value == "" {
		return
	}
	observable := Observable{Type: t, Value: value}
	if s.seen == nil {
		s.seen = map[Observable]bool{}
	}
	if !s.seen[observable] {
		s.seen[observable] = true
		s.items = append(s.items, observable)
	}
	if s.ref != "" {
		if s.refs == nil {
			s.refs = map[Observable]string{}
		}
		if _, ok := s.refs[observable]; !ok {
			s.refs[observable] = s.ref
		}
	}
}

// Refs returns the ref of each Observable that has one (SetRef); nil when none has.
func (s *ObservableSet) Refs() map[Observable]string { return s.refs }

// Put returns an adder for type t that takes a normalizer's (value, ok) directly:
// set.Put(Domain)(NormalizeDomain(name)).
func (s *ObservableSet) Put(t ObservableType) func(value string, ok bool) {
	return func(value string, ok bool) { s.Add(t, value, ok) }
}

// Items returns the Observables.
func (s *ObservableSet) Items() []Observable { return s.items }

// Counts returns how many Observables there are per type.
func (s *ObservableSet) Counts() map[ObservableType]int {
	out := map[ObservableType]int{}
	for _, i := range s.items {
		out[i.Type]++
	}
	return out
}
