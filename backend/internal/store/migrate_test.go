package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"oblak/internal/auth"
	"oblak/internal/hosts"
	"oblak/internal/store"
)

// A database created before agent_cert_sha256 existed gets the column on the
// next start, and keeps its data.
func TestOpenAddsColumnsToOlderDatabases(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.db")

	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	u, err := auth.NewService(st, nil).Register(ctx, "ana@example.com", "geslo1234")
	if err != nil {
		t.Fatal(err)
	}
	h, err := st.CreateHost(ctx, hosts.Host{UserID: u.ID, Name: "web", PlanID: "host-s", Status: hosts.StatusRunning, CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	// Turn it into a database from before the column was added.
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `ALTER TABLE hosts DROP COLUMN agent_cert_sha256`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	st, err = store.Open(ctx, path)
	if err != nil {
		t.Fatalf("open an older database: %v", err)
	}
	defer st.Close()
	if err := st.SetHostReady(ctx, h.ID, "10.0.0.5", "tok", "abc123"); err != nil {
		t.Fatal(err)
	}
	got, err := st.HostByID(ctx, h.ID)
	if err != nil || got.Name != "web" || got.AgentCertSHA256 != "abc123" {
		t.Fatalf("after migration = %+v, %v", got, err)
	}

	// Opening again is a no-op.
	st.Close()
	if st, err = store.Open(ctx, path); err != nil {
		t.Fatalf("second open: %v", err)
	}
}
