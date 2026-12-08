package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func get(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, nil))
	return rec
}

func TestServesFilesAndAppRoutes(t *testing.T) {
	h := newHandler(fstest.MapFS{
		"index.html":          {Data: []byte("<app-root></app-root>")},
		"main-ABCD1234EF.js":  {Data: []byte("console.log(1)")},
		"favicon.ico":         {Data: []byte("ico")},
		"media/logo-x.svg":    {Data: []byte("<svg/>")},
		"styles-12345678.css": {Data: []byte("body{}")},
	})

	for _, route := range []string{"/", "/queries", "/queries/q-danfoss-shodan/observables?show=all"} {
		rec := get(t, h, http.MethodGet, route)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<app-root>") ||
			rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf(
				"GET %s = %d %q cache=%q, want index.html",
				route,
				rec.Code,
				rec.Body,
				rec.Header().Get("Cache-Control"),
			)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
			!strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Errorf("GET %s: security headers missing", route)
		}
	}

	rec := get(t, h, http.MethodGet, "/main-ABCD1234EF.js")
	if rec.Code != http.StatusOK || rec.Body.String() != "console.log(1)" ||
		!strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("hashed asset: %d %q cache=%q", rec.Code, rec.Body, rec.Header().Get("Cache-Control"))
	}
	if rec := get(t, h, http.MethodGet, "/favicon.ico"); rec.Code != http.StatusOK ||
		strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("favicon: %d cache=%q (not hashed, so not immutable)", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if rec := get(t, h, http.MethodGet, "/missing-ABCDEFGH.js"); rec.Code != http.StatusNotFound {
		t.Errorf("missing asset = %d, want 404 (not index.html)", rec.Code)
	}
	if rec := get(t, h, http.MethodPost, "/queries"); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d, want 405", rec.Code)
	}
	if rec := get(t, h, http.MethodGet, "/../../etc/passwd"); rec.Code != http.StatusNotFound &&
		!strings.Contains(rec.Body.String(), "<app-root>") {
		t.Errorf("path traversal = %d %q", rec.Code, rec.Body)
	}
}

func TestMissingBuildExplainsWhatToDo(t *testing.T) {
	rec := get(t, newHandler(fstest.MapFS{"README.md": {Data: []byte("x")}}), http.MethodGet, "/")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "task dev") {
		t.Errorf("GET / without build = %d %q", rec.Code, rec.Body)
	}
}

func TestEmbeddedPlaceholderOnly(t *testing.T) {
	// The repository embeds only dist/README.md; the Docker build adds the real UI.
	rec := get(t, Handler(), http.MethodGet, "/")
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusOK {
		t.Errorf("GET / = %d", rec.Code)
	}
}
