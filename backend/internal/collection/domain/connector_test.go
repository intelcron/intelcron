package domain

import (
	"net/url"
	"testing"
)

func TestCatalog(t *testing.T) {
	catalog := Catalog()
	want := []ConnectorID{Shodan, Censys, URLScan, VirusTotal}
	if len(catalog) != len(want) {
		t.Fatalf("catalog has %d Connectors, want %d", len(catalog), len(want))
	}
	for i, c := range catalog {
		if c.ID != want[i] {
			t.Errorf("catalog[%d] = %s, want %s (display order)", i, c.ID, want[i])
		}
		if c.Name == "" || c.Description == "" || c.QuotaUnit.Singular == "" || c.QuotaUnit.Plural == "" {
			t.Errorf("%s: missing name, description or quota unit", c.ID)
		}
		if c.QuotaUnit.Period != PerMonth && c.QuotaUnit.Period != PerDay {
			t.Errorf("%s: quota period %q", c.ID, c.QuotaUnit.Period)
		}
		for _, link := range []string{c.Website, c.StatusURL} {
			if link == "" {
				continue
			}
			if u, err := url.Parse(link); err != nil || u.Scheme != "https" || u.Host == "" {
				t.Errorf("%s: link %q is not an absolute https URL", c.ID, link)
			}
		}
		if c.Website == "" {
			t.Errorf("%s: no website", c.ID)
		}
	}
	catalog[0].Name = "changed"
	if Catalog()[0].Name != "Shodan" {
		t.Error("Catalog must return a fresh slice")
	}
}
