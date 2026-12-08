package domain

import (
	"errors"
	"slices"
	"strconv"
	"time"
)

// RuleType is the condition an Alert rule watches (docs/PRODUCT.md: Alert rule).
type RuleType string

// The RuleType values (docs/PRODUCT.md: Alert rule).
const (
	NewHit       RuleType = "new-hit"
	VolumeChange RuleType = "volume-change"
	Anomaly      RuleType = "anomaly"
	AssetHit     RuleType = "asset-hit"
)

// RuleTypes lists the types in display order.
var RuleTypes = []RuleType{NewHit, VolumeChange, Anomaly, AssetHit}

// Volume is a Volume change condition: the Result count rises, drops or either, by more than Threshold
// percent (Unit "pct") or Results (Unit "count") vs the previous Run.
type Volume struct {
	Direction, Unit string
	Threshold       int
}

// AlertRule is a condition on a Query that triggers Alerts, sent to one Channel.
type AlertRule struct {
	ID, OrgID, QueryID string
	Type               RuleType
	Enabled            bool
	ChannelID          string
	Channel            Channel
	// NewHitTypes narrows New hit to some of the Query's Tracked Observable types (empty = all of them).
	NewHitTypes []string
	Volume      *Volume
	Sensitivity string
	// Learning is set for an Anomaly rule that cannot fire yet (listings only).
	Learning  *Learning
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Learning is how far an Anomaly rule is: the Query's complete Runs of the AnomalyRuns it needs.
type Learning struct {
	Runs   int
	Needed int
}

// LearningFor is set while an Anomaly rule cannot fire yet: it needs AnomalyRuns complete Runs before the one it
// judges.
func LearningFor(r AlertRule, completeRuns int) *Learning {
	if r.Type != Anomaly || completeRuns >= AnomalyRuns {
		return nil
	}
	return &Learning{Runs: completeRuns, Needed: AnomalyRuns}
}

// Version identifies a rule's state for optimistic concurrency (ADR-0009: If-Match on Alert rule edits).
func (r AlertRule) Version() string {
	return strconv.FormatInt(r.UpdatedAt.UnixMicro(), 10)
}

// AlertRuleChange holds the fields to change; nil fields stay as they are.
type AlertRuleChange struct {
	Type        *RuleType
	Enabled     *bool
	ChannelID   *string
	NewHitTypes *[]string
	Volume      *Volume
	Sensitivity *string
}

// ErrVersionMismatch reports that the rule changed since the version the change is based on.
var ErrVersionMismatch = errors.New("the Alert rule was changed meanwhile")

// CheckAlertRule checks a rule against the Query's Tracked Observable types and keeps only the fields of its type:
// New hit types a subset of the tracked types; a Volume change with direction, unit and a threshold of 1 or
// more (a drop at most 99%); an Anomaly sensitivity (default medium). Asset hit needs nothing (it fires once
// Assets exist).
func CheckAlertRule(r AlertRule, tracked []string) (AlertRule, error) {
	if !slices.Contains(RuleTypes, r.Type) {
		return r, InvalidFieldError{Field: "/type", Reason: "Choose new-hit, volume-change, anomaly or asset-hit."}
	}
	if r.ChannelID == "" {
		return r, InvalidFieldError{Field: "/channelId", Reason: "Choose a Channel."}
	}
	types, volume, sensitivity := []string{}, (*Volume)(nil), ""
	switch r.Type {
	case NewHit:
		for _, t := range r.NewHitTypes {
			if !slices.Contains(tracked, t) {
				return r, InvalidFieldError{
					Field:  "/newHitTypes",
					Reason: "A New hit rule can only use the Query's Tracked Observable types.",
				}
			}
			if !slices.Contains(types, t) {
				types = append(types, t)
			}
		}
		slices.SortFunc(types, func(a, b string) int { return slices.Index(tracked, a) - slices.Index(tracked, b) })
	case VolumeChange:
		v := r.Volume
		switch {
		case v == nil:
			return r, InvalidFieldError{Field: "/volume", Reason: "Set the direction, unit and threshold."}
		case v.Direction != "increase" && v.Direction != "decrease" && v.Direction != "either":
			return r, InvalidFieldError{Field: "/volume/direction", Reason: "Choose increase, decrease or either."}
		case v.Unit != "pct" && v.Unit != "count":
			return r, InvalidFieldError{Field: "/volume/unit", Reason: "Choose pct or count."}
		case v.Threshold < 1 && v.Unit == "pct":
			return r, InvalidFieldError{Field: "/volume/threshold", Reason: "Enter a whole percentage of 1 or more."}
		case v.Threshold < 1:
			return r, InvalidFieldError{
				Field:  "/volume/threshold",
				Reason: "Enter a whole number of Results of 1 or more.",
			}
		case v.Unit == "pct" && v.Direction == "decrease" && v.Threshold > 99:
			return r, InvalidFieldError{Field: "/volume/threshold", Reason: "A drop can be at most 99%."}
		}
		copied := *v
		volume = &copied
	case Anomaly:
		sensitivity = r.Sensitivity
		if sensitivity == "" {
			sensitivity = "medium"
		}
		if sensitivity != "low" && sensitivity != "medium" && sensitivity != "high" {
			return r, InvalidFieldError{Field: "/sensitivity", Reason: "Choose low, medium or high."}
		}
	case AssetHit:
	}
	r.NewHitTypes, r.Volume, r.Sensitivity = types, volume, sensitivity
	return r, nil
}

// ApplyAlertRuleChange returns r with the change applied and checked.
func ApplyAlertRuleChange(r AlertRule, c AlertRuleChange, tracked []string) (AlertRule, error) {
	if c.Type != nil {
		r.Type = *c.Type
	}
	if c.Enabled != nil {
		r.Enabled = *c.Enabled
	}
	if c.ChannelID != nil {
		r.ChannelID = *c.ChannelID
	}
	if c.NewHitTypes != nil {
		r.NewHitTypes = *c.NewHitTypes
	}
	if c.Volume != nil {
		r.Volume = c.Volume
	}
	if c.Sensitivity != nil {
		r.Sensitivity = *c.Sensitivity
	}
	return CheckAlertRule(r, tracked)
}

// QueryFacts is what alerting needs to know about a Query (from monitoring's app layer, ADR-0007).
type QueryFacts struct {
	ID, AuthorID string
	TrackedTypes []string
	// CompleteRuns counts the Query's complete Runs (for Anomaly's learning phase).
	CompleteRuns int
}
