// Package routing is the Runtime Oblak actually uses once Deployments run on
// Docker hosts (ADR-0008). It looks up each Deployment's Docker host and sends
// the call to that host's Runtime: the Docker agent on the VM, or a fake
// runtime per host when Proxmox is faked. Deployments without a Docker host
// (created before Docker hosts existed) go to the local Runtime, as before.
//
// The deployments package doesn't know any of this: it still talks to one
// runtime.Runtime, keyed by Deployment id.
package routing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"sync"

	"oblak/internal/hosts"
	"oblak/internal/runtime"
	"oblak/internal/runtime/agent"
	"oblak/internal/runtime/fake"
)

// Lookup finds the Docker host a Deployment runs on.
type Lookup interface {
	// HostForDeployment returns the Docker host; ok is false for a local
	// Deployment (no Docker host) or one that no longer exists.
	HostForDeployment(ctx context.Context, deploymentID int64) (h hosts.Host, ok bool, err error)
}

// Connector returns the Runtime for a running Docker host.
type Connector func(h hosts.Host) (runtime.Runtime, error)

// Router is a runtime.Runtime that routes every call by Deployment id.
type Router struct {
	local   runtime.Runtime
	lookup  Lookup
	connect Connector

	mu    sync.Mutex
	conns map[int64]conn // Docker host id -> its Runtime
}

type conn struct {
	rt  runtime.Runtime
	key string // what it was built from; a different key means the VM changed
}

var _ runtime.Runtime = (*Router)(nil)

func New(local runtime.Runtime, lookup Lookup, connect Connector) *Router {
	return &Router{local: local, lookup: lookup, connect: connect, conns: map[int64]conn{}}
}

// Name reports the local Runtime's name: it's what decides whether Oblak
// shows its "test mode" badge for local Deployments.
func (r *Router) Name() string { return r.local.Name() }

func (r *Router) Deploy(ctx context.Context, spec runtime.Spec) error {
	rt, err := r.runtimeFor(ctx, spec.DeploymentID)
	if err != nil {
		return err
	}
	return rt.Deploy(ctx, spec)
}

func (r *Router) Start(ctx context.Context, id int64) error {
	rt, err := r.runtimeFor(ctx, id)
	if err != nil {
		return err
	}
	return rt.Start(ctx, id)
}

func (r *Router) Stop(ctx context.Context, id int64) error {
	rt, err := r.runtimeFor(ctx, id)
	if err != nil {
		return err
	}
	return rt.Stop(ctx, id)
}

// Remove on a Docker host that isn't running succeeds without doing anything:
// a host being deleted takes its containers with it, and a stopped host can't
// be reached. A container left on a stopped host goes when the host is deleted.
func (r *Router) Remove(ctx context.Context, id int64) error {
	rt, err := r.runtimeFor(ctx, id)
	if errors.Is(err, runtime.ErrUnavailable) {
		slog.Info("remove: docker host not running, nothing to remove there", "deployment", id)
		return nil
	}
	if err != nil {
		return err
	}
	return rt.Remove(ctx, id)
}

func (r *Router) State(ctx context.Context, id int64) (runtime.State, error) {
	rt, err := r.runtimeFor(ctx, id)
	if err != nil {
		return "", err
	}
	return rt.State(ctx, id)
}

func (r *Router) Logs(ctx context.Context, id int64, tail int) (string, error) {
	rt, err := r.runtimeFor(ctx, id)
	if err != nil {
		return "", err
	}
	return rt.Logs(ctx, id, tail)
}

// runtimeFor returns the Runtime the Deployment lives in, or ErrUnavailable if
// its Docker host isn't running.
func (r *Router) runtimeFor(ctx context.Context, deploymentID int64) (runtime.Runtime, error) {
	h, ok, err := r.lookup.HostForDeployment(ctx, deploymentID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return r.local, nil
	}
	if h.Status != hosts.StatusRunning {
		return nil, runtime.ErrUnavailable
	}

	key := h.IP + "|" + h.AgentCertSHA256 + "|" + h.AgentToken
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.conns[h.ID]; ok && c.key == key {
		return c.rt, nil
	}
	rt, err := r.connect(h)
	if err != nil {
		return nil, fmt.Errorf("connect to docker host %d: %w", h.ID, err)
	}
	if old, ok := r.conns[h.ID]; ok {
		closeIdle(old.rt)
	}
	r.conns[h.ID] = conn{rt: rt, key: key}
	return rt, nil
}

// AgentConnector reaches a Docker host's agent on port, trusting only the
// certificate recorded during provisioning (ADR-0007).
func AgentConnector(port int) Connector {
	return func(h hosts.Host) (runtime.Runtime, error) {
		return agent.New(net.JoinHostPort(h.IP, strconv.Itoa(port)), h.AgentToken, h.AgentCertSHA256)
	}
}

// FakeConnector gives every Docker host its own fake runtime, for when Proxmox
// is faked and the VMs, and so their agents, don't exist. A host whose VM is
// rebuilt (new IP or certificate) gets a fresh, empty one, as a real new VM
// would have no containers.
func FakeConnector() Connector {
	return func(h hosts.Host) (runtime.Runtime, error) {
		return fake.New(), nil
	}
}

func closeIdle(rt runtime.Runtime) {
	if c, ok := rt.(interface{ Close() }); ok {
		c.Close()
	}
}
