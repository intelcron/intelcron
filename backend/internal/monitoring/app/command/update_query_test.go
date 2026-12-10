package command_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/monitoring/app/command"
	"github.com/intelcron/intelcron/internal/monitoring/domain"
	"github.com/intelcron/intelcron/internal/platform/auth"
)

// editor keeps one Query in memory, with a version check like PostgreSQL's.
type editor struct {
	q       domain.Query
	updates int
}

func (e *editor) Query(_ context.Context, _, id string) (domain.Query, error) {
	if id != e.q.ID {
		return domain.Query{}, domain.ErrNotFound
	}
	return e.q, nil
}

func (e *editor) FolderExists(_ context.Context, _, id string) (bool, error) { return id == "f1", nil }

func (e *editor) UpdateQuery(_ context.Context, q domain.Query, version string) (domain.Query, error) {
	if version != e.q.Version() {
		return domain.Query{}, domain.ErrVersionMismatch
	}
	e.updates++
	q.UpdatedAt = e.q.UpdatedAt.Add(time.Second)
	e.q = q
	return q, nil
}

func ptr[T any](v T) *T { return &v }

func TestUpdateQuery(t *testing.T) {
	now := time.Date(2026, 11, 28, 10, 15, 0, 0, time.UTC)
	start := func() *editor {
		next := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
		return &editor{q: domain.Query{
			ID:          "q1",
			OrgID:       "org",
			AuthorID:    "ana",
			Name:        "S7",
			Connector:   "shodan",
			QueryString: "port:102",
			Schedule: domain.Schedule{
				Kind:  domain.SchedulePreset,
				Value: "every-6-hours",
			},
			TrackedTypes: []string{"ip", "port"},
			Labels:       []string{"OT"},
			Status:       domain.Active,
			MaxResults:   100,
			NextRunAt:    &next,
			UpdatedAt:    time.Date(2026, 11, 27, 9, 0, 0, 123456000, time.UTC),
		}}
	}
	as := func(user string, role auth.Role) context.Context {
		return auth.WithPrincipal(context.Background(), auth.Principal{UserID: user, OrgID: "org", Role: role})
	}
	update := func(e *editor) command.UpdateQuery {
		return command.UpdateQuery{Store: e, Now: func() time.Time { return now }}
	}

	// The author changes name, query string, Max results and Schedule: the next Run follows the new Schedule.
	e := start()
	q, err := update(e).Handle(as("ana", auth.RoleAnalyst), "q1", e.q.Version(), domain.QueryChange{
		Name: ptr(" S7 (NL) "), QueryString: ptr("port:102 country:NL"), MaxResults: ptr(500),
		Schedule: &domain.Schedule{Kind: domain.ScheduleCron, Value: "0 * * * *"},
	})
	if err != nil || q.Name != "S7 (NL)" || q.QueryString != "port:102 country:NL" || q.MaxResults != 500 ||
		q.Connector != "shodan" ||
		q.NextRunAt == nil ||
		!q.NextRunAt.Equal(time.Date(2026, 11, 28, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("author's change: %+v %v", q, err)
	}

	// A stale version is refused and changes nothing.
	e = start()
	old := e.q.Version()
	_, _ = update(e).Handle(as("ana", auth.RoleAnalyst), "q1", old, domain.QueryChange{Name: ptr("first")})
	_, err = update(e).Handle(as("ana", auth.RoleAnalyst), "q1", old, domain.QueryChange{Name: ptr("second")})
	if !errors.Is(err, domain.ErrVersionMismatch) || e.q.Name != "first" {
		t.Errorf("stale version: %v, name %q", err, e.q.Name)
	}

	// Pause keeps the next Run time; resume clears it (runs at the next Schedule time, no catch-up).
	e = start()
	ana := as("ana", auth.RoleAnalyst)
	q, _ = update(e).Handle(ana, "q1", e.q.Version(), domain.QueryChange{Status: ptr(domain.Paused)})
	if q.Status != domain.Paused {
		t.Errorf("pause: %+v", q)
	}
	q, _ = update(e).Handle(ana, "q1", e.q.Version(), domain.QueryChange{Status: ptr(domain.Active)})
	if q.Status != domain.Active || q.NextRunAt != nil {
		t.Errorf("resume: %+v", q)
	}

	// Permissions: Admins any Query, Analysts only their own, Viewers never; unknown Query 404.
	for name, c := range map[string]struct {
		ctx  context.Context
		want error
	}{
		"admin":         {as("ada", auth.RoleAdmin), nil},
		"other analyst": {as("bob", auth.RoleAnalyst), auth.ErrForbidden},
		"viewer":        {as("vic", auth.RoleViewer), auth.ErrForbidden},
	} {
		e := start()
		_, err := update(e).Handle(c.ctx, "q1", e.q.Version(), domain.QueryChange{Name: ptr("x")})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	_, err = update(start()).Handle(as("ada", auth.RoleAdmin), "nope", "1", domain.QueryChange{})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown Query: %v", err)
	}

	// Validation with the create rules and pointers; Folders must exist; "" moves to the top level.
	for name, c := range map[string]struct {
		change domain.QueryChange
		field  string
	}{
		"empty name":  {domain.QueryChange{Name: ptr("  ")}, "/name"},
		"empty query": {domain.QueryChange{QueryString: ptr("")}, "/query"},
		"bad schedule": {
			domain.QueryChange{Schedule: &domain.Schedule{Kind: domain.ScheduleCron, Value: "61 * * * *"}},
			"/schedule",
		},
		"max results":    {domain.QueryChange{MaxResults: ptr(domain.MaxMaxResults + 1)}, "/maxResults"},
		"zero max":       {domain.QueryChange{MaxResults: ptr(0)}, "/maxResults"},
		"unknown type":   {domain.QueryChange{TrackedTypes: ptr([]string{"email"})}, "/trackedTypes"},
		"unknown Folder": {domain.QueryChange{FolderID: ptr("f9")}, "/folderId"},
		"bad status":     {domain.QueryChange{Status: ptr(domain.Status("deleted"))}, "/status"},
		"bad confidence": {domain.QueryChange{Confidence: ptr(domain.Confidence("certain"))}, "/confidence"},
		"bad TLP":        {domain.QueryChange{TLP: ptr(domain.TLP("black"))}, "/tlp"},
	} {
		e := start()
		_, err := update(e).Handle(as("ana", auth.RoleAnalyst), "q1", e.q.Version(), c.change)
		var invalid domain.InvalidFieldError
		if !errors.As(err, &invalid) || invalid.Field != c.field || e.updates != 0 {
			t.Errorf("%s: %v, want %s", name, err, c.field)
		}
	}
	e = start()
	e.q.FolderID = "f1"
	q, err = update(e).Handle(ana, "q1", e.q.Version(), domain.QueryChange{FolderID: ptr("")})
	if err != nil || q.FolderID != "" {
		t.Errorf("to the top level: %+v %v", q, err)
	}
}
