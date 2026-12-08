package domain

import (
	"errors"
	"testing"
)

func TestCheckAlertRule(t *testing.T) {
	tracked := []string{"ip", "port"}
	base := AlertRule{ChannelID: "c1"}
	with := func(r AlertRule) AlertRule { r.ChannelID = base.ChannelID; return r }

	// New hit: a subset of the tracked types, in their order; other fields are dropped.
	r, err := CheckAlertRule(
		with(
			AlertRule{
				Type:        NewHit,
				NewHitTypes: []string{"port", "ip", "port"},
				Sensitivity: "high",
				Volume:      &Volume{},
			},
		),
		tracked,
	)
	if err != nil || len(r.NewHitTypes) != 2 || r.NewHitTypes[0] != "ip" || r.Sensitivity != "" || r.Volume != nil {
		t.Errorf("new hit: %+v %v", r, err)
	}
	// Anomaly defaults to medium; Asset hit needs nothing.
	if r, err := CheckAlertRule(with(AlertRule{Type: Anomaly}), tracked); err != nil || r.Sensitivity != "medium" {
		t.Errorf("anomaly: %+v %v", r, err)
	}
	if _, err := CheckAlertRule(with(AlertRule{Type: AssetHit}), tracked); err != nil {
		t.Errorf("asset hit: %v", err)
	}
	if r, err := CheckAlertRule(
		with(AlertRule{Type: VolumeChange, Volume: &Volume{Direction: "either", Unit: "count", Threshold: 500}}),
		tracked,
	); err != nil ||
		r.Volume.Threshold != 500 {
		t.Errorf("volume: %+v %v", r, err)
	}

	for name, c := range map[string]struct {
		rule  AlertRule
		field string
	}{
		"unknown type":      {with(AlertRule{Type: "max-results"}), "/type"},
		"no Channel":        {AlertRule{Type: AssetHit}, "/channelId"},
		"untracked new hit": {with(AlertRule{Type: NewHit, NewHitTypes: []string{"hash"}}), "/newHitTypes"},
		"no volume":         {with(AlertRule{Type: VolumeChange}), "/volume"},
		"bad direction": {
			with(AlertRule{Type: VolumeChange, Volume: &Volume{Direction: "up", Unit: "pct", Threshold: 5}}),
			"/volume/direction",
		},
		"zero threshold": {
			with(AlertRule{Type: VolumeChange, Volume: &Volume{Direction: "increase", Unit: "pct", Threshold: 0}}),
			"/volume/threshold",
		},
		"drop over 99%": {
			with(AlertRule{Type: VolumeChange, Volume: &Volume{Direction: "decrease", Unit: "pct", Threshold: 100}}),
			"/volume/threshold",
		},
		"bad sensitivity": {with(AlertRule{Type: Anomaly, Sensitivity: "extreme"}), "/sensitivity"},
	} {
		_, err := CheckAlertRule(c.rule, tracked)
		var e InvalidFieldError
		if !errors.As(err, &e) || e.Field != c.field {
			t.Errorf("%s: %v, want %s", name, err, c.field)
		}
	}

	// A change of type keeps only the new type's fields.
	vol := AlertRule{
		Type:      VolumeChange,
		ChannelID: "c1",
		Volume:    &Volume{Direction: "increase", Unit: "pct", Threshold: 50},
	}
	anomaly := Anomaly
	if r, err := ApplyAlertRuleChange(vol, AlertRuleChange{Type: &anomaly}, tracked); err != nil || r.Volume != nil ||
		r.Sensitivity != "medium" {
		t.Errorf("volume → anomaly: %+v %v", r, err)
	}
}
