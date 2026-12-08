package domain

import (
	"slices"
	"time"
)

// QueryObservableState is one Observable of a Query as the state tables keep it (ADR-0013): one finished row per
// Observable.
type QueryObservableState struct {
	Observable          Observable
	FirstSeen, LastSeen time.Time
	FirstRun, LastRun   string
	RunsSeen            int
	// LastRef is the Result the Observable was last seen in, where its extractor names one (ObservableSet.SetRef),
	// for the link to its page on the platform; "" for none.
	LastRef string
}

// RunRef is a complete Run as far as Observable state goes: its id and when it saw its Observables (the fetch time).
type RunRef struct {
	ID     string
	SeenAt time.Time
}

// ApplyRun works out a Query's Observable state after a Run, from the current rows of the Run's Observables (by Key).
// It returns the rows to write and the Run's New Observables per type (the Observables this Run saw first).
//
// A Query's Runs are applied one at a time and in order. A row whose last Run is already this Run comes from an
// earlier attempt at the same Run (a retry): it is left as it is, and still counts as new when this Run saw it
// first, so a retry gives the same answer. refs are the Run's refs (ObservableSet.Refs, may be nil): a row takes the
// Run's ref, and keeps its last one when the Run has none for it.
func ApplyRun(
	current map[string]QueryObservableState,
	run RunRef,
	observables []Observable,
	refs map[Observable]string,
) (changed []QueryObservableState, newByType map[ObservableType]int) {
	newByType = map[ObservableType]int{}
	for _, observable := range observables {
		row, ok := current[Key(observable.Type, observable.Value)]
		switch {
		case !ok:
			row = QueryObservableState{
				Observable: observable,
				FirstSeen:  run.SeenAt,
				LastSeen:   run.SeenAt,
				FirstRun:   run.ID,
				LastRun:    run.ID,
				RunsSeen:   1,
				LastRef:    refs[observable],
			}
			changed = append(changed, row)
		case row.LastRun == run.ID:
			// already applied
		default:
			if run.SeenAt.After(row.LastSeen) {
				row.LastSeen = run.SeenAt
			}
			row.LastRun = run.ID
			row.RunsSeen++
			if ref := refs[observable]; ref != "" {
				row.LastRef = ref
			}
			changed = append(changed, row)
		}
		if row.FirstRun == run.ID {
			newByType[observable.Type]++
		}
	}
	return changed, newByType
}

// OrgObservableState is one Observable of the Organization (the Observables overview): first and last seen over all
// Queries, and which Queries found it.
type OrgObservableState struct {
	Observable          Observable
	FirstSeen, LastSeen time.Time
	Queries             []string
}

// MergeOrg adds a Run of a Query to the Organization's Observable state, from the current rows of the Run's Observables
// (by Key). It returns only the rows that change: earliest first seen, latest last seen, and the Query among those that
// found the Observable. Repeating it changes nothing.
func MergeOrg(
	current map[string]OrgObservableState,
	queryID string,
	seenAt time.Time,
	observables []Observable,
) []OrgObservableState {
	var changed []OrgObservableState
	for _, observable := range observables {
		row, ok := current[Key(observable.Type, observable.Value)]
		if !ok {
			changed = append(
				changed,
				OrgObservableState{
					Observable: observable,
					FirstSeen:  seenAt,
					LastSeen:   seenAt,
					Queries:    []string{queryID},
				},
			)
			continue
		}
		dirty := false
		if seenAt.Before(row.FirstSeen) {
			row.FirstSeen, dirty = seenAt, true
		}
		if seenAt.After(row.LastSeen) {
			row.LastSeen, dirty = seenAt, true
		}
		if !slices.Contains(row.Queries, queryID) {
			row.Queries, dirty = append(slices.Clone(row.Queries), queryID), true
		}
		if dirty {
			changed = append(changed, row)
		}
	}
	return changed
}
