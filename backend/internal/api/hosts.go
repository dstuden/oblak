package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"oblak/internal/auth"
	"oblak/internal/hosts"
	"oblak/internal/plans"
)

type hostPlanJSON struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Cores         int    `json:"cores"`
	MemoryMB      int    `json:"memoryMb"`
	DiskGB        int    `json:"diskGb"`
	PriceEURCents int    `json:"priceEurCents"`
}

// hostJSON is a Docker host as the API shows it. The Proxmox VM id and the
// agent token never leave the backend.
type hostJSON struct {
	ID        int64        `json:"id"`
	Name      string       `json:"name"`
	PlanID    string       `json:"planId"`
	Status    hosts.Status `json:"status"`
	Error     string       `json:"error"`
	IP        string       `json:"ip"` // empty until the Docker host has run
	CreatedAt time.Time    `json:"createdAt"`
}

func toHostJSON(h hosts.Host) hostJSON {
	return hostJSON{
		ID:        h.ID,
		Name:      h.Name,
		PlanID:    h.PlanID,
		Status:    h.Status,
		Error:     h.Error,
		IP:        h.IP,
		CreatedAt: h.CreatedAt,
	}
}

func (s *server) listHostPlans(w http.ResponseWriter, r *http.Request) {
	all := plans.HostPlans()
	out := make([]hostPlanJSON, len(all))
	for i, p := range all {
		out[i] = hostPlanJSON{ID: p.ID, Name: p.Name, Cores: p.Cores, MemoryMB: p.MemoryMB, DiskGB: p.DiskGB, PriceEURCents: p.PriceEURCents}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) listHosts(w http.ResponseWriter, r *http.Request, user auth.User) {
	list, err := s.Hosts.List(r.Context(), user)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	out := make([]hostJSON, len(list))
	for i, h := range list {
		out[i] = toHostJSON(h)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) createHost(w http.ResponseWriter, r *http.Request, user auth.User) {
	var in struct {
		Name   string `json:"name"`
		PlanID string `json:"planId"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	h, err := s.Hosts.Create(r.Context(), user, hosts.CreateInput{Name: in.Name, PlanID: in.PlanID})
	if err != nil {
		writeHostError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toHostJSON(h))
}

func (s *server) getHost(w http.ResponseWriter, r *http.Request, user auth.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	h, err := s.Hosts.Get(r.Context(), user, id)
	if err != nil {
		writeHostError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toHostJSON(h))
}

type hostAction func(ctx context.Context, actor auth.User, id int64) (hosts.Host, error)

// hostActionHandler adapts start/stop/reboot: all return the updated Docker host.
func (s *server) hostActionHandler(action hostAction) authedHandler {
	return func(w http.ResponseWriter, r *http.Request, user auth.User) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		h, err := action(r.Context(), user, id)
		if err != nil {
			writeHostError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toHostJSON(h))
	}
}

// deleteHost starts removing the Docker host. Removing a VM takes a while, so
// it answers 202 with the Docker host in its deleting state; it disappears
// (404) once its VM is gone.
func (s *server) deleteHost(w http.ResponseWriter, r *http.Request, user auth.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	h, err := s.Hosts.Delete(r.Context(), user, id)
	if err != nil {
		writeHostError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, toHostJSON(h))
}

// listHostDeployments lists the Deployments on a Docker host, for its page.
func (s *server) listHostDeployments(w http.ResponseWriter, r *http.Request, user auth.User) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	list, err := s.Deployments.ListOnHost(r.Context(), user, id)
	if err != nil {
		writeHostError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toDeploymentsJSON(list))
}

func writeHostError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *hosts.ValidationError
	switch {
	case errors.As(err, &verr):
		writeError(w, http.StatusBadRequest, verr.Msg)
	case errors.Is(err, hosts.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, hosts.ErrNameTaken), errors.Is(err, hosts.ErrBusy), errors.Is(err, hosts.ErrHasDeployments):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, hosts.ErrActionFailed):
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		writeInternalError(w, r, err)
	}
}
