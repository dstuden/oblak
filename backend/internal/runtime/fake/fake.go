// Package fake is an in-memory Runtime: nothing really runs. It powers UI
// development, tests, and demos on machines without Docker.
//
// Demo trick: an image whose name contains "fail" fails to deploy, so the
// failed state can be shown on purpose.
package fake

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"oblak/internal/runtime"
)

// Runtime is the fake Runtime. The zero value is not usable; call New.
type Runtime struct {
	// DeployDelay simulates pulling and starting. Tests set it to 0.
	DeployDelay time.Duration

	mu    sync.Mutex
	items map[int64]*item
}

type item struct {
	running bool
	logs    []string
}

var _ runtime.Runtime = (*Runtime)(nil)

func New() *Runtime {
	return &Runtime{DeployDelay: 2 * time.Second, items: map[int64]*item{}}
}

func (r *Runtime) Name() string { return "fake" }

func (r *Runtime) Deploy(ctx context.Context, spec runtime.Spec) error {
	select {
	case <-time.After(r.DeployDelay):
	case <-ctx.Done():
		return ctx.Err()
	}

	what := spec.Image
	if spec.Type == runtime.SourceCompose {
		what = "compose project"
	}
	if strings.Contains(spec.Image, "fail") {
		return fmt.Errorf("simulated failure: pull access denied for %s", spec.Image)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	it := &item{running: true}
	it.log("[fake] pulling %s", what)
	it.log("[fake] creating container (%.1f CPU, %d MB)", spec.CPUs, spec.MemoryMB)
	if spec.Type == runtime.SourceImage {
		it.log("[fake] publishing port %d -> %d", spec.HostPort, spec.ContainerPort)
	}
	it.log("[fake] started")
	r.items[spec.DeploymentID] = it
	return nil
}

func (r *Runtime) Start(ctx context.Context, id int64) error {
	return r.setRunning(id, true, "[fake] started")
}

func (r *Runtime) Stop(ctx context.Context, id int64) error {
	return r.setRunning(id, false, "[fake] stopped")
}

func (r *Runtime) Remove(ctx context.Context, id int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.items, id)
	return nil
}

func (r *Runtime) State(ctx context.Context, id int64) (runtime.State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	it, ok := r.items[id]
	switch {
	case !ok:
		return runtime.StateMissing, nil
	case it.running:
		return runtime.StateRunning, nil
	default:
		return runtime.StateNotRunning, nil
	}
}

func (r *Runtime) Logs(ctx context.Context, id int64, tail int) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	it, ok := r.items[id]
	if !ok {
		return "", runtime.ErrMissing
	}
	lines := it.logs
	if tail > 0 && len(lines) > tail {
		lines = lines[len(lines)-tail:]
	}
	return strings.Join(lines, "\n"), nil
}

// Crash simulates a container dying on its own. For tests and demos.
func (r *Runtime) Crash(id int64) {
	_ = r.setRunning(id, false, "[fake] process exited with code 137")
}

func (r *Runtime) setRunning(id int64, running bool, msg string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	it, ok := r.items[id]
	if !ok {
		return runtime.ErrMissing
	}
	it.running = running
	it.log("%s", msg)
	return nil
}

func (it *item) log(format string, args ...any) {
	it.logs = append(it.logs, time.Now().Format(time.TimeOnly)+" "+fmt.Sprintf(format, args...))
}
