// Package auth owns Users and their login sessions: registration, login,
// logout, resolving a session token to a User, and seeding the Admin.
//
// It depends only on the Store interface below; internal/store implements it.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// User is a person with an account. An Admin is a User with IsAdmin set.
type User struct {
	ID        int64
	Email     string
	IsAdmin   bool
	CreatedAt time.Time
}

// Store persists Users and sessions. Sessions are stored by the SHA-256 hash
// of their token, so a leaked database doesn't leak usable session cookies.
type Store interface {
	// CreateUser returns ErrEmailTaken if the email is already registered.
	CreateUser(ctx context.Context, email, passwordHash string, isAdmin bool, createdAt time.Time) (User, error)
	// UserByEmail returns the User and their password hash, or ErrNotFound.
	UserByEmail(ctx context.Context, email string) (User, string, error)
	CreateSession(ctx context.Context, tokenHash string, userID int64, expiresAt time.Time) error
	// UserBySession returns the session's User, or ErrNotFound if the session
	// doesn't exist or expired before now.
	UserBySession(ctx context.Context, tokenHash string, now time.Time) (User, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	// DeleteUser removes the User and, through the database, their sessions.
	DeleteUser(ctx context.Context, id int64) error
}

// UserTeardown removes everything a User owns before the User is deleted.
// projects.Service and hosts.Service implement it.
type UserTeardown interface {
	TeardownUser(ctx context.Context, userID int64) error
}

// Teardowns runs several UserTeardowns in order and stops at the first error.
// Put the ones that can refuse (e.g. a busy Docker host) first, so a refusal
// comes before anything has been removed.
type Teardowns []UserTeardown

func (t Teardowns) TeardownUser(ctx context.Context, userID int64) error {
	for _, td := range t {
		if err := td.TeardownUser(ctx, userID); err != nil {
			return err
		}
	}
	return nil
}

var (
	ErrNotFound           = errors.New("not found")
	ErrEmailTaken         = errors.New("email is already registered")
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrWrongPassword      = errors.New("incorrect password")
	ErrAdminUndeletable   = errors.New("the admin account can't be deleted")
)

// ValidationError is returned for bad input; its message is safe to show to users.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

const (
	MinPasswordLength = 8
	SessionTTL        = 7 * 24 * time.Hour
)

// Service implements the auth use cases.
type Service struct {
	store    Store
	teardown UserTeardown
	now      func() time.Time
}

// NewService creates the Service. teardown may be nil when Users own nothing
// (as in some tests).
func NewService(store Store, teardown UserTeardown) *Service {
	return &Service{store: store, teardown: teardown, now: time.Now}
}

// Register creates a regular User. It doesn't log them in; call NewSession.
func (s *Service) Register(ctx context.Context, email, password string) (User, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return User{}, err
	}
	if len(password) < MinPasswordLength {
		return User{}, &ValidationError{fmt.Sprintf("password must be at least %d characters", MinPasswordLength)}
	}
	return s.createUser(ctx, email, password, false)
}

// Login checks the credentials and starts a session.
func (s *Service) Login(ctx context.Context, email, password string) (User, string, time.Time, error) {
	email = strings.ToLower(strings.TrimSpace(email))

	user, hash, err := s.store.UserByEmail(ctx, email)
	if errors.Is(err, ErrNotFound) {
		// Compare anyway so unknown emails take as long as wrong passwords.
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return User{}, "", time.Time{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, "", time.Time{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return User{}, "", time.Time{}, ErrInvalidCredentials
	}

	token, expiresAt, err := s.NewSession(ctx, user.ID)
	if err != nil {
		return User{}, "", time.Time{}, err
	}
	return user, token, expiresAt, nil
}

// NewSession starts a session for the User and returns its secret token.
func (s *Service) NewSession(ctx context.Context, userID int64) (string, time.Time, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", time.Time{}, err
	}
	token := hex.EncodeToString(buf)
	expiresAt := s.now().Add(SessionTTL)

	if err := s.store.CreateSession(ctx, hashToken(token), userID, expiresAt); err != nil {
		return "", time.Time{}, err
	}
	return token, expiresAt, nil
}

// Authenticate resolves a session token to its User, or ErrNotFound.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrNotFound
	}
	return s.store.UserBySession(ctx, hashToken(token), s.now())
}

// Logout ends the session. Unknown tokens are not an error.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.store.DeleteSession(ctx, hashToken(token))
}

// DeleteUser deletes the User and everything they own (Projects, Deployments
// and their containers) after checking their password. The Admin can't be
// deleted: Oblak would re-create it on the next start anyway.
func (s *Service) DeleteUser(ctx context.Context, user User, password string) error {
	if user.IsAdmin {
		return ErrAdminUndeletable
	}
	_, hash, err := s.store.UserByEmail(ctx, user.Email)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return ErrWrongPassword
	}
	if s.teardown != nil {
		if err := s.teardown.TeardownUser(ctx, user.ID); err != nil {
			return err
		}
	}
	return s.store.DeleteUser(ctx, user.ID)
}

// EnsureAdmin creates the Admin if no User with that email exists yet.
// It skips password rules so the dev default ("admin") works.
func (s *Service) EnsureAdmin(ctx context.Context, email, password string) (created bool, err error) {
	email, err = normalizeEmail(email)
	if err != nil {
		return false, err
	}
	_, _, err = s.store.UserByEmail(ctx, email)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return false, err
	}
	if _, err := s.createUser(ctx, email, password, true); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) createUser(ctx context.Context, email, password string, isAdmin bool) (User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, err
	}
	return s.store.CreateUser(ctx, email, string(hash), isAdmin, s.now())
}

func normalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return "", &ValidationError{"invalid email address"}
	}
	return email, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("timing-equalizer"), bcrypt.DefaultCost)
