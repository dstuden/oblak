// Package config reads Oblak's settings from environment variables.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Runtime selects which Runtime implementation runs Deployments.
type Runtime string

const (
	RuntimeDocker Runtime = "docker"
	RuntimeFake   Runtime = "fake"
)

// Proxmox selects the Proxmox client that creates Docker hosts' VMs (ADR-0005).
type Proxmox string

const (
	ProxmoxFake Proxmox = "fake" // in memory, for development and demos
	ProxmoxPVE  Proxmox = "pve"  // a real Proxmox VE (ADR-0009)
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

	// Docker hosts: which Proxmox client, and how their VMs are created.
	Proxmox         Proxmox
	ProxmoxTemplate int    // VM id of the Docker host template
	ProxmoxPool     string // resource pool for Oblak's VMs
	ProxmoxBridge   string // network bridge for the VMs' NIC
	ProxmoxVLAN     int    // VLAN tag of the tenant network; 0 = untagged
	ProxmoxStorage  string // storage for the VMs' disks; "" = the template's

	// The real Proxmox (only with OBLAK_PROXMOX=pve).
	ProxmoxURL         string // https://pve.lan:8006
	ProxmoxNode        string
	ProxmoxTokenID     string // oblak@pve!backend
	ProxmoxTokenSecret string
	ProxmoxFingerprint string // SHA-256 of Proxmox's certificate; "" = trust system CAs

	// SecretKey (base64) encrypts agent tokens in the database. If it's
	// empty, the key is read from SecretKeyFile, which is created on the
	// first start (ADR-0009).
	SecretKey     string
	SecretKeyFile string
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
		Proxmox:       Proxmox(env("OBLAK_PROXMOX", string(ProxmoxFake))),
		ProxmoxPool:   env("OBLAK_PROXMOX_POOL", "oblak"),
		ProxmoxBridge: env("OBLAK_PROXMOX_BRIDGE", "vmbr0"),

		ProxmoxStorage:     env("OBLAK_PROXMOX_STORAGE", ""),
		ProxmoxURL:         env("OBLAK_PROXMOX_URL", ""),
		ProxmoxNode:        env("OBLAK_PROXMOX_NODE", "pve"),
		ProxmoxTokenID:     env("OBLAK_PROXMOX_TOKEN_ID", ""),
		ProxmoxTokenSecret: env("OBLAK_PROXMOX_TOKEN_SECRET", ""),
		ProxmoxFingerprint: env("OBLAK_PROXMOX_FINGERPRINT", ""),

		SecretKey: env("OBLAK_SECRET_KEY", ""),
	}
	// The key file sits next to the database by default, so it lands in the
	// same volume; back them up together, store them apart.
	cfg.SecretKeyFile = env("OBLAK_SECRET_KEY_FILE", filepath.Join(filepath.Dir(cfg.DBPath), "oblak.key"))

	var err error
	if cfg.ProxmoxTemplate, err = envInt("OBLAK_PROXMOX_TEMPLATE", 9001, 100, 999_999_999); err != nil {
		return Config{}, err
	}
	if cfg.ProxmoxVLAN, err = envInt("OBLAK_PROXMOX_VLAN", 0, 0, 4094); err != nil {
		return Config{}, err
	}
	switch cfg.Proxmox {
	case ProxmoxFake:
	case ProxmoxPVE:
		var missing []string
		for key, v := range map[string]string{
			"OBLAK_PROXMOX_URL":          cfg.ProxmoxURL,
			"OBLAK_PROXMOX_TOKEN_ID":     cfg.ProxmoxTokenID,
			"OBLAK_PROXMOX_TOKEN_SECRET": cfg.ProxmoxTokenSecret,
		} {
			if v == "" {
				missing = append(missing, key)
			}
		}
		if len(missing) > 0 {
			slices.Sort(missing)
			return Config{}, fmt.Errorf("OBLAK_PROXMOX=pve needs %s", strings.Join(missing, ", "))
		}
	default:
		return Config{}, fmt.Errorf("OBLAK_PROXMOX must be %q or %q, got %q", ProxmoxFake, ProxmoxPVE, cfg.Proxmox)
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

// envInt reads an integer setting and checks it's within [lo, hi].
func envInt(key string, fallback, lo, hi int) (int, error) {
	v := env(key, "")
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		return 0, fmt.Errorf("%s must be a number between %d and %d, got %q", key, lo, hi, v)
	}
	return n, nil
}
