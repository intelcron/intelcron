package censys

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	inteldomain "github.com/intelcron/intelcron/internal/intel/domain"
)

// extractHit is the part of a Censys search hit that holds Observables: a host (its IP, services and network) or a
// web property (a hostname, or an IP, with its port). Certificate hits hold none of the types Extract reads.
type extractHit struct {
	Host *struct {
		Resource struct {
			IP       string `json:"ip"`
			Services []struct {
				Port              int    `json:"port"`
				TransportProtocol string `json:"transport_protocol"`
			} `json:"services"`
			AutonomousSystem *struct {
				ASN int `json:"asn"`
			} `json:"autonomous_system"`
		} `json:"resource"`
	} `json:"host_v1"`
	WebProperty *struct {
		Resource struct {
			Hostname string `json:"hostname"`
			Port     int    `json:"port"`
		} `json:"resource"`
	} `json:"webproperty_v1"`
}

// Extract adds the Observables of one Censys search Result (one hit) to set. The extract step calls it (through the
// Extractors that New registers) for every Result of a Run, so set collects the whole Run without duplicates. It
// reads:
//   - from a host: its IP, each service's port and transport (e.g. 502/tcp) and the ASN of its network;
//   - from a web property: its hostname (a domain, or an IP when the property is an address) and its port over tcp.
//
// Certificate hits add nothing. All values are normalized with intel's Normalize functions; a field that is
// missing or not valid adds nothing, and ICMP services (no port) are left out. QUIC services count as udp.
//
// Parameters:
//   - raw: one hit as Censys returned it (a JSON object with host_v1, webproperty_v1 or certificate_v1).
//   - set: the Run's Observables so far; Extract only adds to it.
//
// Returns an error when raw is not JSON or a field has an unexpected JSON type; the extract step then skips the
// Result (it is logged and the Run still succeeds). It is not safe for concurrent use with the same set.
func Extract(raw []byte, set *inteldomain.ObservableSet) error {
	var h extractHit
	if err := json.Unmarshal(raw, &h); err != nil {
		return fmt.Errorf("censys result: %w", err)
	}
	if h.Host != nil {
		r := h.Host.Resource
		set.Put(inteldomain.IP)(inteldomain.NormalizeIP(r.IP))
		for _, s := range r.Services {
			transport := strings.ToLower(s.TransportProtocol)
			switch transport {
			case "icmp":
				continue
			case "quic":
				transport = "udp"
			}
			set.Put(inteldomain.Port)(inteldomain.NormalizePort(s.Port, transport))
		}
		if as := r.AutonomousSystem; as != nil {
			set.Put(inteldomain.ASN)(inteldomain.NormalizeASN(strconv.Itoa(as.ASN)))
		}
	}
	if h.WebProperty != nil {
		r := h.WebProperty.Resource
		if ip, ok := inteldomain.NormalizeIP(r.Hostname); ok {
			set.Add(inteldomain.IP, ip, true)
		} else {
			set.Put(inteldomain.Domain)(inteldomain.NormalizeDomain(r.Hostname))
		}
		set.Put(inteldomain.Port)(inteldomain.NormalizePort(r.Port, "tcp"))
	}
	return nil
}
