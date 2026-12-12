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
	return auth.NewService(st, nil)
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

type recordingTeardown struct{ userIDs []int64 }

func (r *recordingTeardown) TeardownUser(_ context.Context, userID int64) error {
	r.userIDs = append(r.userIDs, userID)
	return nil
}

func TestDeleteUser(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	teardown := &recordingTeardown{}
	svc := auth.NewService(st, teardown)

	user, err := svc.Register(ctx, "ana@example.com", "geslo1234")
	if err != nil {
		t.Fatal(err)
	}
	_, token, _, err := svc.Login(ctx, "ana@example.com", "geslo1234")
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.DeleteUser(ctx, user, "wrong-password"); !errors.Is(err, auth.ErrWrongPassword) {
		t.Fatalf("wrong password: err = %v", err)
	}
	if len(teardown.userIDs) != 0 {
		t.Fatal("teardown ran despite the wrong password")
	}

	if err := svc.DeleteUser(ctx, user, "geslo1234"); err != nil {
		t.Fatal(err)
	}
	if len(teardown.userIDs) != 1 || teardown.userIDs[0] != user.ID {
		t.Errorf("teardown calls = %v, want [%d]", teardown.userIDs, user.ID)
	}
	if _, err := svc.Authenticate(ctx, token); !errors.Is(err, auth.ErrNotFound) {
		t.Errorf("session survived deletion: err = %v", err)
	}
	if _, _, _, err := svc.Login(ctx, "ana@example.com", "geslo1234"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("login after deletion: err = %v", err)
	}
	// The email is free again.
	if _, err := svc.Register(ctx, "ana@example.com", "geslo1234"); err != nil {
		t.Errorf("re-register: %v", err)
	}
}

func TestAdminCannotBeDeleted(t *testing.T) {
	ctx := context.Background()
	svc := newService(t)
	if _, err := svc.EnsureAdmin(ctx, "admin@oblak.local", "admin"); err != nil {
		t.Fatal(err)
	}
	admin, _, _, err := svc.Login(ctx, "admin@oblak.local", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUser(ctx, admin, "admin"); !errors.Is(err, auth.ErrAdminUndeletable) {
		t.Fatalf("err = %v, want ErrAdminUndeletable", err)
	}
}
