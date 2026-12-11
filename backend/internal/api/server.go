// Package api holds the thin HTTP layer: routing, JSON in/out, and nothing else.
// Business rules live in the domain packages (auth, deployments, ...).
package api

import (
	"net/http"

	"oblak/internal/auth"
	"oblak/internal/projects"
)

// Deps are the collaborators the HTTP handlers need.
type Deps struct {
	// Runtime is the name of the active Runtime ("docker" or "fake"), reported by /api/health.
	Runtime  string
	Auth     *auth.Service
	Projects *projects.Service
}

type server struct {
	Deps
}

// NewHandler returns the router for every /api route.
func NewHandler(deps Deps) http.Handler {
	s := &server{Deps: deps}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", s.health)

	mux.HandleFunc("POST /api/auth/register", s.register)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("GET /api/auth/me", s.requireUser(s.me))

	mux.HandleFunc("GET /api/projects", s.requireUser(s.listProjects))
	mux.HandleFunc("POST /api/projects", s.requireUser(s.createProject))
	mux.HandleFunc("GET /api/projects/{id}", s.requireUser(s.getProject))
	mux.HandleFunc("DELETE /api/projects/{id}", s.requireUser(s.deleteProject))

	// Unknown /api paths return a JSON 404 instead of falling through to the UI.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})

	return mux
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"runtime": s.Runtime,
	})
}
