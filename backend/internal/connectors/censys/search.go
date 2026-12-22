package censys

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	censyssdk "github.com/censys/censys-sdk-go"
	"github.com/censys/censys-sdk-go/models/components"
	"github.com/censys/censys-sdk-go/models/operations"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/connectors/internal/httpx"
)

// Schema is the format of Censys Platform search Results (one hit: host_v1, webproperty_v1 or certificate_v1); New
// registers Extract under this name, and intel looks it up there for the Results a Run stored.
const Schema = "censys.platform-search.v3"

// pageSize is how many Results one page asks for: Censys's default and maximum.
const pageSize = 100

// searchAnswer is the part of Censys's search answer IntelCron reads; the hits stay raw, to be stored as sent.
type searchAnswer struct {
	Result struct {
		Hits          []json.RawMessage `json:"hits"`
		NextPageToken string            `json:"next_page_token"`
		TotalHits     float64           `json:"total_hits"`
	} `json:"result"`
}

// Search implements command.Searcher: one page (up to pageSize Results) of POST /v3/global/search/query. The
// cursor is Censys's page token (empty = the first page); Next is the answer's next_page_token, empty on the last
// page. Each Result is one hit exactly as Censys sent it, which holds only searchFields.
func (c Client) Search(ctx context.Context, key, q, cursor string) (domain.SearchPage, error) {
	ctx, cancel := context.WithTimeout(ctx, httpx.SearchTimeout)
	defer cancel()
	body := components.SearchQueryInputBody{
		Query: q, PageSize: censyssdk.Pointer[int64](pageSize), Fields: searchFields,
	}
	if cursor != "" {
		body.PageToken = censyssdk.Pointer(cursor)
	}
	ctx, rec := c.call(ctx, key)
	_, err := c.sdk.GlobalData.Search(ctx, operations.V3GlobaldataSearchQueryRequest{
		SearchQueryInputBody: body,
	})
	if err != nil {
		return domain.SearchPage{}, platformError(ctx, err, rec, "search")
	}
	var answer searchAnswer
	if err := json.Unmarshal(rec.body, &answer); err != nil {
		return domain.SearchPage{}, fmt.Errorf("%w: unexpected answer from Censys", domain.ErrPlatformUnreachable)
	}
	out := domain.SearchPage{
		Total:   int(answer.Result.TotalHits),
		Schema:  Schema,
		Results: make([][]byte, len(answer.Result.Hits)),
		Next:    answer.Result.NextPageToken,
	}
	for i, raw := range answer.Result.Hits {
		out.Results[i] = raw
		if len(out.Samples) < httpx.MaxSamples {
			out.Samples = append(out.Samples, sample(raw))
		}
	}
	return out, nil
}

// sampleHit is the part of a hit a sample line shows.
type sampleHit struct {
	Host *struct {
		Resource struct {
			IP               string `json:"ip"`
			AutonomousSystem *struct {
				Name string `json:"name"`
			} `json:"autonomous_system"`
		} `json:"resource"`
		MatchedServices []struct {
			Port              int    `json:"port"`
			TransportProtocol string `json:"transport_protocol"`
			Protocol          string `json:"protocol"`
		} `json:"matched_services"`
	} `json:"host_v1"`
	WebProperty *struct {
		Resource struct {
			Hostname string `json:"hostname"`
			Port     int    `json:"port"`
		} `json:"resource"`
	} `json:"webproperty_v1"`
	Certificate *struct {
		Resource struct {
			FingerprintSHA256 string `json:"fingerprint_sha256"`
		} `json:"resource"`
	} `json:"certificate_v1"`
}

// sample is one line for a hit: a host's IP with its matched services and network, a web property's
// hostname:port, or a certificate's fingerprint.
func sample(raw json.RawMessage) domain.ResultSample {
	var h sampleHit
	_ = json.Unmarshal(raw, &h) // a broken Result still gets stored; extraction reports it
	switch {
	case h.Host != nil:
		var parts []string
		for _, s := range h.Host.MatchedServices {
			service := strconv.Itoa(s.Port) + "/" + strings.ToLower(s.TransportProtocol)
			if s.Protocol != "" {
				service += " " + s.Protocol
			}
			parts = append(parts, service)
		}
		if as := h.Host.Resource.AutonomousSystem; as != nil && as.Name != "" {
			parts = append(parts, as.Name)
		}
		return domain.ResultSample{Indicator: h.Host.Resource.IP, Context: strings.Join(parts, " · ")}
	case h.WebProperty != nil:
		r := h.WebProperty.Resource
		indicator := r.Hostname
		if r.Port != 0 {
			indicator += ":" + strconv.Itoa(r.Port)
		}
		return domain.ResultSample{Indicator: indicator, Context: "web property"}
	case h.Certificate != nil:
		return domain.ResultSample{Indicator: h.Certificate.Resource.FingerprintSHA256, Context: "certificate"}
	}
	return domain.ResultSample{}
}
