package domain

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// ErrNotFound reports that the Query, Unified view or Observable is not in the Organization.
var ErrNotFound = errors.New("not found")

// InvalidFieldError says which input field is not accepted (Field is a JSON Pointer, e.g. "/sort").
type InvalidFieldError struct{ Field, Reason string }

func (e InvalidFieldError) Error() string { return e.Reason }

// LastSeen buckets of the Observables tab: seen in the last 24 hours, 1–7 days ago, 7–30 days ago, or earlier.
const (
	LastSeen24h   = "24h"
	LastSeen7d    = "7d"
	LastSeen30d   = "30d"
	LastSeenOlder = "older"
)

// LastSeenBuckets lists the buckets in display order.
var LastSeenBuckets = []string{LastSeen24h, LastSeen7d, LastSeen30d, LastSeenOlder}

// LastSeenBounds returns the earliest last-seen time of the 24h, 7d and 30d buckets (older is before the last).
func LastSeenBounds(now time.Time) (day, week, month time.Time) {
	return now.Add(-24 * time.Hour), now.Add(-7 * 24 * time.Hour), now.Add(-30 * 24 * time.Hour)
}

// Observable sort fields of the Observables tab.
var observableSortFields = []string{"observable", "type", "firstSeen", "lastSeen", "timesSeen"}

// ObservableListFilter is a checked request for a page of a Query's Observables.
type ObservableListFilter struct {
	// Types are the Observable types to list (after the tracked/all choice); never empty when listing.
	Types      []ObservableType
	LastSeen   []string
	Search     string
	SortField  string // one of observableSortFields
	Descending bool
	Limit      int
	Offset     int
	Now        time.Time
	FP         FPFilter
	// AssetMatch lists only Observables that match an Asset (ADR-0021).
	AssetMatch bool
}

// ParseObservableTypes parses comma-separated Observable types; unknown ones are an error on field.
func ParseObservableTypes(csv, field string) ([]ObservableType, error) {
	var out []ObservableType
	for _, v := range splitCSV(csv) {
		t := ObservableType(v)
		if !slices.Contains(ObservableTypes, t) {
			return nil, InvalidFieldError{Field: field, Reason: "Unknown Observable type " + v + "."}
		}
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out, nil
}

// ParseLastSeen parses comma-separated Last seen buckets.
func ParseLastSeen(csv string) ([]string, error) {
	var out []string
	for _, v := range splitCSV(csv) {
		if !slices.Contains(LastSeenBuckets, v) {
			return nil, InvalidFieldError{Field: "/lastSeen", Reason: "Use 24h, 7d, 30d or older."}
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, nil
}

// ParseObservableSort parses "field.asc|desc" for a Query's Observables; empty is firstSeen.desc (the newest first, so
// the Observables of a New hit Alert lead the list).
func ParseObservableSort(s string) (field string, desc bool, err error) {
	if s == "" {
		return "firstSeen", true, nil
	}
	f, dir, ok := strings.Cut(s, ".")
	if !ok || !slices.Contains(observableSortFields, f) || (dir != "asc" && dir != "desc") {
		return "", false, InvalidFieldError{
			Field:  "/sort",
			Reason: "Sort by observable, type, firstSeen, lastSeen or timesSeen, with .asc or .desc.",
		}
	}
	return f, dir == "desc", nil
}

func splitCSV(s string) []string {
	var out []string
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// "Found in" buckets of the Observables overview: how many Queries found an Observable.
const (
	Found1       = "1"
	Found2to3    = "2-3"
	Found4OrMore = "4+"
)

// FoundBuckets lists the buckets in display order.
var FoundBuckets = []string{Found1, Found2to3, Found4OrMore}

// Connectors that can have Queries (the collection context's catalog).
var Connectors = []string{"shodan", "censys", "urlscan", "virustotal"}

// orgSortFields of the Observables overview.
var orgSortFields = []string{"observable", "type", "queries", "firstSeen", "lastSeen"}

// OrgObservableFilter is a checked request for a page of the Organization's Observables. QueriesAny lists the Query id
// sets an Observable must hit (one per Connector or Label filter, AND between sets); a nil list means no filter.
type OrgObservableFilter struct {
	Types      []ObservableType
	LastSeen   []string
	Found      []string
	QueriesAny [][]string
	FP         FPFilter
	// AssetMatch lists only Observables that match an Asset (ADR-0021) and whose type a Query that found them tracks
	// (by TrackedKeys).
	AssetMatch  bool
	TrackedKeys []string
	// SkipTotal: the caller knows the total (from the facets), so the list does not count.
	SkipTotal  bool
	Search     string
	SortField  string
	Descending bool
	Limit      int
	Offset     int
	Now        time.Time
}

// ParseFound parses comma-separated "Found in" buckets.
func ParseFound(csv string) ([]string, error) {
	return parseChoices(csv, FoundBuckets, "/found", "Use 1, 2-3 or 4+.")
}

// ParseConnectors parses comma-separated Connector ids.
func ParseConnectors(csv string) ([]string, error) {
	return parseChoices(csv, Connectors, "/connector", "Use shodan, censys, urlscan or virustotal.")
}

// ParseLabels splits comma-separated Labels (any text; unknown Labels simply match nothing).
func ParseLabels(csv string) []string {
	var out []string
	for _, v := range splitCSV(csv) {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// ParseOrgSort parses "field.asc|desc" for the Observables overview; empty is lastSeen.desc.
func ParseOrgSort(s string) (field string, desc bool, err error) {
	if s == "" {
		return "lastSeen", true, nil
	}
	f, dir, ok := strings.Cut(s, ".")
	if !ok || !slices.Contains(orgSortFields, f) || (dir != "asc" && dir != "desc") {
		return "", false, InvalidFieldError{
			Field:  "/sort",
			Reason: "Sort by observable, type, queries, firstSeen or lastSeen, with .asc or .desc.",
		}
	}
	return f, dir == "desc", nil
}

func parseChoices(csv string, allowed []string, field, reason string) ([]string, error) {
	var out []string
	for _, v := range splitCSV(csv) {
		if !slices.Contains(allowed, v) {
			return nil, InvalidFieldError{Field: field, Reason: reason}
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, nil
}

// AssetFilterMatch is the asset filter's one value: only Observables that match an Asset.
const AssetFilterMatch = "match"

// ParseAssetFilter parses the asset filter: "" for every Observable, "match" for those that match an Asset.
func ParseAssetFilter(s string) (bool, error) {
	switch s {
	case "":
		return false, nil
	case AssetFilterMatch:
		return true, nil
	}
	return false, InvalidFieldError{Field: "/asset", Reason: "Use match, or leave it out."}
}

// MatchingAsset is an Asset an Observable matches (the alerting context's Assets, docs/PRODUCT.md: Asset).
type MatchingAsset struct {
	ID, Type, Value, Organization string
	Silenced                      bool
}
