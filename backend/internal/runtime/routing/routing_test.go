package routing_test

import (
	"context"
	"errors"
	"testing"

	"oblak/internal/hosts"
	"oblak/internal/runtime"
	"oblak/internal/runtime/fake"
	"oblak/internal/runtime/routing"
)

// lookup maps Deployment ids to Docker hosts; anything else is local.
type lookup map[int64]hosts.Host

func (l lookup) HostForDeployment(_ context.Context, id int64) (hosts.Host, bool, error) {
	h, ok := l[id]
	return h, ok, nil
}

func spec(id int64) runtime.Spec {
	return runtime.Spec{DeploymentID: id, Type: runtime.SourceImage, Image: "nginx", ContainerPort: 80, HostPort: 20000 + int(id)}
}

func TestRoutesByDeployment(t *testing.T) {
	ctx := context.Background()
	local := fake.New()
	local.DeployDelay = 0
	onHost := hosts.Host{ID: 7, Status: hosts.StatusRunning, IP: "10.0.0.7", AgentCertSHA256: "aa", AgentToken: "t"}
	l := lookup{2: onHost}

	connects := 0
	hostRT := fake.New()
	hostRT.DeployDelay = 0
	r := routing.New(local, l, func(h hosts.Host) (runtime.Runtime, error) {
		connects++
		return hostRT, nil
	})

	if err := r.Deploy(ctx, spec(1)); err != nil { // local
		t.Fatal(err)
	}
	if err := r.Deploy(ctx, spec(2)); err != nil { // on host 7
		t.Fatal(err)
	}
	if st, _ := local.State(ctx, 1); st != runtime.StateRunning {
		t.Fatalf("local deployment state on local runtime = %s", st)
	}
	if st, _ := local.State(ctx, 2); st != runtime.StateMissing {
		t.Fatal("host deployment ended up on the local runtime")
	}
	if st, _ := hostRT.State(ctx, 2); st != runtime.StateRunning {
		t.Fatal("host deployment isn't on the host's runtime")
	}

	// The connection is reused until the VM changes.
	r.State(ctx, 2)
	if connects != 1 {
		t.Fatalf("connected %d times, want 1", connects)
	}
	onHost.IP = "10.0.0.8" // rebuilt VM
	l[2] = onHost
	r.State(ctx, 2)
	if connects != 2 {
		t.Fatalf("after the VM changed: connected %d times, want 2", connects)
	}
}

func TestHostNotRunning(t *testing.T) {
	ctx := context.Background()
	l := lookup{3: {ID: 7, Status: hosts.StatusStopped}}
	r := routing.New(fake.New(), l, func(hosts.Host) (runtime.Runtime, error) {
		t.Fatal("connected to a stopped host")
		return nil, nil
	})

	if _, err := r.State(ctx, 3); !errors.Is(err, runtime.ErrUnavailable) {
		t.Fatalf("State: err = %v, want ErrUnavailable", err)
	}
	if err := r.Deploy(ctx, spec(3)); !errors.Is(err, runtime.ErrUnavailable) {
		t.Fatalf("Deploy: err = %v, want ErrUnavailable", err)
	}
	// Removing from a host that isn't running succeeds: nothing to reach.
	if err := r.Remove(ctx, 3); err != nil {
		t.Fatalf("Remove: %v, want nil", err)
	}
}
