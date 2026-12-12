package projects_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"oblak/internal/auth"
	"oblak/internal/projects"
	"oblak/internal/store"
)

type fixture struct {
	svc        *projects.Service
	ana, bojan auth.User
	admin      auth.User
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	authSvc := auth.NewService(st, nil)
	ana, err := authSvc.Register(ctx, "ana@example.com", "geslo1234")
	if err != nil {
		t.Fatal(err)
	}
	bojan, err := authSvc.Register(ctx, "bojan@example.com", "geslo1234")
	if err != nil {
		t.Fatal(err)
	}
	return fixture{
		svc:   projects.NewService(st, nil),
		ana:   ana,
		bojan: bojan,
		admin: auth.User{ID: 999, IsAdmin: true},
	}
}

func TestCreateAndList(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	if _, err := f.svc.Create(ctx, f.ana, "  Spletna trgovina "); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Create(ctx, f.ana, "Blog"); err != nil {
		t.Fatal(err)
	}

	list, err := f.svc.List(ctx, f.ana)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "Blog" || list[1].Name != "Spletna trgovina" {
		t.Fatalf("list = %+v, want [Blog, Spletna trgovina]", list)
	}

	other, err := f.svc.List(ctx, f.bojan)
	if err != nil || len(other) != 0 {
		t.Fatalf("bojan's list = %+v, %v; want empty", other, err)
	}
}

func TestCreateValidation(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	var verr *projects.ValidationError
	if _, err := f.svc.Create(ctx, f.ana, "   "); !errors.As(err, &verr) {
		t.Errorf("blank name: err = %v", err)
	}
	if _, err := f.svc.Create(ctx, f.ana, strings.Repeat("ž", projects.MaxNameLength+1)); !errors.As(err, &verr) {
		t.Errorf("long name: err = %v", err)
	}

	if _, err := f.svc.Create(ctx, f.ana, "Blog"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Create(ctx, f.ana, "Blog"); !errors.Is(err, projects.ErrNameTaken) {
		t.Errorf("duplicate: err = %v, want ErrNameTaken", err)
	}
	// Names are unique per User, not globally.
	if _, err := f.svc.Create(ctx, f.bojan, "Blog"); err != nil {
		t.Errorf("other user's same name: err = %v", err)
	}
}

func TestAccessRules(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	p, err := f.svc.Create(ctx, f.ana, "Blog")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.Get(ctx, f.bojan, p.ID); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("other user Get: err = %v, want ErrNotFound", err)
	}
	if err := f.svc.Delete(ctx, f.bojan, p.ID); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("other user Delete: err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.Get(ctx, f.admin, p.ID); err != nil {
		t.Errorf("admin Get: err = %v", err)
	}

	if err := f.svc.Delete(ctx, f.ana, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(ctx, f.ana, p.ID); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("after delete: err = %v, want ErrNotFound", err)
	}
}

func TestTeardownUserDeletesOnlyTheirProjects(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	for _, name := range []string{"Blog", "Trgovina"} {
		if _, err := f.svc.Create(ctx, f.ana, name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.svc.Create(ctx, f.bojan, "Blog"); err != nil {
		t.Fatal(err)
	}

	if err := f.svc.TeardownUser(ctx, f.ana.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.svc.List(ctx, f.ana); len(list) != 0 {
		t.Errorf("ana still has %d projects", len(list))
	}
	if list, _ := f.svc.List(ctx, f.bojan); len(list) != 1 {
		t.Errorf("bojan has %d projects, want 1 (untouched)", len(list))
	}
}
