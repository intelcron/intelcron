package domain

import (
	"errors"
	"time"
)

// RunStatus is where a Run is in the pipeline (docs/PRODUCT.md: Run).
type RunStatus string

// The RunStatus values, in pipeline order.
const (
	RunQueued     RunStatus = "queued"
	RunFetching   RunStatus = "fetching"
	RunExtracting RunStatus = "extracting"
	RunSucceeded  RunStatus = "succeeded"
	RunFailed     RunStatus = "failed"
	RunSkipped    RunStatus = "skipped"
)

// RunTrigger says what started a Run: its Schedule, or a user with Run now.
type RunTrigger string

// The RunTrigger values.
const (
	TriggerSchedule RunTrigger = "schedule"
	TriggerManual   RunTrigger = "manual"
)

// ErrRunActive reports that the Query already has a Run that is queued, fetching or extracting (one at a time).
var ErrRunActive = errors.New("a Run of this Query is already queued or running")

// CannotRunError says why a Query cannot run now (paused, Connector disabled).
type CannotRunError struct{ Reason string }

func (e CannotRunError) Error() string { return e.Reason }

// ErrRunNotFetchable reports that the Run is already past fetching (finished, failed, skipped), or unknown.
var ErrRunNotFetchable = errors.New("run is not queued or fetching")

// ErrRunNotExtractable reports that the Run is not waiting for extraction (already completed or failed), or unknown.
var ErrRunNotExtractable = errors.New("run is not extracting")

// ExtractTarget is what extracting a fetched Run needs; FetchedAt is when its fetch started.
type ExtractTarget struct {
	RunID, OrgID, QueryID, Connector string
	FetchedAt                        time.Time
	// QueryDeleted: the Query was deleted after this Run was fetched; extraction fails the Run.
	QueryDeleted bool
}

// Completion is what a complete Run records: unique Observables, and new Observables per type (all types).
type Completion struct {
	UniqueObservables int
	NewByType         map[string]int
}

// NewObservables counts the new Observables of the given Tracked Observable types (docs/PRODUCT.md: Tracked Observable
// types are a view on stored data, so this is worked out again whenever they change).
func NewObservables(newByType map[string]int, tracked []string) int {
	n := 0
	for _, t := range tracked {
		n += newByType[t]
	}
	return n
}

// FetchTarget is what fetching a Run needs: its Query, where an interrupted fetch stopped (pages, Results and
// the cursor of the next page), and Max results.
type FetchTarget struct {
	RunID, OrgID, QueryID, AuthorID, Connector, QueryString string
	QueryActive                                             bool
	MaxResults, PagesDone, Results                          int
	Cursor                                                  string
}

// FetchResult is a complete fetch: pages and Results stored, the platform's total, whether Max results
// capped it, and the quota it used.
type FetchResult struct {
	PagesDone, Results int
	TotalAvailable     *int
	Capped             bool
	QuotaUsed          int
}

// FetchFailure is a fetch that gave up: partial when earlier pages were stored.
type FetchFailure struct {
	Partial    bool
	FailedPage int
	Reason     string
	QuotaUsed  int
}

// Run is one execution of a Query as the Runs list shows it.
type Run struct {
	ID                                string
	ScheduledFor                      time.Time
	Status                            RunStatus
	StartedAt, FinishedAt             *time.Time
	PagesDone, Results                int
	TotalAvailable                    *int
	Capped, Partial                   bool
	QuotaUsed                         int
	FailedPage                        *int
	ErrorReason                       string
	UniqueObservables, NewObservables int
	NewByType                         map[string]int
	Trigger                           RunTrigger
}

// EvaluationFacts is what evaluating a complete Run's Alert rules needs from monitoring (docs/design/run-pipeline.md
// §6): the Run, its Query and the Result counts of the Query's earlier complete Runs, newest first.
type EvaluationFacts struct {
	RunID        string
	OrgID        string
	QueryID      string
	QueryName    string
	TLP          TLP
	Confidence   Confidence
	Connector    string
	TrackedTypes []string
	Complete     bool
	Results      int
	// StartedAt: when the Run started fetching (an Asset hit needs an Asset that existed before).
	StartedAt  time.Time
	FinishedAt time.Time
	Previous   []int
}
