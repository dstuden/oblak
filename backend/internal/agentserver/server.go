// Package agentserver is the Docker agent's HTTP API (ADR-0007): it exposes a
// runtime.Runtime, one endpoint per method, to Oblak. The contract is in
// internal/agentapi; cmd/oblak-agent wires it to the real Docker runtime.
//
// It knows nothing about Users, Projects or Plans and keeps no state of its
// own. It only checks the token and serializes changes to each Deployment.
package agentserver

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	"oblak/internal/agentapi"
	"oblak/internal/runtime"
)

// maxLogTail caps ?tail=, so one request can't ask for a container's whole history.
const maxLogTail = 5000

// TokenSource returns the token Oblak must present. An empty token means the
// agent isn't provisioned yet: every request is refused with not_ready.
type TokenSource func() (string, error)

// TokenFile reads the token from path on every request, so the agent picks it
// up as soon as Oblak writes it, without a restart. A missing file counts as
// "not provisioned yet".
func TokenFile(path string) TokenSource {
	return func() (string, error) {
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return strings.TrimSpace(string(b)), err
	}
}

// StaticToken always returns token. For tests.
func StaticToken(token string) TokenSource {
	return func() (string, error) { return token, nil }
}

type server struct {
	rt      runtime.Runtime
	token   TokenSource
	version string
	locks   sync.Map // Deployment id -> *sync.Mutex
}

// New returns the agent's handler for rt. version is reported by /v1/health.
func New(rt runtime.Runtime, token TokenSource, version string) http.Handler {
	s := &server{rt: rt, token: token, version: version}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.health)
	mux.HandleFunc("PUT /v1/deployments/{id}", s.withID(s.deploy))
	mux.HandleFunc("POST /v1/deployments/{id}/start", s.withID(s.start))
	mux.HandleFunc("POST /v1/deployments/{id}/stop", s.withID(s.stop))
	mux.HandleFunc("DELETE /v1/deployments/{id}", s.withID(s.remove))
	mux.HandleFunc("GET /v1/deployments/{id}/state", s.withID(s.state))
	mux.HandleFunc("GET /v1/deployments/{id}/logs", s.withID(s.logs))
	return s.authenticate(mux)
}

// authenticate checks the bearer token before anything else, including 404s,
// so an unauthenticated caller learns nothing about the API.
func (s *server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want, err := s.token()
		if err != nil {
			slog.Error("read agent token", "err", err)
			writeError(w, http.StatusInternalServerError, agentapi.CodeInternal, "cannot read the agent token")
			return
		}
		if want == "" {
			writeError(w, http.StatusServiceUnavailable, agentapi.CodeNotReady, "the agent has no token yet")
			return
		}
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			writeError(w, http.StatusUnauthorized, agentapi.CodeUnauthorized, "missing or wrong token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, agentapi.Health{AgentVersion: s.version, Runtime: s.rt.Name()})
}

type idHandler func(w http.ResponseWriter, r *http.Request, id int64)

func (s *server) withID(h idHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, agentapi.CodeBadRequest, "deployment id must be a positive number")
			return
		}
		h(w, r, id)
	}
}

// lock serializes changes to one Deployment. Oblak already locks per
// Deployment; this is the safety net if two Oblak processes overlap, e.g.
// during a restart.
func (s *server) lock(id int64) *sync.Mutex {
	m, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

func (s *server) deploy(w http.ResponseWriter, r *http.Request, id int64) {
	var in agentapi.Spec
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, agentapi.CodeBadRequest, "invalid spec: "+err.Error())
		return
	}
	t := runtime.SourceType(in.Type)
	if t != runtime.SourceImage && t != runtime.SourceCompose {
		writeError(w, http.StatusBadRequest, agentapi.CodeBadRequest, `type must be "image" or "compose"`)
		return
	}
	spec := runtime.Spec{
		DeploymentID:  id,
		Type:          t,
		Image:         in.Image,
		ContainerPort: in.ContainerPort,
		HostPort:      in.HostPort,
		Env:           in.Env,
		ComposeYAML:   in.ComposeYAML,
		CPUs:          in.CPUs,
		MemoryMB:      in.MemoryMB,
	}
	l := s.lock(id)
	l.Lock()
	defer l.Unlock()
	s.done(w, s.rt.Deploy(r.Context(), spec))
}

func (s *server) start(w http.ResponseWriter, r *http.Request, id int64) {
	l := s.lock(id)
	l.Lock()
	defer l.Unlock()
	s.done(w, s.rt.Start(r.Context(), id))
}

func (s *server) stop(w http.ResponseWriter, r *http.Request, id int64) {
	l := s.lock(id)
	l.Lock()
	defer l.Unlock()
	s.done(w, s.rt.Stop(r.Context(), id))
}

func (s *server) remove(w http.ResponseWriter, r *http.Request, id int64) {
	l := s.lock(id)
	l.Lock()
	defer l.Unlock()
	s.done(w, s.rt.Remove(r.Context(), id))
}

func (s *server) state(w http.ResponseWriter, r *http.Request, id int64) {
	st, err := s.rt.State(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, agentapi.StateResponse{State: string(st)})
}

func (s *server) logs(w http.ResponseWriter, r *http.Request, id int64) {
	tail := 200
	if v := r.URL.Query().Get("tail"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLogTail {
			writeError(w, http.StatusBadRequest, agentapi.CodeBadRequest, "tail must be between 1 and "+strconv.Itoa(maxLogTail))
			return
		}
		tail = n
	}
	out, err := s.rt.Logs(r.Context(), id, tail)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(out))
}

// done answers 204 on success.
func (s *server) done(w http.ResponseWriter, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fail maps a Runtime error to its response. ErrMissing keeps its meaning
// across the wire; anything else is the Runtime's own message, which Oblak
// shows on the Deployment the way it showed local Docker errors before.
func (s *server) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, runtime.ErrMissing) {
		writeError(w, http.StatusNotFound, agentapi.CodeMissing, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, agentapi.CodeInternal, err.Error())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	var body agentapi.ErrorResponse
	body.Error.Code, body.Error.Message = code, msg
	writeJSON(w, status, body)
}
