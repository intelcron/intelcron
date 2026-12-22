package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCheckAPIKey(t *testing.T) {
	if k, err := CheckAPIKey("  abcdEFGH1234\n"); k != "abcdEFGH1234" || err != nil {
		t.Errorf("trimmed key: %q %v", k, err)
	}
	var invalid InvalidAPIKeyError
	for _, bad := range []string{"short", "with space inside", "tab\tinside", strings.Repeat("x", MaxAPIKeyLength+1)} {
		if _, err := CheckAPIKey(bad); !errors.As(err, &invalid) {
			t.Errorf("%q: %v, want ErrInvalidAPIKey", bad, err)
		}
	}
}

func TestLast4AndAssociatedData(t *testing.T) {
	if Last4("abcdEFGH1234") != "1234" || Last4("abc") != "" {
		t.Error("Last4")
	}
	org := string(KeyAssociatedData("o1", Shodan, ""))
	personal := string(KeyAssociatedData("o1", Shodan, "u1"))
	if org == personal || !strings.Contains(personal, "|shodan|u1") {
		t.Errorf("associated data must differ per row: %q %q", org, personal)
	}
}

func TestOrgKeySourceAndEnvVars(t *testing.T) {
	if OrgKeySource(true, true) != KeyFromEnv || OrgKeySource(false, true) != KeyStored ||
		OrgKeySource(false, false) != KeyNone {
		t.Error("OrgKeySource: env wins, then stored")
	}
	want := map[ConnectorID][]string{
		Shodan:     {"SHODAN_API_KEY"},
		Censys:     {"CENSYS_CLIENT_ID", "CENSYS_CLIENT_SECRET"},
		URLScan:    {"URLSCAN_API_KEY"},
		VirusTotal: {"VIRUSTOTAL_API_KEY"},
	}
	for id, env := range want {
		if c, ok := FindConnector(id); !ok || !slices.Equal(c.EnvVars, env) {
			t.Errorf("%s: env vars %q, want %q", id, c.EnvVars, env)
		}
	}
	if _, ok := FindConnector("nope"); ok {
		t.Error("unknown Connector found")
	}
}

func TestCheckQuery(t *testing.T) {
	if q, err := CheckQuery("  " + strings.Repeat("é", MaxQueryLength) + "  "); err != nil || len([]rune(q)) != 5000 {
		t.Errorf("5,000 characters (trimmed) are allowed: %d %v", len([]rune(q)), err)
	}
	var invalid InvalidQueryError
	if _, err := CheckQuery(strings.Repeat("x", MaxQueryLength+1)); !errors.As(err, &invalid) {
		t.Errorf("5,001 characters: %v", err)
	}
	if _, err := CheckQuery("   "); !errors.As(err, &invalid) {
		t.Errorf("empty: %v", err)
	}
}
