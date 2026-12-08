package domain

import "time"

// DueQuery is an active Query the scheduler looks at: its Schedule and the next Run time it has (nil when
// not set yet, e.g. a new Query).
type DueQuery struct {
	ID, OrgID, Connector string
	Schedule             Schedule
	NextRunAt            *time.Time
}

// SchedulePlan is what to do with one due Query (docs/design/run-pipeline.md §1).
type SchedulePlan struct {
	QueryID string
	// Expected is the next_run_at the plan was made for; the store applies the plan only if it still is.
	Expected *time.Time
	// RunAt is the Schedule time of the Run to queue, or nil for none.
	RunAt *time.Time
	// Next is the new next_run_at (nil when the Schedule has no Run within a year).
	Next *time.Time
}

// PlanSchedule decides a due Query's Run and next Run time at now:
//   - a new Query (no next Run time yet) gets its first Run at the next Schedule time, not straight away;
//   - a disabled Connector gets no Run; the next Run time just moves on;
//   - otherwise one Run for the due time, even after downtime (missed Runs are not repeated), and the next
//     Run time is the first Schedule time after now.
func PlanSchedule(q DueQuery, now time.Time, connectorEnabled bool) (SchedulePlan, error) {
	c, err := q.Schedule.Cron(q.ID)
	if err != nil {
		return SchedulePlan{}, err
	}
	plan := SchedulePlan{QueryID: q.ID, Expected: q.NextRunAt}
	if next := c.Next(now, 1); len(next) == 1 {
		plan.Next = &next[0]
	}
	if q.NextRunAt != nil && connectorEnabled && !q.NextRunAt.After(now) {
		at := *q.NextRunAt
		plan.RunAt = &at
	}
	return plan, nil
}

// NextRunTime is the first Schedule time after now of the Query with id queryID (for showing the next Run before
// the scheduler set one).
func NextRunTime(s Schedule, queryID string, now time.Time) *time.Time {
	c, err := s.Cron(queryID)
	if err != nil {
		return nil
	}
	if next := c.Next(now, 1); len(next) == 1 {
		return &next[0]
	}
	return nil
}
