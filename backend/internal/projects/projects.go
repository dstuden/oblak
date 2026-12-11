// Package projects owns Projects: named groups of Deployments owned by one User.
//
// Access rule: a User sees only their own Projects; an Admin can open any
// Project. A Project the actor may not see is reported as ErrNotFound, so ids
// don't reveal which Projects exist.
package projects

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"oblak/internal/auth"
)

// Project is a named group of Deployments owned by one User.
type Project struct {
	ID        int64
	UserID    int64
	Name      string
	CreatedAt time.Time
}

// Store persists Projects.
type Store interface {
	// CreateProject returns ErrNameTaken if the User already has a Project with that name.
	CreateProject(ctx context.Context, userID int64, name string, createdAt time.Time) (Project, error)
	// ProjectsByUser returns the User's Projects, newest first.
	ProjectsByUser(ctx context.Context, userID int64) ([]Project, error)
	// ProjectByID returns ErrNotFound if there is no such Project.
	ProjectByID(ctx context.Context, id int64) (Project, error)
	DeleteProject(ctx context.Context, id int64) error
}

var (
	ErrNotFound  = errors.New("project not found")
	ErrNameTaken = errors.New("you already have a project with this name")
)

// ValidationError is returned for bad input; its message is safe to show to users.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

const MaxNameLength = 64

// Service implements the Project use cases.
type Service struct {
	store Store
	now   func() time.Time
}

func NewService(store Store) *Service {
	return &Service{store: store, now: time.Now}
}

// List returns the actor's own Projects.
func (s *Service) List(ctx context.Context, actor auth.User) ([]Project, error) {
	return s.store.ProjectsByUser(ctx, actor.ID)
}

// Create makes a new Project owned by the actor.
func (s *Service) Create(ctx context.Context, actor auth.User, name string) (Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Project{}, &ValidationError{"name is required"}
	}
	if utf8.RuneCountInString(name) > MaxNameLength {
		return Project{}, &ValidationError{fmt.Sprintf("name must be at most %d characters", MaxNameLength)}
	}
	return s.store.CreateProject(ctx, actor.ID, name, s.now())
}

// Get returns the Project if the actor may see it, otherwise ErrNotFound.
func (s *Service) Get(ctx context.Context, actor auth.User, id int64) (Project, error) {
	p, err := s.store.ProjectByID(ctx, id)
	if err != nil {
		return Project{}, err
	}
	if p.UserID != actor.ID && !actor.IsAdmin {
		return Project{}, ErrNotFound
	}
	return p, nil
}

// Delete removes the Project if the actor may see it.
// Once Deployments exist (milestone 4), their containers must be removed first.
func (s *Service) Delete(ctx context.Context, actor auth.User, id int64) error {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return err
	}
	return s.store.DeleteProject(ctx, id)
}
