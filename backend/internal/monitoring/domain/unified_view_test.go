package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCheckNewUnifiedView(t *testing.T) {
	ok, err := CheckNewUnifiedView(NewUnifiedView{Name: "  Danfoss in NL ", QueryIDs: []string{"a", "b", "a", " "}})
	if err != nil || ok.Name != "Danfoss in NL" || !slices.Equal(ok.QueryIDs, []string{"a", "b"}) {
		t.Fatalf("trimmed and de-duplicated: %+v %v", ok, err)
	}
	many := make([]string, MaxViewMembers+1)
	for i := range many {
		many[i] = strings.Repeat("x", i+1)
	}
	for _, c := range []struct {
		v     NewUnifiedView
		field string
	}{
		{NewUnifiedView{Name: " ", QueryIDs: []string{"a", "b"}}, "/name"},
		{NewUnifiedView{Name: strings.Repeat("n", MaxViewNameLength+1), QueryIDs: []string{"a", "b"}}, "/name"},
		{NewUnifiedView{Name: "v", QueryIDs: []string{"a", "a"}}, "/queryIds"},
		{
			NewUnifiedView{
				Name: "v", Description: strings.Repeat("d", MaxDescriptionLength+1), QueryIDs: []string{"a", "b"},
			},
			"/description",
		},
		{NewUnifiedView{Name: "v", QueryIDs: many}, "/queryIds"},
	} {
		_, err := CheckNewUnifiedView(c.v)
		var invalid InvalidFieldError
		if !errors.As(err, &invalid) || invalid.Field != c.field {
			t.Errorf("%+v: %v, want %s", c.v.Name, err, c.field)
		}
	}
}

func TestUnifiedViewConnectors(t *testing.T) {
	v := UnifiedView{Members: []ViewMember{{Connector: "shodan"}, {Connector: "censys"}, {Connector: "shodan"}}}
	if got := v.Connectors(); !slices.Equal(got, []string{"censys", "shodan"}) {
		t.Errorf("Connectors: %v", got)
	}
}

func TestViewChangeApply(t *testing.T) {
	v := UnifiedView{Name: "OT", Description: "Plants", FolderID: "f1"}
	str := func(s string) *string { return &s }
	if got, err := (ViewChange{}).Apply(
		v,
	); err != nil || got.Name != v.Name || got.Description != v.Description ||
		got.FolderID != v.FolderID {
		t.Errorf("no change: %+v %v", got, err)
	}
	got, err := (ViewChange{Name: str(" OT in NL "), Description: str(" Line 1\r\nLine 2 "), FolderID: str("")}).Apply(
		v,
	)
	if err != nil || got.Name != "OT in NL" || got.Description != "Line 1\nLine 2" || got.FolderID != "" {
		t.Errorf("rename, describe and move to the top level: %+v %v", got, err)
	}
	if got, err := (ViewChange{Description: str("")}).Apply(v); err != nil || got.Description != "" {
		t.Errorf("clear the description: %+v %v", got, err)
	}
	var invalid InvalidFieldError
	if _, err := (ViewChange{Name: str("  ")}).Apply(v); !errors.As(err, &invalid) || invalid.Field != "/name" {
		t.Errorf("empty name: %v", err)
	}
	long := str(strings.Repeat("d", MaxDescriptionLength+1))
	if _, err := (ViewChange{Description: long}).Apply(
		v,
	); !errors.As(err, &invalid) ||
		invalid.Field != "/description" {
		t.Errorf("long description: %v", err)
	}
}
