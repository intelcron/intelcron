package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// AlertStatus is whether an Alert still needs a look: open until the Query's author or an Admin acknowledges it.
type AlertStatus string

// The AlertStatus values.
const (
	AlertOpen         AlertStatus = "open"
	AlertAcknowledged AlertStatus = "acknowledged"
)

// ObservableRef is an Observable by type and value (the intel context owns Observables).
type ObservableRef struct {
	Type  string
	Value string
	// Ref is the Result the Observable was last seen in, for the link to its page on the platform (not stored with
	// the Alert); "" for none.
	Ref string
	// FirstSeen is when the Query first saw the Observable (Asset hit messages; not stored with the Alert); zero when
	// unknown, and for a New hit, which the Run saw first.
	FirstSeen time.Time
}

// AlertDetails are the counts a Volume change or Anomaly was judged on, or the Asset an Asset hit matched (its most
// specific matching Asset, as it was when the Alert fired: it stays readable after the Asset changes or goes).
type AlertDetails struct {
	Previous          *int     `json:"previous,omitempty"`
	Current           *int     `json:"current,omitempty"`
	ChangePct         *int     `json:"changePct,omitempty"`
	Low               *float64 `json:"low,omitempty"`
	High              *float64 `json:"high,omitempty"`
	AssetType         string   `json:"assetType,omitempty"`
	AssetValue        string   `json:"assetValue,omitempty"`
	AssetOrganization string   `json:"assetOrganization,omitempty"`
}

// hasCounts: the details of a Volume change (the previous and current Result counts).
func (d AlertDetails) hasCounts() bool { return d.Previous != nil && d.Current != nil }

// hasRange: the details of an Anomaly (the current count and the normal range).
func (d AlertDetails) hasRange() bool { return d.Current != nil && d.Low != nil && d.High != nil }

// Alert is one fired notification instance (docs/PRODUCT.md: Alert): a New hit per rule and Observable, a Volume
// change or Anomaly per rule and Run.
type Alert struct {
	ID             string
	OrgID          string
	QueryID        string
	RuleID         string
	RunID          string
	Type           RuleType
	Observable     *ObservableRef
	Details        AlertDetails
	Status         AlertStatus
	FiredAt        time.Time
	AcknowledgedBy string
	AcknowledgedAt *time.Time
	// Delivery is the message its rule sent for the Run (listings only).
	Delivery *AlertDelivery
}

// RunFacts is what evaluating a complete Run needs from the monitoring context: the Run, its Query and the Result
// counts of the Query's earlier complete Runs, newest first.
type RunFacts struct {
	RunID        string
	OrgID        string
	QueryID      string
	QueryName    string
	TLP          string // clear, green, amber, amber-strict or red
	Confidence   string // low, medium or high
	Connector    string // the Query's Connector, e.g. shodan
	TrackedTypes []string
	Complete     bool
	Results      int
	// StartedAt: when the Run started; an Asset hit needs an Asset whose value was set before.
	StartedAt  time.Time
	FinishedAt time.Time
	Previous   []int
}

// TLPLabel is the TLP 2.0 label of a Query's marking, e.g. "TLP:AMBER+STRICT"; empty for none.
func TLPLabel(tlp string) string {
	if tlp == "" {
		return ""
	}
	return "TLP:" + strings.ToUpper(strings.ReplaceAll(tlp, "-", "+"))
}

// AlertDelivery is the state of the message an Alert's rule sent for its Run.
type AlertDelivery struct {
	Status DeliveryStatus
	Error  string
}

// AlertFilter selects a page of a Query's Alerts, newest first; an empty Status means both.
type AlertFilter struct {
	Status   AlertStatus
	Page     int
	PageSize int
}

// Alert list paging (ADR-0009).
const (
	DefaultAlertPageSize = 50
	MaxAlertPageSize     = 200
)

// CheckAlertFilter fills in the defaults and checks the filter. Errors: InvalidFieldError.
func CheckAlertFilter(f AlertFilter) (AlertFilter, error) {
	knownStatus := f.Status == "" || f.Status == AlertOpen || f.Status == AlertAcknowledged
	switch {
	case !knownStatus:
		return f, InvalidFieldError{Field: "/status", Reason: "Choose open or acknowledged."}
	case f.Page < 0:
		return f, InvalidFieldError{Field: "/page", Reason: "Pages start at 1."}
	case f.PageSize < 0 || f.PageSize > MaxAlertPageSize:
		return f, InvalidFieldError{Field: "/pageSize", Reason: "Choose 1 to 200 Alerts per page."}
	}
	if f.Page == 0 {
		f.Page = 1
	}
	if f.PageSize == 0 {
		f.PageSize = DefaultAlertPageSize
	}
	return f, nil
}

// AlertPage is one page of a Query's Alerts, how many match the filter and how many are open; Names has the
// display names of the users who acknowledged them. Page and PageSize are the ones applied (defaults filled in).
type AlertPage struct {
	Items    []Alert
	Total    int
	Open     int
	Names    map[string]string
	Page     int
	PageSize int
}

// observableTypeLabels name Observable types in a summary.
var observableTypeLabels = map[string]string{
	"ip": "IP", "domain": "Domain", "url": "URL", "hash": "Hash", "asn": "ASN", "port": "Port/service",
}

// Summary says in one line what an Alert is about.
func (a Alert) Summary() string {
	switch {
	case a.Observable != nil && a.Type == AssetHit && a.Details.AssetValue != "":
		return a.Observable.Value + " (" + typeLabel(a.Observable.Type) + ") matched " +
			assetLabel(a.Details.AssetType, a.Details.AssetValue) + " of " + a.Details.AssetOrganization
	case a.Observable != nil && a.Type == AssetHit:
		return a.Observable.Value + " (" + typeLabel(a.Observable.Type) + ") matched an Asset"
	case a.Observable != nil:
		return a.Observable.Value + " (" + typeLabel(a.Observable.Type) + ") seen for the first time"
	case a.Type == VolumeChange && a.Details.hasCounts():
		verb := "rose"
		if *a.Details.Current < *a.Details.Previous {
			verb = "dropped"
		}
		change := ""
		if a.Details.ChangePct != nil {
			change = fmt.Sprintf(" (%+d%%)", *a.Details.ChangePct)
		}
		return fmt.Sprintf("Results %s from %d to %d%s since the previous Run",
			verb, *a.Details.Previous, *a.Details.Current, change)
	case a.Type == Anomaly && a.Details.hasRange():
		return fmt.Sprintf("The Result count (%d) is outside the normal range of %s–%s",
			*a.Details.Current,
			strconv.FormatFloat(*a.Details.Low, 'f', -1, 64),
			strconv.FormatFloat(*a.Details.High, 'f', -1, 64),
		)
	}
	return "Alert rule fired"
}
