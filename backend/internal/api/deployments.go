package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"oblak/internal/auth"
	"oblak/internal/deployments"
	"oblak/internal/hosts"
	"oblak/internal/plans"
	"oblak/internal/projects"
	"oblak/internal/runtime"
)

type planJSON struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	CPUs          float64 `json:"cpus"`
	MemoryMB      int     `json:"memoryMb"`
	PriceEURCents int     `json:"priceEurCents"`
}

type sourceJSON struct {
	Type          runtime.SourceType `json:"type"`
	Image         string             `json:"image,omitempty"`
	ContainerPort int                `json:"containerPort,omitempty"`
	Env           map[string]string  `json:"env,omitempty"`
	ComposeYAML   string             `json:"composeYaml,omitempty"`
}

type deploymentJSON struct {
	ID        int64              `json:"id"`
	ProjectID int64              `json:"projectId"`
	Name      string             `json:"name"`
	Source    sourceJSON         `json:"source"`
	HostPort  *int               `json:"hostPort"` // null for Compose Deployments
	HostID    *int64             `json:"hostId"`   // the Docker host; null for a local Deployment
	PlanID    string             `json:"planId"`   // empty on a Docker host: the host's Plan applies
	Status    deployments.Status `json:"status"`
	Error     string             `json:"error"`
	CreatedAt time.Time          `json:"createdAt"`
}

func toDeploymentJSON(d deployments.Deployment) deploymentJSON {
	out := deploymentJSON{
		ID:        d.ID,
		ProjectID: d.ProjectID,
		Name:      d.Name,
		Source: sourceJSON{
			Type:          d.Source.Type,
			Image:         d.Source.Image,
			ContainerPort: d.Source.ContainerPort,
			Env:           d.Source.Env,
			ComposeYAML:   d.Source.ComposeYAML,
		},
		PlanID:    d.PlanID,
		Status:    d.Status,
		Error:     d.Error,
		CreatedAt: d.CreatedAt,
	}
	if d.HostPort != 0 {
		out.HostPort = &d.HostPort
	}
	if d.HostID != 0 {
		out.HostID = &d.HostID
	}
	return out
}

func toDeploymentsJSON(list []deployments.Deployment) []deploymentJSON {
	out := make([]deploymentJSON, len(list))
	for i, d := range list {
		out[i] = toDeploymentJSON(d)
	}
	return out
}

func (s *server) listPlans(w http.ResponseWriter, r *http.Request) {
	all := plans.All()
	out := make([]planJSON, len(all))
	for i, p := range all {
		out[i] = planJSON{ID: p.ID, Name: p.Name, CPUs: p.CPUs, MemoryMB: p.MemoryMB, PriceEURCents: p.PriceEURCents}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) createDeployment(w http.ResponseWriter, r *http.Request, user auth.User) {
	projectID, ok := pathID(w, r)
	if !ok {
		return
	}
	// Where it runs: hostId (an existing Docker host), newHost (create one), or
	// neither, with planId: a local Deployment (development and tests).
	var in struct {
		Name    string     `json:"name"`
		Source  sourceJSON `json:"source"`
		HostID  int64      `json:"hostId"`
		NewHost *struct {
			Name   string `json:"name"`
			PlanID string `json:"planId"`
		} `json:"newHost"`
		PlanID string `json:"planId"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	var newHost *hosts.CreateInput
	if in.NewHost != nil {
		newHost = &hosts.CreateInput{Name: in.NewHost.Name, PlanID: in.NewHost.PlanID}
	}
	d, err := s.Deployments.Create(r.Context(), user, projectID, deployments.CreateInput{
		Name:    in.Name,
		HostID:  in.HostID,
		NewHost: newHost,
		PlanID:  in.PlanID,
		Source: deployments.Source{
			Type:          in.Source.Type,
			Image:         in.Source.Image,
			ContainerPort: in.Source.ContainerPort,
			Env:           in.Source.Env,
			ComposeYAML:   in.Source.ComposeYAML,
		},
	})
	if err != nil {
		writeDeploymentError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDeploymentJSON(d))
}

func (s *server) getDeployment(w http.ResponseWriter, r *http.Request, user auth.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	d, err := s.Deployments.Get(r.Context(), user, id)
	if err != nil {
		writeDeploymentError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toDeploymentJSON(d))
}

type deploymentAction func(ctx context.Context, actor auth.User, id int64) (deployments.Deployment, error)

// deploymentActionHandler adapts start/stop/restart: all return the updated Deployment.
func (s *server) deploymentActionHandler(action deploymentAction) authedHandler {
	return func(w http.ResponseWriter, r *http.Request, user auth.User) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		d, err := action(r.Context(), user, id)
		if err != nil {
			writeDeploymentError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toDeploymentJSON(d))
	}
}

func (s *server) deleteDeployment(w http.ResponseWriter, r *http.Request, user auth.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Deployments.Delete(r.Context(), user, id); err != nil {
		writeDeploymentError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

const (
	defaultLogTail = 200
	maxLogTail     = 2000
)

func (s *server) deploymentLogs(w http.ResponseWriter, r *http.Request, user auth.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	tail := defaultLogTail
	if v := r.URL.Query().Get("tail"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLogTail {
			writeError(w, http.StatusBadRequest, "tail must be between 1 and 2000")
			return
		}
		tail = n
	}
	logs, err := s.Deployments.Logs(r.Context(), user, id, tail)
	if err != nil {
		writeDeploymentError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(logs))
}

func writeDeploymentError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *deployments.ValidationError
	switch {
	case errors.As(err, &verr):
		writeError(w, http.StatusBadRequest, verr.Msg)
	case errors.Is(err, deployments.ErrNotFound), errors.Is(err, projects.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, deployments.ErrNameTaken), errors.Is(err, deployments.ErrBusy):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, deployments.ErrNoFreePort):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	default:
		writeInternalError(w, r, err)
	}
}
