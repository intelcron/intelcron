package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// FPScope is what a False positive mark applies to: one Query, or the whole Organization.
type FPScope string

// The FPScope values.
const (
	ScopeQuery FPScope = "query"
	ScopeOrg   FPScope = "org"
)

// FPReason says why an Observable is not a real hit (docs/PRODUCT.md: False positive).
type FPReason string

// FPReasons lists the reasons in display order.
var FPReasons = []FPReason{"honeypot", "own-infra", "cdn", "not-target", "other"}

// Limits on marks.
const (
	MaxMarksPerRequest       = 500
	MaxObservableValueLength = 2048
	MaxFPNoteLength          = 1000
)

// Mark is a User's False positive mark on an Observable.
type Mark struct {
	Scope      FPScope
	QueryID    string // ScopeQuery only
	Observable Observable
	Reason     FPReason
	Note       string
	By         string // user id
	ByName     string
	At         time.Time
}

// MarkChange is one change to a mark as ClickHouse stores it (ADR-0012): no personal data. The newest Version
// per (Organization, Observable, Query) is the mark's current state.
type MarkChange struct {
	OrgID      string
	Observable Observable
	QueryID    string   // empty: the mark is for the whole Organization
	Reason     FPReason // empty when Removed
	Removed    bool
	Version    time.Time
}

// MarkRequest marks several Observables at once, with one reason and note.
type MarkRequest struct {
	Observables []Observable
	Scope       FPScope
	Reason      FPReason
	Note        string
}

// QueryFacts is what intel needs to know about a Query (from monitoring's app layer, ADR-0007).
type QueryFacts struct {
	ID, AuthorID string
	TrackedTypes []string
}

// Key identifies an Observable by type and value (a unit separator keeps them apart).
func Key(t ObservableType, value string) string { return string(t) + "\x1f" + value }

// CheckObservables checks the Observables of a mark or unmark request: 1 to 500, known types, a valid value. It
// returns them normalized (NormalizeValue) and without duplicates, so a mark matches the stored Observable.
func CheckObservables(observables []Observable) ([]Observable, error) {
	if len(observables) == 0 || len(observables) > MaxMarksPerRequest {
		return nil, InvalidFieldError{"/observables", fmt.Sprintf("Choose 1 to %d Observables.", MaxMarksPerRequest)}
	}
	out := make([]Observable, 0, len(observables))
	seen := map[string]bool{}
	for _, i := range observables {
		if !slices.Contains(ObservableTypes, i.Type) {
			return nil, InvalidFieldError{"/observables", "Unknown Observable type " + string(i.Type) + "."}
		}
		if i.Value == "" {
			return nil, InvalidFieldError{"/observables", "Each Observable needs a value."}
		}
		if len(i.Value) > MaxObservableValueLength {
			return nil, InvalidFieldError{
				"/observables",
				fmt.Sprintf("An Observable value has at most %d characters.", MaxObservableValueLength),
			}
		}
		value, ok := NormalizeValue(i.Type, i.Value)
		if !ok {
			return nil, InvalidFieldError{"/observables", fmt.Sprintf("%q is not a valid %s.", i.Value, i.Type)}
		}
		i.Value = value
		if k := Key(i.Type, i.Value); !seen[k] {
			seen[k] = true
			out = append(out, i)
		}
	}
	return out, nil
}

// CheckMarkRequest checks a mark request: Observables, a scope, a reason and a note of at most 1,000 characters.
func CheckMarkRequest(r MarkRequest) (MarkRequest, error) {
	observables, err := CheckObservables(r.Observables)
	if err != nil {
		return r, err
	}
	r.Observables = observables
	if r.Scope == "" {
		r.Scope = ScopeQuery
	}
	if r.Scope != ScopeQuery && r.Scope != ScopeOrg {
		return r, InvalidFieldError{"/scope", "Choose query or org."}
	}
	if !slices.Contains(FPReasons, r.Reason) {
		return r, InvalidFieldError{"/reason", "Choose honeypot, own-infra, cdn, not-target or other."}
	}
	r.Note = strings.TrimSpace(r.Note)
	if utf8.RuneCountInString(r.Note) > MaxFPNoteLength {
		return r, InvalidFieldError{"/note", fmt.Sprintf("A note has at most %d characters.", MaxFPNoteLength)}
	}
	return r, nil
}

// ApplyingMarks returns, per Observable key, the mark that applies on a Query: the Organization's when there is one,
// else the Query's own.
func ApplyingMarks(marks []Mark, queryID string) map[string]Mark {
	out := map[string]Mark{}
	for _, m := range marks {
		k := Key(m.Observable.Type, m.Observable.Value)
		switch {
		case m.Scope == ScopeOrg:
			out[k] = m
		case m.QueryID == queryID:
			if existing, ok := out[k]; !ok || existing.Scope != ScopeOrg {
				out[k] = m
			}
		}
	}
	return out
}

// FPFilter is the False positive filter on Observable lists: hide (default), include, or only.
type FPFilter string

// The FPFilter values.
const (
	FPHide    FPFilter = "hide"
	FPInclude FPFilter = "include"
	FPOnly    FPFilter = "only"
)

// ParseFPFilter parses the fp parameter; empty is hide.
func ParseFPFilter(s string) (FPFilter, error) {
	switch FPFilter(s) {
	case "", FPHide:
		return FPHide, nil
	case FPInclude, FPOnly:
		return FPFilter(s), nil
	}
	return "", InvalidFieldError{"/fp", "Use hide, include or only."}
}
