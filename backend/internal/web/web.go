// Package web serves the built React app.
//
// In production builds (`-tags prod`, see embed_prod.go) the files in dist/ are
// embedded into the binary. In development there is nothing to embed: the Vite
// dev server serves the UI and proxies /api to the Go backend.
package web

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// Handler serves the embedded UI with single-page-app fallback: unknown paths
// return index.html so React Router can handle them. In development builds it
// returns a short hint pointing at the Vite dev server.
func Handler() http.Handler {
	if dist == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "UI is not embedded in development builds: open the Vite dev server at http://localhost:5173", http.StatusNotFound)
		})
	}

	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if _, err := fs.Stat(dist, name); errors.Is(err, fs.ErrNotExist) {
			http.ServeFileFS(w, r, dist, "index.html")
			return
		}
		files.ServeHTTP(w, r)
	})
}
