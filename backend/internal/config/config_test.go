package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRealProxmoxNeedsItsSettings(t *testing.T) {
	t.Setenv("OBLAK_PROXMOX", "pve")
	t.Setenv("OBLAK_PROXMOX_URL", "https://pve.lan:8006")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "OBLAK_PROXMOX_TOKEN_ID, OBLAK_PROXMOX_TOKEN_SECRET") {
		t.Fatalf("got %v, want both token settings named", err)
	}

	t.Setenv("OBLAK_PROXMOX_TOKEN_ID", "oblak@pve!backend")
	t.Setenv("OBLAK_PROXMOX_TOKEN_SECRET", "s3cret")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Proxmox != ProxmoxPVE || cfg.ProxmoxNode != "pve" {
		t.Errorf("cfg = %+v", cfg)
	}

	t.Setenv("OBLAK_PROXMOX", "real")
	if _, err := Load(); err == nil {
		t.Error("an unknown Proxmox client was accepted")
	}
}

func TestSecretKeyFileSitsNextToTheDatabase(t *testing.T) {
	t.Setenv("OBLAK_DB", "/data/oblak.db")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SecretKeyFile != filepath.Join("/data", "oblak.key") {
		t.Errorf("key file = %q", cfg.SecretKeyFile)
	}
}
