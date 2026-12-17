// Package api holds the thin HTTP layer: routing, JSON in/out, and nothing else.
// Business rules live in the domain packages (auth, deployments, ...).
package api

import (
	"net/http"

	"oblak/internal/auth"
	"oblak/internal/deployments"
	"oblak/internal/hosts"
	"oblak/internal/projects"
)

// Deps are the collaborators the HTTP handlers need.
type Deps struct {
	// Runtime is the name of the active Runtime ("docker" or "fake"), reported by /api/health.
	Runtime string
	// Proxmox is the name of the active Proxmox client ("fake" so far), reported by /api/health.
	Proxmox     string
	Auth        *auth.Service
	Projects    *projects.Service
	Deployments *deployments.Service
	Hosts       *hosts.Service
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

	mux.HandleFunc("GET /api/users/me", s.requireUser(s.getMyProfile))
	mux.HandleFunc("DELETE /api/users/me", s.requireUser(s.deleteMe))

	// Public: the pricing page shows Plans to visitors who aren't logged in.
	mux.HandleFunc("GET /api/plans", s.listPlans)
	mux.HandleFunc("POST /api/projects/{id}/deployments", s.requireUser(s.createDeployment))
	mux.HandleFunc("GET /api/deployments/{id}", s.requireUser(s.getDeployment))
	mux.HandleFunc("POST /api/deployments/{id}/start", s.requireUser(s.deploymentActionHandler(s.Deployments.Start)))
	mux.HandleFunc("POST /api/deployments/{id}/stop", s.requireUser(s.deploymentActionHandler(s.Deployments.Stop)))
	mux.HandleFunc("POST /api/deployments/{id}/restart", s.requireUser(s.deploymentActionHandler(s.Deployments.Restart)))
	mux.HandleFunc("DELETE /api/deployments/{id}", s.requireUser(s.deleteDeployment))
	mux.HandleFunc("GET /api/deployments/{id}/logs", s.requireUser(s.deploymentLogs))

	// Public, like /api/plans.
	mux.HandleFunc("GET /api/host-plans", s.listHostPlans)
	mux.HandleFunc("GET /api/hosts", s.requireUser(s.listHosts))
	mux.HandleFunc("POST /api/hosts", s.requireUser(s.createHost))
	mux.HandleFunc("GET /api/hosts/{id}", s.requireUser(s.getHost))
	mux.HandleFunc("GET /api/hosts/{id}/deployments", s.requireUser(s.listHostDeployments))
	mux.HandleFunc("POST /api/hosts/{id}/start", s.requireUser(s.hostActionHandler(s.Hosts.Start)))
	mux.HandleFunc("POST /api/hosts/{id}/stop", s.requireUser(s.hostActionHandler(s.Hosts.Stop)))
	mux.HandleFunc("POST /api/hosts/{id}/reboot", s.requireUser(s.hostActionHandler(s.Hosts.Reboot)))
	mux.HandleFunc("DELETE /api/hosts/{id}", s.requireUser(s.deleteHost))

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
		"proxmox": s.Proxmox,
	})
}
