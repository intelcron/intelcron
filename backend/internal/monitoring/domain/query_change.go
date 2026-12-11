package domain

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
)

// ErrVersionMismatch reports that the Query changed since the version the change is based on (ETag / If-Match,
// ADR-0009).
var ErrVersionMismatch = errors.New("the Query was changed meanwhile")

// Version identifies a Query's state for optimistic concurrency: its last change, in microseconds (the
// precision PostgreSQL stores).
func (q Query) Version() string {
	return strconv.FormatInt(q.UpdatedAt.UnixMicro(), 10)
}

// QueryChange holds the fields to change; nil fields stay as they are. The Connector cannot change: Results
// and Observables depend on it (docs/PRODUCT.md: Query).
type QueryChange struct {
	Name, QueryString *string
	Description       *string
	Schedule          *Schedule
	TrackedTypes      *[]string
	Labels            *[]string
	FolderID          *string // "" moves the Query to the top level
	MaxResults        *int
	Status            *Status
	Confidence        *Confidence
	TLP               *TLP
}

// ApplyChange returns q with the change applied and checked with the same rules as a new Query. The next Run
// follows a changed Schedule; resuming clears it, so the Query runs at its next Schedule time without a
// catch-up for the paused period (docs/PRODUCT.md: Schedule).
func ApplyChange(q Query, c QueryChange, now time.Time) (Query, error) {
	out := q
	out.TrackedTypes, out.Labels = slices.Clone(q.TrackedTypes), slices.Clone(q.Labels)
	if c.Name != nil {
		out.Name = *c.Name
	}
	if c.Description != nil {
		out.Description = *c.Description
	}
	if c.QueryString != nil {
		out.QueryString = *c.QueryString
	}
	if c.Schedule != nil {
		out.Schedule = *c.Schedule
	}
	if c.TrackedTypes != nil {
		out.TrackedTypes = *c.TrackedTypes
	}
	if c.Labels != nil {
		out.Labels = *c.Labels
	}
	if c.FolderID != nil {
		out.FolderID = *c.FolderID
	}
	if c.MaxResults != nil {
		out.MaxResults = *c.MaxResults
		if out.MaxResults == 0 {
			return q, InvalidFieldError{"/maxResults", fmt.Sprintf("Max results is between 1 and %d.", MaxMaxResults)}
		}
	}
	if c.Confidence != nil {
		if *c.Confidence == "" {
			return q, InvalidFieldError{"/confidence", "Choose low, medium or high."}
		}
		out.Confidence = *c.Confidence
	}
	if c.TLP != nil {
		if *c.TLP == "" {
			return q, InvalidFieldError{"/tlp", "Choose clear, green, amber, amber-strict or red."}
		}
		out.TLP = *c.TLP
	}
	if c.Status != nil {
		out.Status = *c.Status
		if out.Status == "" {
			return q, InvalidFieldError{"/status", "Choose active or paused."}
		}
	}
	out, err := CheckNewQuery(out)
	if err != nil {
		return q, err
	}
	scheduleChanged := out.Schedule != q.Schedule
	resumed := q.Status == Paused && out.Status == Active
	switch {
	case out.Status != Active:
		// paused: the scheduler skips it; the time is cleared on resume
	case resumed:
		out.NextRunAt = nil
	case scheduleChanged:
		out.NextRunAt = NextRunTime(out.Schedule, out.ID, now)
	}
	return out, nil
}
