package domain

import (
	"errors"
	"testing"
	"time"
)

func TestCheckEvent(t *testing.T) {
	now := time.Date(2026, 11, 28, 15, 0, 30, 0, time.UTC)
	ok := Event{
		Name:     " NCSC advisory ",
		At:       time.Date(2026, 11, 28, 9, 15, 0, 0, time.UTC),
		Category: Advisory,
		URL:      " https://advisories.ncsc.nl/ ",
	}
	e, err := CheckEvent(ok, now)
	if err != nil || e.Name != "NCSC advisory" || e.URL != "https://advisories.ncsc.nl/" {
		t.Errorf("valid Event (earlier today): %+v %v", e, err)
	}
	// To the minute: seconds are dropped, so later in the current minute still counts as now; the time is kept
	// in UTC.
	amsterdam := time.FixedZone("CET", 60*60)
	e, err = CheckEvent(Event{Name: "x", At: now.Add(20 * time.Second).In(amsterdam), Category: OtherEvent}, now)
	want := time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)
	if err != nil || !e.At.Equal(want) || e.At.Location() != time.UTC {
		t.Errorf("this minute: %v %v, want %v", e.At, err, want)
	}
	for name, c := range map[string]struct {
		change func(*Event)
		field  string
	}{
		"no name":       {func(e *Event) { e.Name = " " }, "/name"},
		"next minute":   {func(e *Event) { e.At = now.Add(30 * time.Second) }, "/date"},
		"later today":   {func(e *Event) { e.At = now.Add(2 * time.Hour) }, "/date"},
		"no date":       {func(e *Event) { e.At = time.Time{} }, "/date"},
		"category":      {func(e *Event) { e.Category = "rumour" }, "/category"},
		"ftp link":      {func(e *Event) { e.URL = "ftp://example.org/x" }, "/url"},
		"not a link":    {func(e *Event) { e.URL = "advisory 12" }, "/url"},
		"note too long": {func(e *Event) { e.Note = string(make([]byte, 2001)) }, "/note"},
	} {
		e := ok
		c.change(&e)
		_, err := CheckEvent(e, now)
		var invalid InvalidFieldError
		if !errors.As(err, &invalid) || invalid.Field != c.field {
			t.Errorf("%s: %v, want %s", name, err, c.field)
		}
	}
}

func TestExposureOf(t *testing.T) {
	if e := ExposureOf(3, 100, 2, 58); e == nil || e.Pct != -42 || e.Before != 100 || e.After != 58 {
		t.Errorf("drop: %+v", e)
	}
	if ExposureOf(0, 0, 2, 58) != nil || ExposureOf(3, 100, 0, 0) != nil {
		t.Error("a side without complete Runs has no exposure change")
	}
	if e := ExposureOf(2, 0, 2, 0); e == nil || e.Pct != 0 {
		t.Errorf("zero to zero: %+v", e)
	}
	if ExposureOf(2, 0, 2, 5) != nil {
		t.Error("from zero Results there is no percentage")
	}
}
