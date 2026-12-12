package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"oblak/internal/auth"
)

var _ auth.Store = (*Store)(nil)

func (s *Store) CreateUser(ctx context.Context, email, passwordHash string, isAdmin bool, createdAt time.Time) (auth.User, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO users (email, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?)`,
		email, passwordHash, isAdmin, createdAt.Unix())
	if isUniqueViolation(err) {
		return auth.User{}, auth.ErrEmailTaken
	}
	if err != nil {
		return auth.User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return auth.User{}, err
	}
	return auth.User{ID: id, Email: email, IsAdmin: isAdmin, CreatedAt: time.Unix(createdAt.Unix(), 0)}, nil
}

func (s *Store) UserByEmail(ctx context.Context, email string) (auth.User, string, error) {
	var hash string
	user, err := scanUser(s.db.QueryRowContext(ctx,
		`SELECT id, email, is_admin, created_at, password_hash FROM users WHERE email = ?`, email), &hash)
	return user, hash, err
}

func (s *Store) CreateSession(ctx context.Context, tokenHash string, userID int64, expiresAt time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		tokenHash, userID, expiresAt.Unix())
	return err
}

func (s *Store) UserBySession(ctx context.Context, tokenHash string, now time.Time) (auth.User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `
		SELECT u.id, u.email, u.is_admin, u.created_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash, now.Unix()))
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	return err
}

// scanUser reads id, email, is_admin, created_at, then any extra columns into extra.
func scanUser(row *sql.Row, extra ...any) (auth.User, error) {
	var (
		u         auth.User
		createdAt int64
	)
	err := row.Scan(append([]any{&u.ID, &u.Email, &u.IsAdmin, &createdAt}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.User{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.User{}, err
	}
	u.CreatedAt = time.Unix(createdAt, 0)
	return u, nil
}
