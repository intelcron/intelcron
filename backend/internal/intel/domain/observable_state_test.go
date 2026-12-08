package domain_test

import (
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/intel/domain"
)

func TestApplyRun(t *testing.T) {
	ip := domain.Observable{Type: domain.IP, Value: "192.0.2.10"}
	port := domain.Observable{Type: domain.Port, Value: "102/tcp"}
	t1, t2 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC), time.Date(2026, 11, 27, 11, 0, 0, 0, time.UTC)
	byKey := func(rows []domain.QueryObservableState) map[string]domain.QueryObservableState {
		m := map[string]domain.QueryObservableState{}
		for _, r := range rows {
			m[domain.Key(r.Observable.Type, r.Observable.Value)] = r
		}
		return m
	}

	// First Run: everything is new.
	rows, news := domain.ApplyRun(
		nil,
		domain.RunRef{ID: "r1", SeenAt: t1},
		[]domain.Observable{ip, port},
		map[domain.Observable]string{ip: "scan-1"},
	)
	if len(rows) != 2 || news[domain.IP] != 1 || news[domain.Port] != 1 || rows[0].RunsSeen != 1 ||
		rows[0].FirstRun != "r1" || rows[0].LastRef != "scan-1" || rows[1].LastRef != "" {
		t.Fatalf("first Run: %+v %v", rows, news)
	}
	state := byKey(rows)

	// Second Run sees the IP again and a new IP: one new, the old IP counted once more.
	other := domain.Observable{Type: domain.IP, Value: "198.51.100.7"}
	// The Run has a ref for the new IP only: the old IP keeps its last ref.
	rows, news = domain.ApplyRun(
		state,
		domain.RunRef{ID: "r2", SeenAt: t2},
		[]domain.Observable{ip, other},
		map[domain.Observable]string{other: "scan-2"},
	)
	got := byKey(rows)
	if len(rows) != 2 || news[domain.IP] != 1 || len(news) != 1 {
		t.Fatalf("second Run: %+v %v", rows, news)
	}
	if r := got[domain.Key(ip.Type, ip.Value)]; r.RunsSeen != 2 || !r.LastSeen.Equal(t2) || !r.FirstSeen.Equal(t1) ||
		r.FirstRun != "r1" ||
		r.LastRun != "r2" ||
		r.LastRef != "scan-1" {
		t.Errorf("seen again: %+v", r)
	}
	for k, r := range got {
		state[k] = r
	}

	if r := got[domain.Key(other.Type, other.Value)]; r.LastRef != "scan-2" {
		t.Errorf("new with a ref: %+v", r)
	}

	// A third Run with a newer ref for the old IP takes it.
	t3 := t2.Add(time.Hour)
	rows, _ = domain.ApplyRun(
		state,
		domain.RunRef{ID: "r3", SeenAt: t3},
		[]domain.Observable{ip},
		map[domain.Observable]string{ip: "scan-3"},
	)
	if len(rows) != 1 || rows[0].LastRef != "scan-3" {
		t.Errorf("newer ref: %+v", rows)
	}

	// A retry of the second Run (its rows were written): nothing to write, same New Observables.
	rows, news = domain.ApplyRun(state, domain.RunRef{ID: "r2", SeenAt: t2}, []domain.Observable{ip, other}, nil)
	if len(rows) != 0 || news[domain.IP] != 1 || len(news) != 1 {
		t.Errorf("retry: %+v %v", rows, news)
	}
}

func TestMergeOrg(t *testing.T) {
	ip := domain.Observable{Type: domain.IP, Value: "192.0.2.10"}
	t1, t2, t0 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC), time.Date(
		2026,
		11,
		27,
		11,
		0,
		0,
		0,
		time.UTC,
	), time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	rows := domain.MergeOrg(nil, "q1", t1, []domain.Observable{ip})
	if len(rows) != 1 || len(rows[0].Queries) != 1 {
		t.Fatalf("first sighting: %+v", rows)
	}
	cur := map[string]domain.OrgObservableState{domain.Key(ip.Type, ip.Value): rows[0]}

	// Another Query later: Queries grow, last seen moves.
	rows = domain.MergeOrg(cur, "q2", t2, []domain.Observable{ip})
	if len(rows) != 1 || len(rows[0].Queries) != 2 || !rows[0].LastSeen.Equal(t2) || !rows[0].FirstSeen.Equal(t1) {
		t.Fatalf("second Query: %+v", rows)
	}
	if len(cur[domain.Key(ip.Type, ip.Value)].Queries) != 1 {
		t.Error("MergeOrg must not change the current rows it was given")
	}
	cur[domain.Key(ip.Type, ip.Value)] = rows[0]

	// The same again (a retry) changes nothing; an earlier sighting moves first seen.
	if rows := domain.MergeOrg(cur, "q2", t2, []domain.Observable{ip}); len(rows) != 0 {
		t.Errorf("repeat: %+v", rows)
	}
	if rows := domain.MergeOrg(
		cur,
		"q1",
		t0,
		[]domain.Observable{ip},
	); len(rows) != 1 || !rows[0].FirstSeen.Equal(t0) ||
		len(rows[0].Queries) != 2 {
		t.Errorf("earlier sighting: %+v", rows)
	}
}
