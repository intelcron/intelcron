package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	identitypg "github.com/intelcron/intelcron/internal/identity/adapters/postgres"
	identitycmd "github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/platform/config"
)

// TestEvents runs Events end to end on real PostgreSQL: the Query's author and Admins add, change and remove
// them, everyone reads them; each comes with the exposure change over complete Runs in the 7 days around it.
func TestEvents(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	const publicURL = "https://intelcron.example.org"
	pool, base := startAPI(ctx, t, config.Config{SecureCookies: true, PublicURL: publicURL})
	admin, analyst, other, viewer := signedInClients(ctx, t, base, publicURL, func() (string, error) {
		token, _, err := identitycmd.CreateAdmin{
			Store: identitypg.New(pool),
			Now:   time.Now,
		}.Handle(
			ctx,
			"Acme CTI",
			"ada@example.org",
			"Ada Admin",
		)
		return token, err
	})
	resp, query := analyst.do(http.MethodPost, "/queries", map[string]any{
		"name":      "Danfoss AK-SM",
		"connector": "shodan",
		"query":     `http.title:"AK-SM"`,
		"schedule":  map[string]string{"kind": "preset", "value": "daily"},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create Query: %d %v", resp.StatusCode, query)
	}
	events := "/queries/" + query["id"].(string) + "/events"

	// Complete Runs: 100, 80 and 120 Results in the week before the advisory, 50 and 30 after; a failed Run is
	// left out. The window counts from the advisory's time: a Run an hour before it on the same day is before.
	const day = 24 * time.Hour
	advisory := time.Now().UTC().Truncate(day).AddDate(0, 0, -3).Add(14*time.Hour + 30*time.Minute)
	for i, r := range []struct {
		at      time.Duration
		results int
		status  string
	}{
		{-5 * day, 100, "succeeded"},
		{-2 * day, 80, "succeeded"},
		{-1 * day, 0, "failed"},
		{-time.Hour, 120, "succeeded"},
		{time.Hour, 30, "succeeded"},
		{day, 50, "succeeded"},
		{-20 * day, 999, "succeeded"},
	} {
		at := advisory.Add(r.at).Add(time.Duration(i) * time.Second)
		reason := "x"
		_, err := pool.Exec(
			ctx,
			`INSERT INTO runs (org_id, query_id, scheduled_for, status, started_at, finished_at, results, error_reason)
			SELECT org_id, id, $2, $3, $2, $2, $4, CASE WHEN $3 = 'failed' THEN $5 END FROM queries WHERE id = $1`,
			query["id"],
			at,
			r.status,
			r.results,
			reason,
		)
		if err != nil {
			t.Fatal(err)
		}
	}

	resp, created := analyst.do(http.MethodPost, events, map[string]any{
		"name":     " NCSC advisory: patch AK-SM ",
		"date":     advisory.Add(42 * time.Second).Format(time.RFC3339), // seconds are dropped
		"category": "advisory",
		"url":      "https://advisories.ncsc.nl/",
	})
	if resp.StatusCode != http.StatusCreated || created["name"] != "NCSC advisory: patch AK-SM" ||
		created["date"] != advisory.Format(time.RFC3339) {
		t.Fatalf("author adds an Event: %d %v", resp.StatusCode, created)
	}
	x, ok := created["exposure"].(map[string]any)
	if !ok || x["before"] != 100.0 || x["after"] != 40.0 || x["pct"] != -60.0 {
		t.Errorf("exposure change: %v", created["exposure"])
	}
	resp, recent := admin.do(
		http.MethodPost,
		events,
		map[string]any{"name": "Just now", "date": time.Now().UTC().Format(time.RFC3339), "category": "other"},
	)
	if resp.StatusCode != http.StatusCreated || recent["exposure"] != nil {
		t.Errorf("Admin adds an Event of this minute, without exposure yet: %d %v", resp.StatusCode, recent)
	}
	for name, c := range map[string]*client{"another Analyst": other, "Viewer": viewer} {
		resp, _ := c.do(http.MethodPost, events, map[string]any{
			"name": "x", "date": "2026-01-01T09:00:00Z", "category": "other",
		})
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s adds an Event: %d, want 403", name, resp.StatusCode)
		}
		resp, _ = c.do(http.MethodDelete, events+"/"+created["id"].(string), nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s removes an Event: %d, want 403", name, resp.StatusCode)
		}
	}
	// Not in the future, to the minute: two minutes from now is refused, also when it is still today.
	soon := time.Now().UTC().Add(2 * time.Minute).Format(time.RFC3339)
	resp, body := analyst.do(
		http.MethodPost,
		events,
		map[string]any{"name": "x", "date": soon, "category": "other"},
	)
	if resp.StatusCode != http.StatusBadRequest ||
		!strings.Contains(toJSON(body), `"pointer":"/date"`) {
		t.Errorf("future Event: %d %v", resp.StatusCode, body)
	}

	resp, list := viewer.do(http.MethodGet, events, nil)
	if resp.StatusCode != http.StatusOK || len(list["items"].([]any)) != 2 ||
		list["items"].([]any)[0].(map[string]any)["id"] != created["id"] {
		t.Errorf("Viewer lists the Events by date: %d %v", resp.StatusCode, list)
	}
	resp, changed := analyst.do(
		http.MethodPatch,
		events+"/"+created["id"].(string),
		map[string]any{"category": "vulnerability", "url": ""},
	)
	if resp.StatusCode != http.StatusOK || changed["category"] != "vulnerability" || changed["url"] != nil ||
		changed["name"] != "NCSC advisory: patch AK-SM" {
		t.Errorf("change an Event: %d %v", resp.StatusCode, changed)
	}
	resp, _ = analyst.do(http.MethodDelete, events+"/"+created["id"].(string), nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("remove an Event: %d", resp.StatusCode)
	}
	resp, _ = analyst.do(http.MethodDelete, events+"/"+created["id"].(string), nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("remove again: %d, want 404", resp.StatusCode)
	}
	resp, _ = viewer.do(http.MethodGet, "/queries/0190a000-0000-7000-8000-000000000000/events", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Events of an unknown Query: %d", resp.StatusCode)
	}
}
