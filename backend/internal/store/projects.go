package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"oblak/internal/projects"
)

var _ projects.Store = (*Store)(nil)

func (s *Store) CreateProject(ctx context.Context, userID int64, name string, createdAt time.Time) (projects.Project, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO projects (user_id, name, created_at) VALUES (?, ?, ?)`,
		userID, name, createdAt.Unix())
	if isUniqueViolation(err) {
		return projects.Project{}, projects.ErrNameTaken
	}
	if err != nil {
		return projects.Project{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return projects.Project{}, err
	}
	return projects.Project{ID: id, UserID: userID, Name: name, CreatedAt: time.Unix(createdAt.Unix(), 0)}, nil
}

func (s *Store) ProjectsByUser(ctx context.Context, userID int64) ([]projects.Project, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, user_id, name, created_at FROM projects WHERE user_id = ? ORDER BY created_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []projects.Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

func (s *Store) ProjectByID(ctx context.Context, id int64) (projects.Project, error) {
	p, err := scanProject(s.db.QueryRowContext(ctx,
		`SELECT id, user_id, name, created_at FROM projects WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return projects.Project{}, projects.ErrNotFound
	}
	return p, err
}

func (s *Store) DeleteProject(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id)
	return err
}

// scanner is satisfied by both *sql.Row and *sql.Rows.
type scanner interface {
	Scan(dest ...any) error
}

func scanProject(row scanner) (projects.Project, error) {
	var (
		p         projects.Project
		createdAt int64
	)
	if err := row.Scan(&p.ID, &p.UserID, &p.Name, &createdAt); err != nil {
		return projects.Project{}, err
	}
	p.CreatedAt = time.Unix(createdAt, 0)
	return p, nil
}
