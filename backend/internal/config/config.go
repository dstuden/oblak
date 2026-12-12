// Package config reads Oblak's settings from environment variables.
package config

import (
	"fmt"
	"os"
)

// Runtime selects which Runtime implementation runs Deployments.
type Runtime string

const (
	RuntimeDocker Runtime = "docker"
	RuntimeFake   Runtime = "fake"
)

// Config holds every setting Oblak reads at startup.
//
// Oblak is local-only (ADR-0004): the default address listens on loopback, and
// Deployments are published on loopback regardless of configuration.
type Config struct {
	Addr          string
	DBPath        string
	Runtime       Runtime
	AdminEmail    string
	AdminPassword string
}

const (
	defaultAdminEmail    = "admin@oblak.local"
	defaultAdminPassword = "admin"
)

// Load reads the configuration from the environment, applying defaults.
func Load() (Config, error) {
	cfg := Config{
		Addr:          env("OBLAK_ADDR", "127.0.0.1:8080"),
		DBPath:        env("OBLAK_DB", "oblak.db"),
		Runtime:       Runtime(env("OBLAK_RUNTIME", string(RuntimeDocker))),
		AdminEmail:    env("OBLAK_ADMIN_EMAIL", defaultAdminEmail),
		AdminPassword: env("OBLAK_ADMIN_PASSWORD", defaultAdminPassword),
	}

	switch cfg.Runtime {
	case RuntimeDocker, RuntimeFake:
	default:
		return Config{}, fmt.Errorf("OBLAK_RUNTIME must be %q or %q, got %q", RuntimeDocker, RuntimeFake, cfg.Runtime)
	}

	return cfg, nil
}

// UsesDefaultAdminPassword reports whether the insecure default admin password is in use.
func (c Config) UsesDefaultAdminPassword() bool {
	return c.AdminPassword == defaultAdminPassword
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
