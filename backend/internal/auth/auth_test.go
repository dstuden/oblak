package auth_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"oblak/internal/auth"
	"oblak/internal/store"
)

func newService(t *testing.T) *auth.Service {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return auth.NewService(st)
}

func TestRegisterLoginAuthenticateLogout(t *testing.T) {
	ctx := context.Background()
	svc := newService(t)

	user, err := svc.Register(ctx, "  Ana@Example.com ", "geslo1234")
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "ana@example.com" || user.IsAdmin {
		t.Fatalf("user = %+v", user)
	}

	_, token, _, err := svc.Login(ctx, "ANA@example.com", "geslo1234")
	if err != nil {
		t.Fatal(err)
	}

	got, err := svc.Authenticate(ctx, token)
	if err != nil || got.ID != user.ID {
		t.Fatalf("Authenticate = %+v, %v", got, err)
	}

	if err := svc.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, token); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("after logout err = %v, want ErrNotFound", err)
	}
}

func TestRegisterRejectsBadInput(t *testing.T) {
	ctx := context.Background()
	svc := newService(t)

	var verr *auth.ValidationError
	if _, err := svc.Register(ctx, "not-an-email", "geslo1234"); !errors.As(err, &verr) {
		t.Errorf("bad email: err = %v", err)
	}
	if _, err := svc.Register(ctx, "ana@example.com", "short"); !errors.As(err, &verr) {
		t.Errorf("short password: err = %v", err)
	}

	if _, err := svc.Register(ctx, "ana@example.com", "geslo1234"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(ctx, "ANA@example.com", "geslo1234"); !errors.Is(err, auth.ErrEmailTaken) {
		t.Errorf("duplicate: err = %v, want ErrEmailTaken", err)
	}
}

func TestLoginWrongCredentials(t *testing.T) {
	ctx := context.Background()
	svc := newService(t)
	if _, err := svc.Register(ctx, "ana@example.com", "geslo1234"); err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := svc.Login(ctx, "ana@example.com", "wrong-password"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("wrong password: err = %v", err)
	}
	if _, _, _, err := svc.Login(ctx, "nobody@example.com", "geslo1234"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("unknown email: err = %v", err)
	}
}

func TestEnsureAdminIsIdempotent(t *testing.T) {
	ctx := context.Background()
	svc := newService(t)

	created, err := svc.EnsureAdmin(ctx, "admin@oblak.local", "admin")
	if err != nil || !created {
		t.Fatalf("first EnsureAdmin = %v, %v", created, err)
	}
	created, err = svc.EnsureAdmin(ctx, "admin@oblak.local", "admin")
	if err != nil || created {
		t.Fatalf("second EnsureAdmin = %v, %v", created, err)
	}

	admin, _, _, err := svc.Login(ctx, "admin@oblak.local", "admin")
	if err != nil || !admin.IsAdmin {
		t.Fatalf("admin login = %+v, %v", admin, err)
	}
}
