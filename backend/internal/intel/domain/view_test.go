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

func TestTrackedKeys(t *testing.T) {
	members := []ViewMember{
		{QueryID: "q2", TrackedTypes: []string{"url", "domain"}},
		{QueryID: "q1", TrackedTypes: []string{"ip"}},
	}
	keys := MemberTrackedKeys(members)
	if want := []string{"q1:ip", "q2:domain", "q2:url"}; !slices.Equal(keys, want) {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
	set := map[string]bool{}
	for _, k := range keys {
		set[k] = true
	}
	for _, c := range []struct {
		found []string
		typ   ObservableType
		want  bool
	}{
		{[]string{"q1"}, IP, true},
		{[]string{"q1"}, URL, false}, // q2 tracks URL, but did not find it
		{[]string{"q1", "q2"}, URL, true},
		{nil, IP, false},
	} {
		if got := TrackedByAny(set, c.found, c.typ); got != c.want {
			t.Errorf("TrackedByAny(%v, %s) = %v", c.found, c.typ, got)
		}
	}
	if got := TrackedKeys(nil); got == nil || len(got) != 0 {
		t.Errorf("no Queries: %#v, want an empty list", got)
	}
}
