package ports

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/collection/app/query"
	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

type store struct {
	enabled  map[domain.ConnectorID]bool
	keys     []query.KeySummary
	lastUsed map[domain.ConnectorID]time.Time
}

func (s store) ConnectorLastUsed(context.Context, string) (map[domain.ConnectorID]time.Time, error) {
	return s.lastUsed, nil
}

// counts are the Query counts per Connector the monitoring context would give.
type counts map[domain.ConnectorID]query.QueryCount

func (c counts) QueryCountsByConnector(context.Context) (map[domain.ConnectorID]query.QueryCount, error) {
	return c, nil
}

func (s store) ConnectorSettings(context.Context, string) (map[domain.ConnectorID]bool, error) {
	return s.enabled, nil
}

func (s store) APIKeySummaries(context.Context, string, string) ([]query.KeySummary, error) {
	return s.keys, nil
}

func newHTTP(s store, env map[string]string) HTTP {
	return HTTP{ListConnectorsQuery: query.ListConnectors{
		Store:   s,
		Queries: counts{domain.Shodan: {Total: 3, Active: 2}},
		Env:     func(k string) string { return env[k] },
	}}
}

func TestListConnectorsNeedsASignedInUser(t *testing.T) {
	if _, err := newHTTP(store{}, nil).ListConnectors(t.Context(), gen.ListConnectorsRequestObject{}); !errors.Is(
		err,
		auth.ErrUnauthenticated,
	) {
		t.Errorf("anonymous: err = %v, want ErrUnauthenticated", err)
	}
}

func TestListConnectorsMapsCatalogAndState(t *testing.T) {
	lastUsed := time.Date(2026, 12, 2, 9, 30, 0, 0, time.FixedZone("CET", 3600))
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{UserID: "u", OrgID: "o", Role: auth.RoleViewer})
	h := newHTTP(store{
		enabled:  map[domain.ConnectorID]bool{domain.URLScan: false},
		lastUsed: map[domain.ConnectorID]time.Time{domain.Shodan: lastUsed},
		keys: []query.KeySummary{
			{Connector: domain.Censys, Last4: "ABCD"},
			{Connector: domain.Censys, Personal: true, Last4: "WXYZ"},
			{Connector: domain.Shodan, Last4: "OLD1"}, // stored, but the environment variable wins
		},
	}, map[string]string{"SHODAN_API_KEY": "shodan-env-key-1234"})
	resp, err := h.ListConnectors(ctx, gen.ListConnectorsRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	list, ok := resp.(gen.ListConnectors200JSONResponse)
	if !ok || len(list.Items) != 4 || list.KeyStorage {
		t.Fatalf("response %T %+v", resp, list)
	}
	for _, c := range list.Items {
		if !c.ID.Valid() || !c.QuotaUnit.Period.Valid() || !c.OrganizationKey.Source.Valid() ||
			len(c.OrganizationKey.EnvVars) == 0 {
			t.Errorf("%s: id, period or key source not in the API enum, or no env var", c.ID)
		}
	}
	shodan, censys, urlscan, vt := list.Items[0], list.Items[1], list.Items[2], list.Items[3]
	if shodan.OrganizationKey.Source != gen.ConnectorOrganizationKeySourceEnv ||
		*shodan.OrganizationKey.Last4 != "1234" ||
		shodan.OrganizationKey.EnvVars[0] != "SHODAN_API_KEY" ||
		shodan.StatusURL == nil {
		t.Errorf("shodan = %+v", shodan)
	}
	if censys.OrganizationKey.Source != gen.ConnectorOrganizationKeySourceStored ||
		*censys.OrganizationKey.Last4 != "ABCD" ||
		!censys.PersonalKey.Set ||
		*censys.PersonalKey.Last4 != "WXYZ" {
		t.Errorf("censys = %+v", censys)
	}
	if shodan.Queries.Total != 3 || shodan.Queries.Active != 2 || shodan.LastUsedAt == nil ||
		!shodan.LastUsedAt.Equal(lastUsed) || shodan.LastUsedAt.Location() != time.UTC {
		t.Errorf(
			"shodan Queries %+v, last used %v: want 3 (2 active), %v in UTC",
			shodan.Queries,
			shodan.LastUsedAt,
			lastUsed,
		)
	}
	if censys.Queries.Total != 0 || censys.LastUsedAt != nil {
		t.Errorf("censys without Queries or use: %+v, %v", censys.Queries, censys.LastUsedAt)
	}
	if urlscan.Enabled || !shodan.Enabled {
		t.Error("urlscan is disabled; others are enabled by default")
	}
	if vt.OrganizationKey.Source != gen.ConnectorOrganizationKeySourceNone || vt.OrganizationKey.Last4 != nil ||
		vt.PersonalKey.Set ||
		vt.StatusURL != nil ||
		vt.QuotaUnit.Period != gen.QuotaUnitPeriodDay {
		t.Errorf("virustotal = %+v", vt)
	}
}
