package api

import (
	"errors"
	"net/http"
	"time"

	"oblak/internal/auth"
)

const sessionCookie = "oblak_session"

type userJSON struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	IsAdmin   bool      `json:"isAdmin"`
	CreatedAt time.Time `json:"createdAt"`
}

func toUserJSON(u auth.User) userJSON {
	return userJSON{ID: u.ID, Email: u.Email, IsAdmin: u.IsAdmin, CreatedAt: u.CreatedAt}
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// register creates a User and logs them in straight away.
func (s *server) register(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !decodeJSON(w, r, &in) {
		return
	}

	user, err := s.Auth.Register(r.Context(), in.Email, in.Password)
	var verr *auth.ValidationError
	switch {
	case errors.As(err, &verr):
		writeError(w, http.StatusBadRequest, verr.Msg)
		return
	case errors.Is(err, auth.ErrEmailTaken):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		writeInternalError(w, r, err)
		return
	}

	token, expiresAt, err := s.Auth.NewSession(r.Context(), user.ID)
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	s.setSessionCookie(w, token, expiresAt)
	writeJSON(w, http.StatusCreated, toUserJSON(user))
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !decodeJSON(w, r, &in) {
		return
	}

	user, token, expiresAt, err := s.Auth.Login(r.Context(), in.Email, in.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if err != nil {
		writeInternalError(w, r, err)
		return
	}
	s.setSessionCookie(w, token, expiresAt)
	writeJSON(w, http.StatusOK, toUserJSON(user))
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.Auth.Logout(r.Context(), c.Value); err != nil {
			writeInternalError(w, r, err)
			return
		}
	}
	s.setSessionCookie(w, "", time.Unix(0, 0))
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) me(w http.ResponseWriter, r *http.Request, user auth.User) {
	writeJSON(w, http.StatusOK, toUserJSON(user))
}

// authedHandler is a handler that runs only for a logged-in User.
type authedHandler func(w http.ResponseWriter, r *http.Request, user auth.User)

// requireUser resolves the session cookie to a User, or answers 401.
func (s *server) requireUser(h authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "not logged in")
			return
		}
		user, err := s.Auth.Authenticate(r.Context(), c.Value)
		if errors.Is(err, auth.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "not logged in")
			return
		}
		if err != nil {
			writeInternalError(w, r, err)
			return
		}
		h(w, r, user)
	}
}

// setSessionCookie sets (or, with a past expiry, clears) the session cookie.
// SameSite=Lax keeps other sites from sending it on cross-site POSTs (CSRF).
// Not Secure: the demo runs on plain http://localhost.
func (s *server) setSessionCookie(w http.ResponseWriter, token string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}
