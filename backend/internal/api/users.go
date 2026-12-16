package api

import (
	"errors"
	"net/http"
	"time"

	"oblak/internal/auth"
	"oblak/internal/deployments"
	"oblak/internal/hosts"
)

type usageJSON struct {
	Projects     int `json:"projects"`
	Deployments  int `json:"deployments"`
	Running      int `json:"running"` // running Deployments
	Hosts        int `json:"hosts"`
	RunningHosts int `json:"runningHosts"`
	// MonthlyCostEURCents adds up running Deployments and running Docker hosts.
	MonthlyCostEURCents int `json:"monthlyCostEurCents"`
}

// getMyProfile returns the logged-in User with a summary of what they own.
func (s *server) getMyProfile(w http.ResponseWriter, r *http.Request, user auth.User) {
	list, err := s.Projects.List(r.Context(), user)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	usage, err := s.Deployments.UsageFor(r.Context(), user)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	hostUsage, err := s.Hosts.UsageFor(r.Context(), user)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		userJSON
		Usage usageJSON `json:"usage"`
	}{toUserJSON(user), usageJSON{
		Projects:            len(list),
		Deployments:         usage.Deployments,
		Running:             usage.Running,
		Hosts:               hostUsage.Hosts,
		RunningHosts:        hostUsage.Running,
		MonthlyCostEURCents: usage.MonthlyCostEURCents + hostUsage.MonthlyCostEURCents,
	}})
}

// deleteMe deletes the logged-in User and everything they own. Needs their password.
func (s *server) deleteMe(w http.ResponseWriter, r *http.Request, user auth.User) {
	var in struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	err := s.Auth.DeleteUser(r.Context(), user, in.Password)
	switch {
	case errors.Is(err, auth.ErrWrongPassword), errors.Is(err, auth.ErrAdminUndeletable):
		writeError(w, http.StatusForbidden, err.Error())
		return
	case errors.Is(err, deployments.ErrBusy):
		writeError(w, http.StatusConflict, "a deployment is still being deployed, try again in a moment")
		return
	case errors.Is(err, hosts.ErrBusy):
		writeError(w, http.StatusConflict, "a docker host is still being provisioned or deleted, try again in a moment")
		return
	case err != nil:
		writeInternalError(w, r, err)
		return
	}
	s.setSessionCookie(w, "", time.Unix(0, 0))
	w.WriteHeader(http.StatusNoContent)
}
