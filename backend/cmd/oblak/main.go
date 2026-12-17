// Command oblak runs the Oblak cloud panel: the JSON API and, in production
// builds, the embedded web UI.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"oblak/internal/agentapi"
	"oblak/internal/api"
	"oblak/internal/auth"
	"oblak/internal/config"
	"oblak/internal/deployments"
	"oblak/internal/hosts"
	"oblak/internal/projects"
	"oblak/internal/proxmox"
	pxfake "oblak/internal/proxmox/fake"
	"oblak/internal/runtime"
	"oblak/internal/runtime/docker"
	"oblak/internal/runtime/fake"
	"oblak/internal/runtime/routing"
	"oblak/internal/store"
	"oblak/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("oblak stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()

	rt, closeRuntime := newRuntime(ctx, cfg)
	defer closeRuntime()

	px := newProxmox(cfg)
	hostSvc := hosts.NewService(st, px, hosts.Settings{
		Template: proxmox.VMID(cfg.ProxmoxTemplate),
		Pool:     cfg.ProxmoxPool,
		Bridge:   cfg.ProxmoxBridge,
		VLANTag:  cfg.ProxmoxVLAN,
		CIUser:   "oblak",
	})
	defer hostSvc.Close()
	if err := hostSvc.RecoverInterrupted(ctx); err != nil {
		return err
	}
	go hostSvc.RunStatusSync(ctx, statusSyncInterval)

	// Deployments run on their Docker host (ADR-0008); the router finds it.
	// Local Deployments, from before Docker hosts, stay on rt.
	router := routing.New(rt, st, newConnector(cfg))
	deploySvc := deployments.NewService(st, st, router, hostSvc)
	defer deploySvc.Close()
	if err := deploySvc.RecoverInterrupted(ctx); err != nil {
		return err
	}
	go deploySvc.RunStatusSync(ctx, statusSyncInterval)

	// Deleting a User tears down their Docker hosts first (it fails before
	// changing anything if one is busy), then their Projects, which tear down
	// their Deployments.
	projSvc := projects.NewService(st, deploySvc)
	authSvc := auth.NewService(st, auth.Teardowns{hostSvc, projSvc})
	if err := seedAdmin(ctx, authSvc, cfg); err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.Handle("/api/", api.NewHandler(api.Deps{
		Runtime:     rt.Name(),
		Proxmox:     string(cfg.Proxmox),
		Auth:        authSvc,
		Projects:    projSvc,
		Deployments: deploySvc,
		Hosts:       hostSvc,
	}))
	mux.Handle("/", web.Handler())

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errc := make(chan error, 1)
	go func() {
		slog.Info("oblak listening", "addr", cfg.Addr, "runtime", rt.Name(), "proxmox", cfg.Proxmox)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		slog.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

const statusSyncInterval = 10 * time.Second

// newRuntime picks the Runtime that runs Deployments. If Docker was asked for
// but can't be reached, it falls back to the fake Runtime so the panel still
// starts (the UI then shows the "testni način" badge).
func newRuntime(ctx context.Context, cfg config.Config) (runtime.Runtime, func()) {
	if cfg.Runtime == config.RuntimeDocker {
		rt, err := docker.New(ctx)
		if err == nil {
			return rt, func() { rt.Close() }
		}
		slog.Warn("falling back to the fake runtime: deployments will not really run", "err", err)
	}
	return fake.New(), func() {}
}

// newProxmox picks the Proxmox client that creates Docker hosts' VMs. Only
// the fake exists so far (config.Load rejects anything else); its VMs exist
// only in memory and disappear when Oblak stops.
func newProxmox(cfg config.Config) proxmox.Client {
	slog.Warn("using the fake Proxmox client: docker hosts are simulated in memory and vanish on restart")
	return pxfake.New()
}

// newConnector says how Oblak reaches a Docker host's Runtime. With the fake
// Proxmox there are no VMs and so no agents: every Docker host gets its own
// in-memory fake runtime instead.
func newConnector(cfg config.Config) routing.Connector {
	if cfg.Proxmox == config.ProxmoxFake {
		return routing.FakeConnector()
	}
	return routing.AgentConnector(agentapi.DefaultPort)
}

func seedAdmin(ctx context.Context, svc *auth.Service, cfg config.Config) error {
	created, err := svc.EnsureAdmin(ctx, cfg.AdminEmail, cfg.AdminPassword)
	if err != nil {
		return fmt.Errorf("seed admin: %w", err)
	}
	if created {
		slog.Info("created admin user", "email", cfg.AdminEmail)
	}
	if cfg.UsesDefaultAdminPassword() {
		slog.Warn("admin uses the default password; set OBLAK_ADMIN_PASSWORD for anything but local dev", "email", cfg.AdminEmail)
	}
	return nil
}
