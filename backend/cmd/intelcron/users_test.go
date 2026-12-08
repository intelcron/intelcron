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

// TestUserManagement runs I2 end to end on real databases: Admins list and invite users, change roles,
// deactivate and reactivate them and make new password links; Analysts are refused; the last active Admin
// stays; role changes, deactivation and new passwords end sessions; links are one-time and a new link
// cancels the old one.
func TestUserManagement(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker (testcontainers); skipped with -short")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	const publicURL = "https://intelcron.example.org"
	pool, base := startAPI(ctx, t, config.Config{SecureCookies: true, PublicURL: publicURL})
	pw := "correct horse battery staple"

	tokenOf := func(link map[string]any) string {
		t.Helper()
		url, _ := link["url"].(string)
		prefix := publicURL + "/setup-password#token="
		if !strings.HasPrefix(url, prefix) {
			t.Fatalf("setup link %q does not start with %q", url, prefix)
		}
		return strings.TrimPrefix(url, prefix)
	}
	anon := &client{t: t, base: base}
	setPassword := func(token string) int {
		t.Helper()
		resp, _ := anon.do(http.MethodPost, "/password-setup", map[string]string{"token": token, "password": pw})
		return resp.StatusCode
	}
	signIn := func(email string) *client {
		t.Helper()
		resp, body := anon.do(http.MethodPost, "/sessions", map[string]string{"email": email, "password": pw})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("sign in %s: %d %v", email, resp.StatusCode, body)
		}
		return &client{t: t, base: base, cookie: strings.SplitN(resp.Header.Get("Set-Cookie"), ";", 2)[0]}
	}
	signedIn := func(c *client) bool {
		t.Helper()
		resp, _ := c.do(http.MethodGet, "/me", nil)
		return resp.StatusCode == http.StatusOK
	}

	// The first Admin, as after install.
	token, _, err := identitycmd.CreateAdmin{
		Store: identitypg.New(pool),
		Now:   time.Now,
	}.Handle(
		ctx,
		"Acme CTI",
		"ada@example.org",
		"Ada Admin",
	)
	if err != nil {
		t.Fatal(err)
	}
	if code := setPassword(token); code != http.StatusNoContent {
		t.Fatalf("admin password setup: %d", code)
	}
	admin := signIn("ada@example.org")

	if resp, _ := anon.do(http.MethodGet, "/users", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous list: %d, want 401", resp.StatusCode)
	}
	resp, body := admin.do(http.MethodGet, "/users", nil)
	if resp.StatusCode != http.StatusOK || body["total"] != 1.0 || body["page"] != 1.0 || body["pageSize"] != 50.0 {
		t.Fatalf("list: %d %v", resp.StatusCode, body)
	}
	if u := body["items"].([]any)[0].(map[string]any); u["status"] != "active" || u["role"] != "admin" {
		t.Errorf("first Admin: %v", u)
	}

	// Invite: validation, then an Analyst with a 7-day invitation link; the email is taken afterwards.
	resp, body = admin.do(http.MethodPost, "/users", map[string]string{"email": "not an email", "role": "analyst"})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(toJSON(body), `"pointer":"/email"`) {
		t.Errorf("invalid email: %d %v", resp.StatusCode, body)
	}
	resp, body = admin.do(http.MethodPost, "/users", map[string]string{"email": "bob@example.org", "role": "owner"})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(toJSON(body), `"pointer":"/role"`) {
		t.Errorf("unknown role: %d %v", resp.StatusCode, body)
	}
	resp, body = admin.do(
		http.MethodPost,
		"/users",
		map[string]string{"email": " Bob@Example.org ", "displayName": "Bob Analyst", "role": "analyst"},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invite: %d %v", resp.StatusCode, body)
	}
	bob := body["user"].(map[string]any)
	link := body["setupLink"].(map[string]any)
	if bob["status"] != "invited" || bob["email"] != "bob@example.org" || link["purpose"] != "invite" {
		t.Errorf("invited user: %v %v", bob, link)
	}
	if exp, _ := time.Parse(time.RFC3339, link["expiresAt"].(string)); time.Until(exp) < 6*24*time.Hour {
		t.Errorf("invitation expires %v, want ~7 days", exp)
	}
	resp, _ = admin.do(
		http.MethodPost,
		"/users",
		map[string]string{"email": "BOB@example.org", "role": "viewer"},
	)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("duplicate email: %d, want 409", resp.StatusCode)
	}
	if code := setPassword(tokenOf(link)); code != http.StatusNoContent {
		t.Fatalf("accept invitation: %d", code)
	}
	analyst := signIn("bob@example.org")
	bobPath := "/users/" + bob["id"].(string)

	// Analysts do not manage users.
	if resp, _ = analyst.do(http.MethodGet, "/users", nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("Analyst list: %d, want 403", resp.StatusCode)
	}
	resp, _ = analyst.do(
		http.MethodPatch,
		bobPath,
		map[string]string{"role": "admin"},
	)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Analyst promotes self: %d, want 403", resp.StatusCode)
	}

	// Password reset: the newest link wins; using it ends Bob's sessions.
	_, first := admin.do(http.MethodPost, bobPath+"/password-setup-links", nil)
	resp, second := admin.do(http.MethodPost, bobPath+"/password-setup-links", nil)
	if resp.StatusCode != http.StatusCreated || second["purpose"] != "reset" {
		t.Fatalf("reset link: %d %v", resp.StatusCode, second)
	}
	if code := setPassword(tokenOf(first)); code != http.StatusGone {
		t.Errorf("replaced reset link: %d, want 410", code)
	}
	if code := setPassword(tokenOf(second)); code != http.StatusNoContent {
		t.Errorf("reset: %d", code)
	}
	if signedIn(analyst) {
		t.Error("a new password must end the user's sessions")
	}

	// A role change ends the user's sessions.
	analyst = signIn("bob@example.org")
	resp, body = admin.do(
		http.MethodPatch,
		bobPath,
		map[string]string{"role": "viewer"},
	)
	if resp.StatusCode != http.StatusOK ||
		body["role"] != "viewer" {
		t.Errorf("change role: %d %v", resp.StatusCode, body)
	}
	if signedIn(analyst) {
		t.Error("a role change must end the user's sessions")
	}

	// Deactivation cancels open links; deactivated users get no new link until reactivated.
	_, body = admin.do(http.MethodPost, "/users", map[string]string{"email": "carol@example.org", "role": "viewer"})
	carolPath := "/users/" + body["user"].(map[string]any)["id"].(string)
	carolLink := body["setupLink"].(map[string]any)
	resp, body = admin.do(
		http.MethodPatch,
		carolPath,
		map[string]bool{"active": false},
	)
	if resp.StatusCode != http.StatusOK ||
		body["status"] != "deactivated" {
		t.Errorf("deactivate: %d %v", resp.StatusCode, body)
	}
	if code := setPassword(tokenOf(carolLink)); code != http.StatusGone {
		t.Errorf("invitation of a deactivated user: %d, want 410", code)
	}
	resp, _ = admin.do(
		http.MethodPost,
		carolPath+"/password-setup-links",
		nil,
	)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("link for a deactivated user: %d, want 409", resp.StatusCode)
	}
	resp, body = admin.do(
		http.MethodPatch,
		carolPath,
		map[string]bool{"active": true},
	)
	if resp.StatusCode != http.StatusOK ||
		body["status"] != "invited" {
		t.Errorf("reactivate: %d %v", resp.StatusCode, body)
	}
	if _, body = admin.do(http.MethodPost, carolPath+"/password-setup-links", nil); body["purpose"] != "invite" {
		t.Errorf("new link for a user without a password: %v", body)
	}

	// Paging and unknown users.
	resp, body = admin.do(http.MethodGet, "/users?page=2&pageSize=1", nil)
	if resp.StatusCode != http.StatusOK || body["total"] != 3.0 || len(body["items"].([]any)) != 1 ||
		body["items"].([]any)[0].(map[string]any)["email"] != "bob@example.org" {
		t.Errorf("page 2 of 1: %d %v", resp.StatusCode, body)
	}
	if resp, _ = admin.do(http.MethodGet, "/users?pageSize=500", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("pageSize 500: %d, want 400", resp.StatusCode)
	}
	resp, _ = admin.do(
		http.MethodPatch,
		"/users/0190a000-0000-7000-8000-000000000000",
		map[string]string{"role": "viewer"},
	)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown user: %d, want 404", resp.StatusCode)
	}

	// The last active Admin cannot be demoted or deactivated; with a second Admin they can.
	_, me := admin.do(http.MethodGet, "/me", nil)
	adaPath := "/users/" + me["id"].(string)
	resp, _ = admin.do(
		http.MethodPatch,
		adaPath,
		map[string]string{"role": "analyst"},
	)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("demote the last Admin: %d, want 409", resp.StatusCode)
	}
	resp, _ = admin.do(
		http.MethodPatch,
		adaPath,
		map[string]bool{"active": false},
	)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("deactivate the last Admin: %d, want 409", resp.StatusCode)
	}
	resp, _ = admin.do(
		http.MethodPatch,
		bobPath,
		map[string]string{"role": "admin"},
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("promote Bob: %d", resp.StatusCode)
	}
	resp, body = admin.do(
		http.MethodPatch,
		adaPath,
		map[string]string{"role": "analyst"},
	)
	if resp.StatusCode != http.StatusOK ||
		body["role"] != "analyst" {
		t.Errorf("demote Ada with a second Admin: %d %v", resp.StatusCode, body)
	}
	if signedIn(admin) {
		t.Error("demoting yourself must end your own sessions too")
	}
}
