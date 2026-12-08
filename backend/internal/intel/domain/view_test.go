package domain

import (
	"slices"
	"testing"
)

func TestViewFacts(t *testing.T) {
	v := ViewFacts{Members: []ViewMember{
		{QueryID: "a", TrackedTypes: []string{"port", "ip"}},
		{QueryID: "b", TrackedTypes: []string{"hash"}},
	}}
	if got := v.TrackedTypes(); !slices.Equal(got, []ObservableType{IP, Hash, Port}) {
		t.Errorf("union of Tracked Observable types, in type order: %v", got)
	}
	if got := v.QueryIDs(); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("QueryIDs: %v", got)
	}
	if OverlapPct(0, 0) != 0 || OverlapPct(3, 1) != 33 || OverlapPct(8, 1) != 13 || OverlapPct(2, 2) != 100 {
		t.Error("OverlapPct rounds the share")
	}
	if _, err := ParseViewFound("several,maybe"); err == nil {
		t.Error("unknown Found by choice")
	}
}
