// Command oblak-agent is the Docker agent (ADR-0007). It runs on every Docker
// host's VM and runs Deployments on that VM's Docker engine for Oblak.
//
// Configuration, all optional:
//
//	OBLAK_AGENT_ADDR        listen address            (default ":7070")
//	OBLAK_AGENT_TOKEN_FILE  token Oblak authenticates with (default /etc/oblak-agent/token)
//	OBLAK_AGENT_STATE_DIR   where its key and certificate live (default /var/lib/oblak-agent)
//	OBLAK_AGENT_RUNTIME     "docker" (default) or "fake" for testing without Docker
//	OBLAK_AGENT_PUBLISH_IP  where Deployments' ports are published (default 0.0.0.0, ADR-0008)
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"oblak/internal/agentapi"
	"oblak/internal/agentserver"
	"oblak/internal/runtime"
	"oblak/internal/runtime/docker"
	"oblak/internal/runtime/fake"
)

// version is set at build time: -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("oblak-agent stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	addr := env("OBLAK_AGENT_ADDR", ":"+strconv.Itoa(agentapi.DefaultPort))
	tokenFile := env("OBLAK_AGENT_TOKEN_FILE", agentapi.TokenPath)
	stateDir := env("OBLAK_AGENT_STATE_DIR", agentapi.StateDir)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// The certificate comes first: Oblak waits for cert.pem to appear and
	// reads it as the sign that the agent is up.
	cert, fingerprint, err := agentserver.LoadOrCreateCert(stateDir)
	if err != nil {
		return err
	}
	// Oblak writes the token through the guest agent, which can't create
	// directories. The systemd unit creates this one too; this covers
	// running the agent without it.
	if err := os.MkdirAll(filepath.Dir(tokenFile), 0o700); err != nil {
		return fmt.Errorf("create the token's directory: %w", err)
	}

	publishIP, err := netip.ParseAddr(env("OBLAK_AGENT_PUBLISH_IP", "0.0.0.0"))
	if err != nil {
		return fmt.Errorf("OBLAK_AGENT_PUBLISH_IP: %w", err)
	}
	rt, closeRT, err := newRuntime(ctx, env("OBLAK_AGENT_RUNTIME", "docker"), publishIP)
	if err != nil {
		return err
	}
	defer closeRT()

	srv := &http.Server{
		Addr:    addr,
		Handler: agentserver.New(rt, agentserver.TokenFile(tokenFile), version),
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS13,
		},
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: Deploy answers only when the image is pulled and
		// the container started, which can take minutes. Oblak sets the deadline.
	}

	errc := make(chan error, 1)
	go func() {
		slog.Info("oblak-agent listening", "addr", addr, "runtime", rt.Name(), "version", version, "cert_sha256", fingerprint)
		errc <- srv.ListenAndServeTLS("", "")
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// newRuntime picks the agent's Runtime. Unlike Oblak itself, the agent never
// falls back to the fake on its own: on a Docker host a missing Docker engine
// is an error to fix, not a demo mode, and a silent fallback would report
// Deployments as running when nothing runs.
func newRuntime(ctx context.Context, name string, publishIP netip.Addr) (runtime.Runtime, func(), error) {
	switch name {
	case "docker":
		// Unlike Oblak's local runtime, published on the VM's network: the
		// Deployments must be reachable from outside the VM (ADR-0008).
		rt, err := docker.New(ctx, docker.PublishOn(publishIP))
		if err != nil {
			return nil, nil, fmt.Errorf("connect to docker: %w", err)
		}
		return rt, func() { rt.Close() }, nil
	case "fake":
		slog.Warn("using the fake runtime: deployments will not really run")
		return fake.New(), func() {}, nil
	default:
		return nil, nil, fmt.Errorf(`OBLAK_AGENT_RUNTIME must be "docker" or "fake", got %q`, name)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
