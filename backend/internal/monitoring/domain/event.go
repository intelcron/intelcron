package domain

import (
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// EventCategory says what kind of real-world occurrence an Event is.
type EventCategory string

// The EventCategory values.
const (
	Vulnerability EventCategory = "vulnerability"
	Advisory      EventCategory = "advisory"
	Incident      EventCategory = "incident"
	OtherEvent    EventCategory = "other"
)

// ExposureWindow is how far before and after an Event the exposure change looks (docs/PRODUCT.md: Event).
const ExposureWindow = 7 * 24 * time.Hour

// Limits on Event fields.
const (
	MaxEventNameLength = 200
	MaxEventURLLength  = 2048
	MaxEventNoteLength = 2000
)

// Event is a real-world occurrence marked on one Query's trend chart (docs/PRODUCT.md: Event).
type Event struct {
	ID, OrgID, QueryID, Name string
	// At is when it happened, in UTC and to the minute.
	At        time.Time
	Category  EventCategory
	URL, Note string
	// Exposure compares complete Runs before and after the Event (nil when either side has none).
	Exposure             *Exposure
	CreatedAt, UpdatedAt time.Time
}

// Exposure is the average Results per complete Run in the window before and after an Event, and the change.
type Exposure struct {
	Before, After float64
	Pct           int
}

// ExposureOf works out the exposure change from the Runs on each side (nil when a side has no complete Run,
// or when nothing before it to compare with).
func ExposureOf(runsBefore int, avgBefore float64, runsAfter int, avgAfter float64) *Exposure {
	if runsBefore == 0 || runsAfter == 0 {
		return nil
	}
	e := &Exposure{Before: math.Round(avgBefore*10) / 10, After: math.Round(avgAfter*10) / 10}
	switch {
	case avgBefore > 0:
		e.Pct = int(math.Round((avgAfter - avgBefore) / avgBefore * 100))
	case avgAfter > 0:
		return nil // from no Results to some: no percentage
	}
	return e
}

// EventChange holds the fields to change; nil fields stay as they are ("" removes URL or Note).
type EventChange struct {
	Name     *string
	At       *time.Time
	Category *EventCategory
	URL      *string
	Note     *string
}

// CheckEvent trims and checks an Event: a name, a time (to the minute, in UTC) not after now, a known category,
// an optional http(s) link and an optional note.
func CheckEvent(e Event, now time.Time) (Event, error) {
	e.Name = strings.TrimSpace(e.Name)
	e.URL = strings.TrimSpace(e.URL)
	e.Note = strings.TrimSpace(e.Note)
	e.At = e.At.UTC().Truncate(time.Minute)
	switch {
	case e.Name == "":
		return e, InvalidFieldError{"/name", "Enter a name."}
	case utf8.RuneCountInString(e.Name) > MaxEventNameLength:
		return e, InvalidFieldError{"/name", fmt.Sprintf("A name has at most %d characters.", MaxEventNameLength)}
	case e.At.IsZero() || e.At.Year() < 1970:
		return e, InvalidFieldError{"/date", "Enter the date and time it happened."}
	case e.At.After(now):
		return e, InvalidFieldError{"/date", "An Event cannot be in the future."}
	case e.Category != Vulnerability && e.Category != Advisory && e.Category != Incident && e.Category != OtherEvent:
		return e, InvalidFieldError{"/category", "Choose vulnerability, advisory, incident or other."}
	case utf8.RuneCountInString(e.Note) > MaxEventNoteLength:
		return e, InvalidFieldError{"/note", fmt.Sprintf("A note has at most %d characters.", MaxEventNoteLength)}
	}
	if e.URL != "" {
		u, err := url.Parse(e.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(e.URL) > MaxEventURLLength {
			return e, InvalidFieldError{"/url", "Enter a link that starts with http:// or https://."}
		}
	}
	return e, nil
}

// ApplyEventChange returns e with the change applied and checked.
func ApplyEventChange(e Event, c EventChange, now time.Time) (Event, error) {
	if c.Name != nil {
		e.Name = *c.Name
	}
	if c.At != nil {
		e.At = *c.At
	}
	if c.Category != nil {
		e.Category = *c.Category
	}
	if c.URL != nil {
		e.URL = *c.URL
	}
	if c.Note != nil {
		e.Note = *c.Note
	}
	return CheckEvent(e, now)
}
