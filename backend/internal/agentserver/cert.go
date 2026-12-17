package agentserver

import (
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"oblak/internal/agentapi"
)

// LoadOrCreateCert loads the agent's certificate from dir, creating it on the
// first start. It returns the certificate and its fingerprint, which Oblak
// will pin. The key is written with mode 0600 and never leaves the VM.
func LoadOrCreateCert(dir string) (tls.Certificate, string, error) {
	certPath := filepath.Join(dir, filepath.Base(agentapi.CertPath))
	keyPath := filepath.Join(dir, filepath.Base(agentapi.KeyPath))

	_, certErr := os.Stat(certPath)
	_, keyErr := os.Stat(keyPath)
	if errors.Is(certErr, os.ErrNotExist) && errors.Is(keyErr, os.ErrNotExist) {
		if err := create(dir, certPath, keyPath); err != nil {
			return tls.Certificate{}, "", err
		}
	}

	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		// One of the two missing, or they don't match: refuse rather than
		// silently replace a certificate Oblak has already pinned.
		return tls.Certificate{}, "", fmt.Errorf("load agent certificate (delete both %s and %s to create a new one, then re-provision the Docker host): %w",
			certPath, keyPath, err)
	}
	return cert, agentapi.Fingerprint(cert.Certificate[0]), nil
}

func create(dir, certPath, keyPath string) error {
	certPEM, keyPEM, err := agentapi.NewSelfSignedCert()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Key first, certificate last: Oblak reads the certificate as the signal
	// that the agent is ready, so it must never appear without its key.
	if err := writeAtomic(keyPath, keyPEM, 0o600); err != nil {
		return err
	}
	return writeAtomic(certPath, certPEM, 0o644)
}

// writeAtomic writes through a temporary file and a rename, so a crash never
// leaves a half-written file behind.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
