package domain

import (
	"errors"
	"testing"
)

func TestCheckChannel(t *testing.T) {
	for name, c := range map[string]struct {
		in         Channel
		wantTarget string
		wantField  string
	}{
		"email": {
			Channel{Name: " SOC ", Kind: Email, Target: " soc@example.org "},
			"soc@example.org",
			"",
		},
		"slack adds #":  {Channel{Name: "CTI", Kind: Slack, Target: "cti-alerts"}, "#cti-alerts", ""},
		"slack keeps #": {Channel{Name: "CTI", Kind: Slack, Target: "#cti-alerts"}, "#cti-alerts", ""},
		"mattermost": {
			Channel{Name: "MM", Kind: Mattermost, Target: "4xp9fdt7pbgium38k5k6w95oqr"},
			"4xp9fdt7pbgium38k5k6w95oqr",
			"",
		},
		"no name":             {Channel{Name: " ", Kind: Email, Target: "a@b.co"}, "", "/name"},
		"bad email":           {Channel{Name: "x", Kind: Email, Target: "not an address"}, "", "/target"},
		"slack with spaces":   {Channel{Name: "x", Kind: Slack, Target: "CTI Alerts"}, "", "/target"},
		"short mattermost id": {Channel{Name: "x", Kind: Mattermost, Target: "abc"}, "", "/target"},
		"unknown kind":        {Channel{Name: "x", Kind: "teams", Target: "x"}, "", "/kind"},
	} {
		got, err := CheckChannel(c.in)
		if c.wantField != "" {
			var e InvalidFieldError
			if !errors.As(err, &e) || e.Field != c.wantField {
				t.Errorf("%s: %v, want %s", name, err, c.wantField)
			}
			continue
		}
		if err != nil || got.Target != c.wantTarget {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	if got, _ := CheckChannel(Channel{Name: " SOC ", Kind: Email, Target: "soc@example.org"}); got.Name != "SOC" {
		t.Errorf("name trimmed: %q", got.Name)
	}
}
