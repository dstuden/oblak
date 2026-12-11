// Package api holds the thin HTTP layer: routing, JSON in/out, and nothing else.
// Business rules live in the domain packages (e.g. deployments).
package api

import (
	"net/http"
)

// Deps are the collaborators the HTTP handlers need. It grows as milestones add
// domain services (auth, projects, deployments).
type Deps struct {
	// Runtime is the name of the active Runtime ("docker" or "fake"), reported by /api/health.
	Runtime string
}

// NewHandler returns the router for every /api route.
func NewHandler(deps Deps) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":  "ok",
			"runtime": deps.Runtime,
		})
	})

	// Unknown /api paths return a JSON 404 instead of falling through to the UI.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})

	return mux
}
