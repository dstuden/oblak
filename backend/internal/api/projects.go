package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"oblak/internal/auth"
	"oblak/internal/deployments"
	"oblak/internal/projects"
)

type projectJSON struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

func toProjectJSON(p projects.Project) projectJSON {
	return projectJSON{ID: p.ID, Name: p.Name, CreatedAt: p.CreatedAt}
}

func (s *server) listProjects(w http.ResponseWriter, r *http.Request, user auth.User) {
	list, err := s.Projects.List(r.Context(), user)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	out := make([]projectJSON, len(list))
	for i, p := range list {
		out[i] = toProjectJSON(p)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) createProject(w http.ResponseWriter, r *http.Request, user auth.User) {
	var in struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	p, err := s.Projects.Create(r.Context(), user, in.Name)
	if err != nil {
		writeProjectError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toProjectJSON(p))
}

func (s *server) getProject(w http.ResponseWriter, r *http.Request, user auth.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := s.Projects.Get(r.Context(), user, id)
	if err != nil {
		writeProjectError(w, r, err)
		return
	}
	list, err := s.Deployments.List(r.Context(), user, id)
	if err != nil {
		writeProjectError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		projectJSON
		Deployments []deploymentJSON `json:"deployments"`
	}{toProjectJSON(p), toDeploymentsJSON(list)})
}

func (s *server) deleteProject(w http.ResponseWriter, r *http.Request, user auth.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Projects.Delete(r.Context(), user, id); err != nil {
		writeProjectError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeProjectError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *projects.ValidationError
	switch {
	case errors.As(err, &verr):
		writeError(w, http.StatusBadRequest, verr.Msg)
	case errors.Is(err, projects.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, projects.ErrNameTaken):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, deployments.ErrBusy):
		writeError(w, http.StatusConflict, "a deployment in this project is still being deployed, try again in a moment")
	default:
		writeInternalError(w, r, err)
	}
}

// pathID parses the {id} path segment. On failure it writes a 404 and returns false.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "not found")
		return 0, false
	}
	return id, true
}
