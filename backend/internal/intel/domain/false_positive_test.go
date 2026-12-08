package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckMarkRequest(t *testing.T) {
	ip := Observable{Type: IP, Value: "198.51.100.7"}
	r, err := CheckMarkRequest(MarkRequest{Observables: []Observable{ip, ip}, Reason: "cdn", Note: "  shared host "})
	if err != nil || len(r.Observables) != 1 || r.Scope != ScopeQuery || r.Note != "shared host" {
		t.Errorf("defaults and trimming: %+v %v", r, err)
	}
	for name, c := range map[string]struct {
		r     MarkRequest
		field string
	}{
		"no Observables": {MarkRequest{Reason: "cdn"}, "/observables"},
		"bad type": {
			MarkRequest{Observables: []Observable{{Type: "email", Value: "x"}}, Reason: "cdn"},
			"/observables",
		},
		"empty value": {MarkRequest{Observables: []Observable{{Type: IP}}, Reason: "cdn"}, "/observables"},
		"bad reason":  {MarkRequest{Observables: []Observable{ip}, Reason: "boring"}, "/reason"},
		"bad scope":   {MarkRequest{Observables: []Observable{ip}, Reason: "cdn", Scope: "world"}, "/scope"},
		"long note": {
			MarkRequest{Observables: []Observable{ip}, Reason: "cdn", Note: strings.Repeat("x", 1001)},
			"/note",
		},
	} {
		_, err := CheckMarkRequest(c.r)
		var e InvalidFieldError
		if !errors.As(err, &e) || e.Field != c.field {
			t.Errorf("%s: %v, want %s", name, err, c.field)
		}
	}
}

func TestApplyingMarks(t *testing.T) {
	ip := Observable{Type: IP, Value: "198.51.100.7"}
	marks := []Mark{
		{Scope: ScopeQuery, QueryID: "q1", Observable: ip, Reason: "cdn"},
		{Scope: ScopeOrg, Observable: ip, Reason: "honeypot"},
		{Scope: ScopeQuery, QueryID: "q2", Observable: Observable{Type: IP, Value: "198.51.100.8"}, Reason: "other"},
	}
	got := ApplyingMarks(marks, "q1")
	if len(got) != 1 || got[Key(IP, "198.51.100.7")].Scope != ScopeOrg {
		t.Errorf("the Organization's mark wins; other Queries' marks do not apply: %+v", got)
	}
}
