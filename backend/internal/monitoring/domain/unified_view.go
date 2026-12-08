package domain

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Limits on Unified views (docs/PRODUCT.md: Unified view).
const (
	MinViewMembers    = 2
	MaxViewMembers    = 50
	MaxViewNameLength = 100
)

// UnifiedView is a named combination of member Queries showing their distinct Observables (docs/PRODUCT.md: Unified
// view).
type UnifiedView struct {
	ID, OrgID string
	Name      string
	// Description is optional plain text from the author (as a Query's); empty when there is none.
	Description string
	FolderID    string // empty: top level
	AuthorID    string
	AuthorName  string
	// Members are the member Queries by name; fewer than MinViewMembers only after a member Query was deleted.
	Members              []ViewMember
	CreatedAt, UpdatedAt time.Time
	// ObservableCounts are set in the overview list only (from intel).
	ObservableCounts *ViewObservableCounts
}

// ViewObservableCounts are a view's distinct Observables and the share found by more than one member (without False
// positives).
type ViewObservableCounts struct{ Distinct, OverlapPct int }

// ViewMember is a member Query in brief. Its Observables first seen before AddedAt count as already seen in the view.
type ViewMember struct {
	QueryID, Name, Connector string
	Status                   Status
	TrackedTypes             []string
	AddedAt                  time.Time
}

// Connectors are the distinct Connectors of the members, sorted.
func (v UnifiedView) Connectors() []string {
	out := []string{}
	for _, m := range v.Members {
		if !slices.Contains(out, m.Connector) {
			out = append(out, m.Connector)
		}
	}
	slices.Sort(out)
	return out
}

// NewUnifiedView is a request for a new Unified view.
type NewUnifiedView struct {
	Name        string
	Description string
	QueryIDs    []string
	FolderID    string // empty: top level
}

// CheckNewUnifiedView checks a new Unified view: a name of 1 to 100 characters (trimmed), an optional description
// (CheckDescription) and 2 to 50 distinct member Queries (duplicates are dropped). Whether the Queries and the Folder
// exist is checked against the store.
func CheckNewUnifiedView(v NewUnifiedView) (NewUnifiedView, error) {
	v.Name = strings.TrimSpace(v.Name)
	switch {
	case v.Name == "":
		return v, InvalidFieldError{Field: "/name", Reason: "Enter a name."}
	case utf8.RuneCountInString(v.Name) > MaxViewNameLength:
		return v, InvalidFieldError{
			Field:  "/name",
			Reason: fmt.Sprintf("A name has at most %d characters.", MaxViewNameLength),
		}
	}
	description, err := CheckDescription(v.Description)
	if err != nil {
		return v, err
	}
	v.Description = description
	ids := make([]string, 0, len(v.QueryIDs))
	for _, id := range v.QueryIDs {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	switch {
	case len(ids) < MinViewMembers:
		return v, InvalidFieldError{
			Field:  "/queryIds",
			Reason: fmt.Sprintf("Choose at least %d Queries.", MinViewMembers),
		}
	case len(ids) > MaxViewMembers:
		return v, InvalidFieldError{
			Field:  "/queryIds",
			Reason: fmt.Sprintf("Choose at most %d Queries.", MaxViewMembers),
		}
	}
	v.QueryIDs = ids
	v.FolderID = strings.TrimSpace(v.FolderID)
	return v, nil
}

// ErrTooFewMembers reports that removing the Query would leave the view with fewer than MinViewMembers
// (docs/PRODUCT.md: Unified view: removing below two is not possible).
var ErrTooFewMembers = errors.New("a Unified view needs at least 2 Queries")

// Version identifies a view's state for optimistic concurrency (ETag / If-Match, ADR-0009): its last change, in
// microseconds. Adding or removing a member is a change too.
func (v UnifiedView) Version() string {
	return strconv.FormatInt(v.UpdatedAt.UnixMicro(), 10)
}

// ViewChange renames a view, changes its description or moves it; nil fields stay as they are. FolderID "" moves it
// to the top level.
type ViewChange struct {
	Name        *string
	Description *string
	FolderID    *string
}

// Apply checks the change and returns v with it applied.
func (c ViewChange) Apply(v UnifiedView) (UnifiedView, error) {
	if c.Name != nil {
		n, err := CheckNewUnifiedView(NewUnifiedView{Name: *c.Name, QueryIDs: []string{"a", "b"}})
		if err != nil {
			return v, err
		}
		v.Name = n.Name
	}
	if c.Description != nil {
		d, err := CheckDescription(*c.Description)
		if err != nil {
			return v, err
		}
		v.Description = d
	}
	if c.FolderID != nil {
		v.FolderID = strings.TrimSpace(*c.FolderID)
	}
	return v, nil
}
