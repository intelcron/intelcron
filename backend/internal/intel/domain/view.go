package domain

import (
	"slices"
	"time"
)

// ViewMember is a member Query of a Unified view as intel needs it (from monitoring's app layer, ADR-0007).
type ViewMember struct {
	QueryID, Name, Connector string
	TrackedTypes             []string
	// AddedAt: the member's Observables first seen before then count as already seen in the view.
	AddedAt time.Time
}

// ViewFacts is a Unified view as intel needs it: its id, name and member Queries.
type ViewFacts struct {
	ID, Name string
	Members  []ViewMember
}

// TrackedTypes is the union of the members' Tracked Observable types, in ObservableTypes order (docs/PRODUCT.md:
// Tracked Observable types: a Unified view counts the union).
func (v ViewFacts) TrackedTypes() []ObservableType {
	var out []ObservableType
	for _, t := range ObservableTypes {
		for _, m := range v.Members {
			if slices.Contains(m.TrackedTypes, string(t)) {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

// QueryIDs are the members' Query ids.
func (v ViewFacts) QueryIDs() []string {
	out := make([]string, len(v.Members))
	for i, m := range v.Members {
		out[i] = m.QueryID
	}
	return out
}

// Found in a Unified view: by more than one member Query, or by one.
const (
	FoundSeveral = "several"
	FoundOne     = "one"
)

// ParseViewFound parses comma-separated Found by choices of a Unified view's Observables.
func ParseViewFound(csv string) ([]string, error) {
	return parseChoices(csv, []string{FoundSeveral, FoundOne}, "/found", "Use several or one.")
}

// ViewObservableFilter is a checked request for a page of a Unified view's Observables.
type ViewObservableFilter struct {
	// Types to list (after the tracked/all choice); never empty when listing.
	Types      []ObservableType
	Connectors []string
	Found      []string
	FP         FPFilter
	// AssetMatch lists only Observables that match an Asset (ADR-0021).
	AssetMatch bool
	Search     string
	SortField  string // one of orgSortFields
	Descending bool
	Limit      int
	Offset     int
}

// OverlapPct is the share (0–100, rounded) of distinct Observables found by more than one member.
func OverlapPct(distinct, shared int) int {
	if distinct == 0 {
		return 0
	}
	return (shared*100 + distinct/2) / distinct
}

// TrackedKey says in SQL that a Query tracks an Observable type: "<query id>:<type>". Only Observables of a Tracked
// Observable type of a Query that found them count as matching an Asset (docs/PRODUCT.md: Asset, ADR-0021).
func TrackedKey(queryID, typ string) string { return queryID + ":" + typ }

// TrackedKeys are the keys of every Tracked Observable type of each Query, by Query id.
func TrackedKeys(tracked map[string][]string) []string {
	out := []string{}
	for id, types := range tracked {
		for _, t := range types {
			out = append(out, TrackedKey(id, t))
		}
	}
	slices.Sort(out)
	return out
}

// MemberTrackedKeys are the TrackedKeys of a view's members.
func MemberTrackedKeys(members []ViewMember) []string {
	tracked := make(map[string][]string, len(members))
	for _, m := range members {
		tracked[m.QueryID] = m.TrackedTypes
	}
	return TrackedKeys(tracked)
}

// TrackedByAny tells whether one of these Queries tracks the type, by TrackedKeys.
func TrackedByAny(keys map[string]bool, queryIDs []string, t ObservableType) bool {
	for _, id := range queryIDs {
		if keys[TrackedKey(id, string(t))] {
			return true
		}
	}
	return false
}
