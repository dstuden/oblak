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

// VisibleTo reports whether the User may see and manage the Project.
func (p Project) VisibleTo(u auth.User) bool {
	return p.UserID == u.ID || u.IsAdmin
}

// Teardown removes everything that lives inside a Project before it's deleted.
// deployments.Service implements it.
type Teardown interface {
	TeardownProject(ctx context.Context, projectID int64) error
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
	store    Store
	teardown Teardown
	now      func() time.Time
}

// NewService creates the Service. teardown may be nil when nothing lives
// inside Projects (as in some tests).
func NewService(store Store, teardown Teardown) *Service {
	return &Service{store: store, teardown: teardown, now: time.Now}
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
	if !p.VisibleTo(actor) {
		return Project{}, ErrNotFound
	}
	return p, nil
}

// TeardownUser deletes every Project the User owns, tearing down their
// Deployments first. Called by auth.Service before it deletes the User.
func (s *Service) TeardownUser(ctx context.Context, userID int64) error {
	list, err := s.store.ProjectsByUser(ctx, userID)
	if err != nil {
		return err
	}
	for _, p := range list {
		if err := s.deleteProject(ctx, p.ID); err != nil {
			return err
		}
	}
	return nil
}

// Delete tears down everything inside the Project (its Deployments, including
// their containers) and then removes the Project itself.
func (s *Service) Delete(ctx context.Context, actor auth.User, id int64) error {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return err
	}
	return s.deleteProject(ctx, id)
}

func (s *Service) deleteProject(ctx context.Context, id int64) error {
	if s.teardown != nil {
		if err := s.teardown.TeardownProject(ctx, id); err != nil {
			return err
		}
	}
	return s.store.DeleteProject(ctx, id)
}
