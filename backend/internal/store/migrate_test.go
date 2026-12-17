package store_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"oblak/internal/auth"
	"oblak/internal/deployments"
	"oblak/internal/hosts"
	"oblak/internal/runtime"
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

// A database from before Docker hosts (the first schema) opens, gains the
// hosts table and deployments.host_id, and keeps its Deployments.
func TestOpenMigratesTheFirstSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v1.db")
	v1, err := os.ReadFile("testdata/schema_v1.sql")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, string(v1)); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, `
		INSERT INTO users (id, email, password_hash, is_admin, created_at) VALUES (1, 'ana@example.com', 'x', 0, 0);
		INSERT INTO projects (id, user_id, name, created_at) VALUES (1, 1, 'Trgovina', 0);
		INSERT INTO deployments (id, project_id, name, source_type, image, container_port, host_port, plan_id, status, created_at)
			VALUES (1, 1, 'web', 'image', 'nginx', 80, 20000, 'mini', 'running', 0);`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("open a first-schema database: %v", err)
	}
	defer st.Close()

	old, err := st.DeploymentByID(ctx, 1)
	if err != nil || old.HostID != 0 || old.PlanID != "mini" {
		t.Fatalf("old deployment = %+v, %v; want it unchanged and local", old, err)
	}
	h, err := st.CreateHost(ctx, hosts.Host{UserID: 1, Name: "web", PlanID: "host-s", Status: hosts.StatusRunning, CreatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.CreateDeployment(ctx, deployments.Deployment{
		ProjectID: 1, Name: "api", HostID: h.ID, Status: deployments.StatusPending, CreatedAt: time.Now(),
		Source: deployments.Source{Type: runtime.SourceImage, Image: "nginx", ContainerPort: 80},
	})
	if err != nil {
		t.Fatalf("deployment on a host in a migrated database: %v", err)
	}
	if got, ok, err := st.HostForDeployment(ctx, d.ID); err != nil || !ok || got.ID != h.ID {
		t.Fatalf("HostForDeployment = %+v, %v, %v", got, ok, err)
	}
}
