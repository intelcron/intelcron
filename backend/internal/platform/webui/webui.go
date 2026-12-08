// Package webui serves the Angular single-page app embedded in the binary (ADR-0006: the api role
// serves UI and API from one origin, which ADR-0010's cookie sessions rely on).
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embedded embed.FS

// Handler serves the embedded build: files as they are, and index.html for app routes (paths without a
// file extension), so deep links such as /queries/q-1/observables work. When the build is missing (local
// development), it answers 404 with a hint.
func Handler() http.Handler {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // the embed pattern guarantees the directory
	}
	return newHandler(dist)
}

func newHandler(dist fs.FS) http.Handler {
	files := http.FileServerFS(dist)
	index, indexErr := fs.ReadFile(dist, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w.Header())
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		if indexErr != nil {
			http.Error(w, "The UI is not part of this build. Run the frontend with `task dev`.", http.StatusNotFound)
			return
		}

		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(dist, name); err == nil && !info.IsDir() {
				// Angular's file names contain a content hash, so they can be cached for a year.
				if isHashedAsset(name) {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
			if path.Ext(name) != "" {
				http.NotFound(w, r) // a missing file, not an app route
				return
			}
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index) // a failed write means the client went away; nothing left to do
	})
}

func setSecurityHeaders(h http.Header) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("Content-Security-Policy", "frame-ancestors 'none'")
}

// isHashedAsset reports whether an Angular output file name carries a content hash
// (e.g. main-ABCD1234.js, styles-EFGH5678.css).
func isHashedAsset(name string) bool {
	base := path.Base(name)
	ext := path.Ext(base)
	if ext != ".js" && ext != ".css" {
		return false
	}
	stem := strings.TrimSuffix(base, ext)
	i := strings.LastIndex(stem, "-")
	return i > 0 && len(stem)-i-1 >= 8
}
