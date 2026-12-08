package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Connectors a Query can target (docs/PRODUCT.md, Scope: 4 Connectors).
var Connectors = []string{"shodan", "censys", "urlscan", "virustotal"}

// Observable types (docs/PRODUCT.md: Observable) and the Tracked Observable types each Connector starts with.
var (
	ObservableTypes     = []string{"ip", "domain", "url", "hash", "asn", "port"}
	DefaultTrackedTypes = map[string][]string{
		"shodan": {"ip", "port"}, "censys": {"ip", "port"}, "urlscan": {"url", "domain"}, "virustotal": {"hash"},
	}
)

// Status is a Query's status: paused Queries do not run.
type Status string

// The Status values.
const (
	Active Status = "active"
	Paused Status = "paused"
)

// Limits on Query fields.
const (
	MaxNameLength        = 200
	MaxQueryStringLength = 2000
	// MaxDescriptionLength applies to the description of a Query and of a Unified view.
	MaxDescriptionLength = 2000
	MaxLabels            = 20
	MaxLabelLength       = 50
	MaxFolderNameLength  = 100
	// Max results per Run (docs/PRODUCT.md: Max results).
	DefaultMaxResults = 100
	MaxMaxResults     = 10000
)

// Query is the primary object: a saved search on one Connector with its Schedule (docs/PRODUCT.md: Query).
type Query struct {
	ID         string
	OrgID      string
	AuthorID   string
	AuthorName string
	Name       string
	// Description is optional plain text from the author; line breaks are kept, empty when there is none.
	Description  string
	Connector    string
	QueryString  string
	Schedule     Schedule
	TrackedTypes []string
	Labels       []string
	FolderID     string
	Status       Status
	// MaxResults caps the Results one Run fetches (docs/PRODUCT.md: Max results).
	MaxResults int
	// Confidence and TLP are labels for the analyst (docs/PRODUCT.md); they do not affect Runs.
	Confidence Confidence
	TLP        TLP
	// NextRunAt is when the scheduler queues the next Run (nil when paused or not scheduled yet).
	NextRunAt *time.Time
	// LastRunAt is when its last Run ended, succeeded or failed (nil when none has); skipped Runs do not count.
	LastRunAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Confidence is how much the analyst trusts a Query's hits (docs/PRODUCT.md: Confidence).
type Confidence string

// The Confidence values; Medium is the default.
const (
	ConfidenceLow    Confidence = "low"
	ConfidenceMedium Confidence = "medium"
	ConfidenceHigh   Confidence = "high"
)

// TLP is a Traffic Light Protocol 2.0 label (docs/PRODUCT.md: TLP marking).
type TLP string

// The TLP labels; TLP:AMBER is the default.
const (
	TLPClear       TLP = "clear"
	TLPGreen       TLP = "green"
	TLPAmber       TLP = "amber"
	TLPAmberStrict TLP = "amber-strict"
	TLPRed         TLP = "red"
)

// Folder is an Organization-wide, nestable grouping of Queries (docs/PRODUCT.md: Folder).
type Folder struct {
	ID        string
	OrgID     string
	ParentID  string
	Name      string
	CreatedAt time.Time
}

// Errors of Queries and Folders.
var (
	ErrNotFound        = errors.New("not found")
	ErrFolderNameTaken = errors.New("a Folder with this name already exists here")
)

// InvalidFieldError says which input field is not accepted (Field is a JSON Pointer, e.g. "/name").
type InvalidFieldError struct{ Field, Reason string }

func (e InvalidFieldError) Error() string { return e.Reason }

// CheckNewQuery validates and normalizes a new Query's fields: trims text, applies the Connector's default
// Tracked Observable types when none are given, and de-duplicates Labels (case-insensitive, first spelling kept).
func CheckNewQuery(q Query) (Query, error) {
	q.Name = strings.TrimSpace(q.Name)
	q.QueryString = strings.TrimSpace(q.QueryString)
	switch {
	case q.Name == "":
		return q, InvalidFieldError{"/name", "Enter a name."}
	case utf8.RuneCountInString(q.Name) > MaxNameLength:
		return q, InvalidFieldError{"/name", fmt.Sprintf("A name has at most %d characters.", MaxNameLength)}
	case !slices.Contains(Connectors, q.Connector):
		return q, InvalidFieldError{"/connector", "Choose Shodan, Censys, urlscan or VirusTotal."}
	case q.QueryString == "":
		return q, InvalidFieldError{"/query", "Enter a query string."}
	case utf8.RuneCountInString(q.QueryString) > MaxQueryStringLength:
		return q, InvalidFieldError{
			"/query",
			fmt.Sprintf("A query string has at most %d characters.", MaxQueryStringLength),
		}
	}
	description, err := CheckDescription(q.Description)
	if err != nil {
		return q, err
	}
	q.Description = description
	q.Schedule = q.Schedule.Normalize()
	if _, err := q.Schedule.Parse(); err != nil {
		return q, InvalidFieldError{"/schedule", err.Error()}
	}
	tracked, err := checkTrackedTypes(q.TrackedTypes, q.Connector)
	if err != nil {
		return q, err
	}
	q.TrackedTypes = tracked
	labels, err := CheckLabels(q.Labels)
	if err != nil {
		return q, err
	}
	q.Labels = labels
	if q.MaxResults == 0 {
		q.MaxResults = DefaultMaxResults
	}
	if q.MaxResults < 1 || q.MaxResults > MaxMaxResults {
		return q, InvalidFieldError{"/maxResults", fmt.Sprintf("Max results is between 1 and %d.", MaxMaxResults)}
	}
	if q.Confidence == "" {
		q.Confidence = ConfidenceMedium
	}
	if !slices.Contains([]Confidence{ConfidenceLow, ConfidenceMedium, ConfidenceHigh}, q.Confidence) {
		return q, InvalidFieldError{"/confidence", "Choose low, medium or high."}
	}
	if q.TLP == "" {
		q.TLP = TLPAmber
	}
	if !slices.Contains([]TLP{TLPClear, TLPGreen, TLPAmber, TLPAmberStrict, TLPRed}, q.TLP) {
		return q, InvalidFieldError{"/tlp", "Choose clear, green, amber, amber-strict or red."}
	}
	if q.Status == "" {
		q.Status = Active
	}
	if q.Status != Active && q.Status != Paused {
		return q, InvalidFieldError{"/status", "Choose active or paused."}
	}
	return q, nil
}

func checkTrackedTypes(types []string, connector string) ([]string, error) {
	if len(types) == 0 {
		return slices.Clone(DefaultTrackedTypes[connector]), nil
	}
	var out []string
	for _, t := range types {
		if !slices.Contains(ObservableTypes, t) {
			return nil, InvalidFieldError{"/trackedTypes", fmt.Sprintf("%q is not an Observable type.", t)}
		}
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	// Keep the display order of ObservableTypes.
	slices.SortFunc(
		out,
		func(a, b string) int { return slices.Index(ObservableTypes, a) - slices.Index(ObservableTypes, b) },
	)
	return out, nil
}

// CheckDescription normalizes an optional description of a Query or Unified view: line endings become "\n" and
// whitespace around it is trimmed (line breaks inside are kept). It is at most MaxDescriptionLength characters.
func CheckDescription(d string) (string, error) {
	d = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(d, "\r\n", "\n"), "\r", "\n"))
	if utf8.RuneCountInString(d) > MaxDescriptionLength {
		return d, InvalidFieldError{
			"/description",
			fmt.Sprintf("A description has at most %d characters.", MaxDescriptionLength),
		}
	}
	return d, nil
}

// CheckLabels trims Labels, drops empty ones and duplicates (case-insensitive), and checks the limits.
func CheckLabels(labels []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, l := range labels {
		l = strings.TrimSpace(l)
		if l == "" || seen[strings.ToLower(l)] {
			continue
		}
		if utf8.RuneCountInString(l) > MaxLabelLength {
			return nil, InvalidFieldError{"/labels", fmt.Sprintf("A Label has at most %d characters.", MaxLabelLength)}
		}
		seen[strings.ToLower(l)] = true
		out = append(out, l)
	}
	if len(out) > MaxLabels {
		return nil, InvalidFieldError{"/labels", fmt.Sprintf("A Query has at most %d Labels.", MaxLabels)}
	}
	return out, nil
}

// CheckFolderName trims a Folder name and checks it.
func CheckFolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", InvalidFieldError{"/name", "Enter a Folder name."}
	case utf8.RuneCountInString(name) > MaxFolderNameLength:
		return "", InvalidFieldError{
			"/name",
			fmt.Sprintf("A Folder name has at most %d characters.", MaxFolderNameLength),
		}
	}
	return name, nil
}
