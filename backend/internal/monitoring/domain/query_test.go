package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckNewQuery(t *testing.T) {
	q, err := CheckNewQuery(Query{
		Name: "  Danfoss AK-SM (NL) ", Connector: "shodan", QueryString: ` http.title:"Danfoss" country:NL `,
		Schedule: Schedule{Kind: SchedulePreset, Value: "daily"}, Labels: []string{" OT", "ot", "NL", ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	if q.Name != "Danfoss AK-SM (NL)" || q.QueryString != `http.title:"Danfoss" country:NL` || q.Status != Active ||
		strings.Join(
			q.TrackedTypes,
			",",
		) != "ip,port" || strings.Join(q.Labels, ",") != "OT,NL" || q.MaxResults != DefaultMaxResults {
		t.Errorf("normalized %+v", q)
	}
	q, _ = CheckNewQuery(
		Query{
			Name:         "x",
			Connector:    "urlscan",
			QueryString:  "x",
			Schedule:     Schedule{Kind: SchedulePreset, Value: "hourly"},
			TrackedTypes: []string{"url", "ip", "url"},
		},
	)
	if strings.Join(q.TrackedTypes, ",") != "ip,url" {
		t.Errorf("tracked types in display order, unique: %v", q.TrackedTypes)
	}

	valid := Query{
		Name:        "x",
		Connector:   "shodan",
		QueryString: "port:22",
		Schedule:    Schedule{Kind: SchedulePreset, Value: "daily"},
	}
	for field, change := range map[string]func(q *Query){
		"/name":         func(q *Query) { q.Name = " " },
		"/connector":    func(q *Query) { q.Connector = "google" },
		"/query":        func(q *Query) { q.QueryString = strings.Repeat("x", MaxQueryStringLength+1) },
		"/schedule":     func(q *Query) { q.Schedule = Schedule{Kind: ScheduleCron, Value: "61 * * * *"} },
		"/trackedTypes": func(q *Query) { q.TrackedTypes = []string{"email"} },
		"/labels":       func(q *Query) { q.Labels = []string{strings.Repeat("l", MaxLabelLength+1)} },
		"/status":       func(q *Query) { q.Status = "running" },
		"/maxResults":   func(q *Query) { q.MaxResults = MaxMaxResults + 1 },
	} {
		bad := valid
		change(&bad)
		var invalid InvalidFieldError
		if _, err := CheckNewQuery(bad); !errors.As(err, &invalid) || invalid.Field != field {
			t.Errorf("%s: %v", field, err)
		}
	}
}

func TestCheckDescription(t *testing.T) {
	for in, want := range map[string]string{
		"":                          "",
		"  \n ":                     "",
		" Exposed PLCs\r\n\nin NL ": "Exposed PLCs\n\nin NL",
		"a\rb":                      "a\nb",
		strings.Repeat("é", MaxDescriptionLength): strings.Repeat("é", MaxDescriptionLength),
	} {
		if got, err := CheckDescription(in); err != nil || got != want {
			t.Errorf("CheckDescription(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	var invalid InvalidFieldError
	_, err := CheckDescription(strings.Repeat("d", MaxDescriptionLength+1))
	if !errors.As(err, &invalid) || invalid.Field != "/description" {
		t.Errorf("too long: %v", err)
	}
	q := Query{Name: "S7", Connector: "shodan", QueryString: "port:102", Description: " PLCs \r\n"}
	q.Schedule = Schedule{Kind: SchedulePreset, Value: "daily"}
	if got, err := CheckNewQuery(q); err != nil || got.Description != "PLCs" {
		t.Errorf("CheckNewQuery trims the description: %q %v", got.Description, err)
	}
}

func TestCheckFolderName(t *testing.T) {
	if n, err := CheckFolderName("  OT Devices "); n != "OT Devices" || err != nil {
		t.Errorf("%q %v", n, err)
	}
	if _, err := CheckFolderName(" "); err == nil {
		t.Error("empty name: want an error")
	}
}
