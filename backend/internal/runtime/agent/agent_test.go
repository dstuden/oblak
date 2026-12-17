package agent_test

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"oblak/internal/agentapi"
	"oblak/internal/agentserver"
	"oblak/internal/runtime"
	"oblak/internal/runtime/agent"
	"oblak/internal/runtime/fake"
)

// These are contract tests: the real agent server, wrapping the fake runtime,
// called through the real client over real TLS. They prove both sides agree
// on the protocol without Docker or a VM.

const token = "s3cret-token"

// recorder wraps a Runtime and remembers the Specs and how many calls arrived.
type recorder struct {
	runtime.Runtime
	mu    sync.Mutex
	specs []runtime.Spec
	calls int
}

func (r *recorder) Deploy(ctx context.Context, spec runtime.Spec) error {
	r.mu.Lock()
	r.specs = append(r.specs, spec)
	r.calls++
	r.mu.Unlock()
	return r.Runtime.Deploy(ctx, spec)
}

func (r *recorder) State(ctx context.Context, id int64) (runtime.State, error) {
	r.mu.Lock()
	r.calls++
	r.mu.Unlock()
	return r.Runtime.State(ctx, id)
}

type agentFixture struct {
	addr        string
	fingerprint string
	rec         *recorder
}

// startAgent runs the agent server on a TLS listener with its own
// self-signed certificate, as on a Docker host.
func startAgent(t *testing.T, tokens agentserver.TokenSource) agentFixture {
	t.Helper()
	certPEM, keyPEM, err := agentapi.NewSelfSignedCert()
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	fp, err := agentapi.FingerprintPEM(certPEM)
	if err != nil {
		t.Fatal(err)
	}

	rt := fake.New()
	rt.DeployDelay = 0
	rec := &recorder{Runtime: rt}
	srv := httptest.NewUnstartedServer(agentserver.New(rec, tokens, "test-version"))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return agentFixture{addr: srv.Listener.Addr().String(), fingerprint: fp, rec: rec}
}

func newClient(t *testing.T, addr, tok, fingerprint string) *agent.Client {
	t.Helper()
	c, err := agent.New(addr, tok, fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestLifecycleThroughTheAgent(t *testing.T) {
	ctx := context.Background()
	a := startAgent(t, agentserver.StaticToken(token))
	c := newClient(t, a.addr, token, a.fingerprint)

	spec := runtime.Spec{
		DeploymentID: 42, Type: runtime.SourceImage, Image: "nginx:alpine",
		ContainerPort: 80, HostPort: 20000, Env: map[string]string{"MODE": "prod"},
		CPUs: 0.5, MemoryMB: 256,
	}
	if err := c.Deploy(ctx, spec); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	if got := a.rec.specs[0]; !reflect.DeepEqual(got, spec) {
		t.Fatalf("spec arrived as %+v, want %+v", got, spec)
	}

	steps := []struct {
		name string
		do   func() error
		want runtime.State
	}{
		{"after deploy", func() error { return nil }, runtime.StateRunning},
		{"stop", func() error { return c.Stop(ctx, 42) }, runtime.StateNotRunning},
		{"start", func() error { return c.Start(ctx, 42) }, runtime.StateRunning},
		{"remove", func() error { return c.Remove(ctx, 42) }, runtime.StateMissing},
	}
	for _, s := range steps {
		if err := s.do(); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if st, err := c.State(ctx, 42); err != nil || st != s.want {
			t.Fatalf("%s: state = %q, %v; want %q", s.name, st, err, s.want)
		}
	}
}

func TestMissingKeepsItsMeaning(t *testing.T) {
	ctx := context.Background()
	a := startAgent(t, agentserver.StaticToken(token))
	c := newClient(t, a.addr, token, a.fingerprint)

	if err := c.Start(ctx, 7); !errors.Is(err, runtime.ErrMissing) {
		t.Fatalf("Start of unknown: err = %v, want runtime.ErrMissing", err)
	}
	if _, err := c.Logs(ctx, 7, 50); !errors.Is(err, runtime.ErrMissing) {
		t.Fatalf("Logs of unknown: err = %v, want runtime.ErrMissing", err)
	}
	if err := c.Remove(ctx, 7); err != nil {
		t.Fatalf("Remove of unknown must succeed, got %v", err)
	}
}

func TestLogsAndDeployErrorsCrossTheWire(t *testing.T) {
	ctx := context.Background()
	a := startAgent(t, agentserver.StaticToken(token))
	c := newClient(t, a.addr, token, a.fingerprint)

	if err := c.Deploy(ctx, runtime.Spec{DeploymentID: 1, Type: runtime.SourceImage, Image: "nginx:alpine", ContainerPort: 80, HostPort: 20001}); err != nil {
		t.Fatal(err)
	}
	logs, err := c.Logs(ctx, 1, 50)
	if err != nil || logs == "" {
		t.Fatalf("Logs = %q, %v; want some output", logs, err)
	}

	// "fail" in the image name makes the fake runtime fail; its message is
	// what Oblak will show on the Deployment.
	err = c.Deploy(ctx, runtime.Spec{DeploymentID: 2, Type: runtime.SourceImage, Image: "fail/demo", ContainerPort: 80, HostPort: 20002})
	if err == nil || !strings.Contains(err.Error(), "pull access denied") {
		t.Fatalf("failing Deploy: err = %v, want the runtime's message", err)
	}
}

func TestHealth(t *testing.T) {
	a := startAgent(t, agentserver.StaticToken(token))
	h, err := newClient(t, a.addr, token, a.fingerprint).Health(context.Background())
	if err != nil || h.Runtime != "fake" || h.AgentVersion != "test-version" {
		t.Fatalf("Health = %+v, %v", h, err)
	}
}

func TestWrongCertificateIsRefusedBeforeAnythingIsSent(t *testing.T) {
	a := startAgent(t, agentserver.StaticToken(token))
	other, _, _ := agentapi.NewSelfSignedCert()
	wrongPin, _ := agentapi.FingerprintPEM(other)

	c := newClient(t, a.addr, token, wrongPin)
	_, err := c.State(context.Background(), 1)
	if !errors.Is(err, agent.ErrCertMismatch) {
		t.Fatalf("err = %v, want ErrCertMismatch", err)
	}
	if a.rec.calls != 0 {
		t.Fatalf("the agent received %d calls despite the wrong certificate", a.rec.calls)
	}
}

func TestTokenChecks(t *testing.T) {
	ctx := context.Background()

	a := startAgent(t, agentserver.StaticToken(token))
	if _, err := newClient(t, a.addr, "wrong", a.fingerprint).State(ctx, 1); err == nil || !strings.Contains(err.Error(), "wrong token") {
		t.Fatalf("wrong token: err = %v", err)
	}
	if a.rec.calls != 0 {
		t.Fatalf("the runtime was called %d times with a wrong token", a.rec.calls)
	}

	// Before Oblak has written the token, the agent refuses everything.
	unprovisioned := startAgent(t, agentserver.StaticToken(""))
	if _, err := newClient(t, unprovisioned.addr, token, unprovisioned.fingerprint).State(ctx, 1); err == nil || !strings.Contains(err.Error(), "no token yet") {
		t.Fatalf("unprovisioned agent: err = %v", err)
	}
}

func TestNewNeedsTokenAndPin(t *testing.T) {
	if _, err := agent.New("10.0.0.1:7070", "", "abc"); err == nil {
		t.Fatal("New without a token succeeded")
	}
	if _, err := agent.New("10.0.0.1:7070", "tok", ""); err == nil {
		t.Fatal("New without a fingerprint succeeded")
	}
}
