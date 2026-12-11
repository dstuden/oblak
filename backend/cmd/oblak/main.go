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

	"oblak/internal/api"
	"oblak/internal/auth"
	"oblak/internal/config"
	"oblak/internal/projects"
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

	authSvc := auth.NewService(st)
	if err := seedAdmin(ctx, authSvc, cfg); err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.Handle("/api/", api.NewHandler(api.Deps{
		Runtime:  string(cfg.Runtime),
		Auth:     authSvc,
		Projects: projects.NewService(st),
	}))
	mux.Handle("/", web.Handler())

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errc := make(chan error, 1)
	go func() {
		slog.Info("oblak listening", "addr", cfg.Addr, "runtime", cfg.Runtime)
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
