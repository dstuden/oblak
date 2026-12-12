//go:build docker

// Integration tests against a real Docker engine. Opt in with:
//
//	make test-docker   (or: go test -tags docker ./internal/runtime/docker/)
//
// They pull nginx:alpine the first time.
package docker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"oblak/internal/runtime"
)

func newRuntime(t *testing.T) *Runtime {
	t.Helper()
	r, err := New(context.Background())
	if err != nil {
		t.Skipf("docker not available: %v", err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

// testID picks a Deployment id no real Oblak database will use.
func testID(n int) int64 {
	return int64(9_000_000 + os.Getpid()%100_000*10 + n)
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func waitHTTP(t *testing.T, url string) *http.Response {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		res, err := http.Get(url)
		if err == nil {
			return res
		}
		if time.Now().After(deadline) {
			t.Fatalf("GET %s: %v", url, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestImageLifecycle(t *testing.T) {
	r := newRuntime(t)
	ctx := context.Background()
	id := testID(1)
	port := freePort(t)
	t.Cleanup(func() { r.Remove(context.Background(), id) })

	err := r.Deploy(ctx, runtime.Spec{
		DeploymentID:  id,
		Type:          runtime.SourceImage,
		Image:         "nginx:alpine",
		ContainerPort: 80,
		HostPort:      port,
		Env:           map[string]string{"OBLAK_TEST": "1"},
		CPUs:          0.5,
		MemoryMB:      256,
	})
	if err != nil {
		t.Fatal(err)
	}

	res := waitHTTP(t, fmt.Sprintf("http://127.0.0.1:%d/", port))
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("nginx answered %d", res.StatusCode)
	}

	if state, err := r.State(ctx, id); err != nil || state != runtime.StateRunning {
		t.Fatalf("state = %q, %v; want running", state, err)
	}

	// Plan limits and env are applied to the container.
	c, err := r.find(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	inspect, err := r.cli.ContainerInspect(ctx, c.ID, client.ContainerInspectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	hc := inspect.Container.HostConfig
	if hc.NanoCPUs != 500_000_000 || hc.Memory != 256<<20 {
		t.Errorf("limits = %d nanoCPUs, %d bytes; want 0.5 CPU, 256 MB", hc.NanoCPUs, hc.Memory)
	}
	for _, bindings := range hc.PortBindings {
		for _, b := range bindings {
			if b.HostIP != publishIP {
				t.Errorf("port published on %v, want %v only", b.HostIP, publishIP)
			}
		}
	}
	if !contains(inspect.Container.Config.Env, "OBLAK_TEST=1") {
		t.Errorf("env %v missing OBLAK_TEST=1", inspect.Container.Config.Env)
	}

	logs, err := r.Logs(ctx, id, 50)
	if err != nil || !strings.Contains(logs, "nginx") {
		t.Errorf("logs = %q, %v; want nginx startup output", logs, err)
	}

	if err := r.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	if state, _ := r.State(ctx, id); state != runtime.StateNotRunning {
		t.Fatalf("after stop state = %q, want not_running", state)
	}
	if err := r.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if state, _ := r.State(ctx, id); state != runtime.StateRunning {
		t.Fatalf("after start state = %q, want running", state)
	}

	// Redeploying replaces the old container instead of clashing with it.
	if err := r.Deploy(ctx, runtime.Spec{
		DeploymentID: id, Type: runtime.SourceImage, Image: "nginx:alpine",
		ContainerPort: 80, HostPort: port, CPUs: 0.5, MemoryMB: 256,
	}); err != nil {
		t.Fatalf("redeploy: %v", err)
	}
	if list, _ := r.list(ctx, id); len(list) != 1 {
		t.Fatalf("after redeploy %d containers, want 1", len(list))
	}

	if err := r.Remove(ctx, id); err != nil {
		t.Fatal(err)
	}
	if state, _ := r.State(ctx, id); state != runtime.StateMissing {
		t.Fatalf("after remove state = %q, want missing", state)
	}
	if err := r.Remove(ctx, id); err != nil {
		t.Fatalf("second remove should be a no-op: %v", err)
	}
	if err := r.Stop(ctx, id); !errors.Is(err, runtime.ErrMissing) {
		t.Fatalf("stop missing = %v, want ErrMissing", err)
	}
}

func TestCrashedContainerIsNotRunning(t *testing.T) {
	r := newRuntime(t)
	ctx := context.Background()
	id := testID(2)
	t.Cleanup(func() { r.Remove(context.Background(), id) })

	err := r.Deploy(ctx, runtime.Spec{
		DeploymentID: id, Type: runtime.SourceImage, Image: "nginx:alpine",
		ContainerPort: 80, HostPort: freePort(t), CPUs: 0.5, MemoryMB: 256,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Kill it behind Oblak's back, as if the process crashed.
	c, err := r.find(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.cli.ContainerKill(ctx, c.ID, client.ContainerKillOptions{}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		state, err := r.State(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if state == runtime.StateNotRunning {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("state = %q after kill, want not_running", state)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestDeployUnknownImageFails(t *testing.T) {
	r := newRuntime(t)
	err := r.Deploy(context.Background(), runtime.Spec{
		DeploymentID: testID(3), Type: runtime.SourceImage,
		Image: "oblak-test/does-not-exist:never", ContainerPort: 80, HostPort: freePort(t),
	})
	if err == nil {
		r.Remove(context.Background(), testID(3))
		t.Fatal("deploying a nonexistent image succeeded")
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
