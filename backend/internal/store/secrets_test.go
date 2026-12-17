package store_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"oblak/internal/hosts"
	"oblak/internal/secret"
	"oblak/internal/store"
)

func box(t *testing.T, fill byte) *secret.Box {
	t.Helper()
	b, err := secret.New(bytes.Repeat([]byte{fill}, secret.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// rawToken reads what's really in the database, bypassing the store.
func rawToken(t *testing.T, path string, id int64) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var tok string
	if err := db.QueryRow(`SELECT agent_token FROM hosts WHERE id = ?`, id).Scan(&tok); err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestAgentTokensAreEncrypted(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "oblak.db")

	// A database from before encryption, with a plaintext token.
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser(ctx, "ana@example.com", "x", false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	old, _ := st.CreateHost(ctx, hosts.Host{UserID: u.ID, Name: "old", PlanID: "host-s", Status: hosts.StatusProvisioning, CreatedAt: time.Now()})
	if err := st.SetHostReady(ctx, old.ID, "10.0.0.5", "plain-token", "aa"); err != nil {
		t.Fatal(err)
	}
	st.Close()

	// Opening it with a key encrypts the old token in place.
	st, err = store.Open(ctx, path, store.WithSecrets(box(t, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if raw := rawToken(t, path, old.ID); !secret.IsSealed(raw) || strings.Contains(raw, "plain-token") {
		t.Fatalf("old token in the database = %q, want it encrypted", raw)
	}
	if h, err := st.HostByID(ctx, old.ID); err != nil || h.AgentToken != "plain-token" {
		t.Fatalf("old host = %+v, %v", h, err)
	}

	// New tokens are written encrypted, and read back in the clear.
	h, _ := st.CreateHost(ctx, hosts.Host{UserID: u.ID, Name: "new", PlanID: "host-s", Status: hosts.StatusProvisioning, CreatedAt: time.Now()})
	if err := st.SetHostReady(ctx, h.ID, "10.0.0.6", "new-token", "bb"); err != nil {
		t.Fatal(err)
	}
	if raw := rawToken(t, path, h.ID); !secret.IsSealed(raw) {
		t.Fatalf("new token in the database = %q", raw)
	}
	list, err := st.HostsByUser(ctx, u.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("hosts = %+v, %v", list, err)
	}
	for _, h := range list {
		if want := map[string]string{"old": "plain-token", "new": "new-token"}[h.Name]; h.AgentToken != want {
			t.Errorf("%s: token = %q, want %q", h.Name, h.AgentToken, want)
		}
	}
	st.Close()

	// The wrong key is refused clearly instead of handing out garbage.
	st, err = store.Open(ctx, path, store.WithSecrets(box(t, 2)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.HostByID(ctx, h.ID); !errors.Is(err, secret.ErrWrongKey) {
		t.Fatalf("wrong key: got %v", err)
	}
}
