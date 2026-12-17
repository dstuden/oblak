package secret

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testBox(t *testing.T, fill byte) *Box {
	t.Helper()
	b, err := New(bytes.Repeat([]byte{fill}, KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSealOpen(t *testing.T) {
	b := testBox(t, 1)
	a1, err := b.Seal("agent-token")
	if err != nil {
		t.Fatal(err)
	}
	a2, _ := b.Seal("agent-token")
	if !IsSealed(a1) || strings.Contains(a1, "agent-token") {
		t.Fatalf("sealed = %q", a1)
	}
	if a1 == a2 {
		t.Error("two seals of one value are equal: the nonce isn't random")
	}
	if got, err := b.Open(a1); err != nil || got != "agent-token" {
		t.Fatalf("Open = %q, %v", got, err)
	}

	// Empty stays empty; a plaintext value from before encryption reads as is.
	if s, _ := b.Seal(""); s != "" {
		t.Errorf("Seal(\"\") = %q", s)
	}
	if got, err := b.Open("old-plaintext"); err != nil || got != "old-plaintext" {
		t.Errorf("Open(plaintext) = %q, %v", got, err)
	}

	// Another key, or a changed value, fails rather than returning garbage.
	if _, err := testBox(t, 2).Open(a1); !errors.Is(err, ErrWrongKey) {
		t.Errorf("wrong key: got %v", err)
	}
	tampered := a1[:len(a1)-4] + "AAA="
	if _, err := b.Open(tampered); !errors.Is(err, ErrWrongKey) {
		t.Errorf("tampered: got %v", err)
	}
}

func TestLoadKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oblak.key")

	key, created, err := LoadKey("", path)
	if err != nil || !created || len(key) != KeySize {
		t.Fatalf("first load: %d bytes, created=%v, %v", len(key), created, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("key file mode = %v, want 0600", info.Mode().Perm())
	}
	again, created, err := LoadKey("", path)
	if err != nil || created || !bytes.Equal(again, key) {
		t.Fatalf("second load: created=%v, same=%v, %v", created, bytes.Equal(again, key), err)
	}

	// The environment wins over the file.
	env := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, KeySize))
	fromEnv, _, err := LoadKey(env, path)
	if err != nil || fromEnv[0] != 7 {
		t.Fatalf("env key: %v", err)
	}
	if _, _, err := LoadKey("dG9vIHNob3J0", path); err == nil {
		t.Error("a short key was accepted")
	}
}
