package deployments

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"oblak/internal/auth"
	"oblak/internal/hosts"
	"oblak/internal/plans"
	"oblak/internal/projects"
	"oblak/internal/runtime"
)

// CreateInput is what a User submits to create a Deployment: where it runs is
// either an existing Docker host (HostID), a new one (NewHost), or, with
// neither, Oblak's own machine with a Plan (a local Deployment).
type CreateInput struct {
	Name   string
	Source Source

	HostID  int64
	NewHost *hosts.CreateInput

	PlanID string // local Deployments only
}

// Input limits.
const (
	MaxNameLength     = 64
	MaxImageLength    = 255
	MaxEnvVars        = 50
	MaxEnvValueLength = 4096
	MaxComposeBytes   = 64 << 10
)

var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Create validates the input, stores the Deployment as pending and deploys it
// in the background. The returned Deployment is pending; poll Get for the result.
//
// With NewHost, the Docker host is created first and the deploy waits until
// it's provisioned. Everything that can be checked is checked before that, so
// a rejected Deployment doesn't leave a new Docker host behind.
func (s *Service) Create(ctx context.Context, actor auth.User, projectID int64, in CreateInput) (Deployment, error) {
	project, err := s.projects.ProjectByID(ctx, projectID)
	if err != nil {
		return Deployment{}, err
	}
	if !project.VisibleTo(actor) {
		return Deployment{}, projects.ErrNotFound
	}
	d, err := validate(in)
	if err != nil {
		return Deployment{}, err
	}
	d.ProjectID = projectID
	d.Status = StatusPending
	d.CreatedAt = s.now()

	if in.HostID != 0 || in.NewHost != nil {
		if err := s.precheck(ctx, d); err != nil {
			return Deployment{}, err
		}
		h, err := s.resolveHost(ctx, actor, project.UserID, in)
		if err != nil {
			return Deployment{}, err
		}
		d.HostID = h.ID
	}

	d, err = s.insert(ctx, d)
	if err != nil {
		return Deployment{}, err
	}

	// A brand-new id: nobody else can hold this lock yet.
	s.lock(d.ID).Lock()
	s.background(d.ID, jobTimeout(d), func(ctx context.Context) { s.deploy(ctx, d) })
	return d, nil
}

// precheck catches the insert's own failures (name taken, no free port)
// before a new Docker host is created for nothing. insert checks again under
// its lock; a race between the two only leaves an unused Docker host, which
// the User can still use or delete.
func (s *Service) precheck(ctx context.Context, d Deployment) error {
	existing, err := s.store.DeploymentsByProject(ctx, d.ProjectID)
	if err != nil {
		return err
	}
	for _, e := range existing {
		if e.Name == d.Name {
			return ErrNameTaken
		}
	}
	if d.Source.Type == runtime.SourceImage {
		if _, err := s.freeHostPort(ctx); err != nil {
			return err
		}
	}
	return nil
}

// resolveHost returns the Docker host the Deployment goes on, creating it for
// NewHost. The host must belong to the Project's owner.
func (s *Service) resolveHost(ctx context.Context, actor auth.User, ownerID int64, in CreateInput) (hosts.Host, error) {
	switch {
	case s.hosts == nil:
		return hosts.Host{}, &ValidationError{"docker hosts are not available"}
	case in.HostID != 0 && in.NewHost != nil:
		return hosts.Host{}, &ValidationError{"choose an existing docker host or a new one, not both"}

	case in.NewHost != nil:
		if actor.ID != ownerID {
			return hosts.Host{}, &ValidationError{"only the project's owner can create a docker host for it"}
		}
		h, err := s.hosts.Create(ctx, actor, *in.NewHost)
		var verr *hosts.ValidationError
		switch {
		case errors.As(err, &verr):
			return hosts.Host{}, &ValidationError{"new docker host: " + verr.Msg}
		case errors.Is(err, hosts.ErrNameTaken):
			return hosts.Host{}, &ValidationError{"you already have a docker host with this name"}
		}
		return h, err

	default:
		h, err := s.hosts.Get(ctx, actor, in.HostID)
		if errors.Is(err, hosts.ErrNotFound) || (err == nil && h.UserID != ownerID) {
			return hosts.Host{}, &ValidationError{"unknown docker host"}
		}
		if err != nil {
			return hosts.Host{}, err
		}
		switch h.Status {
		case hosts.StatusRunning, hosts.StatusProvisioning:
			return h, nil
		case hosts.StatusStopped:
			return hosts.Host{}, &ValidationError{"this docker host is stopped; start it first"}
		default:
			return hosts.Host{}, &ValidationError{fmt.Sprintf("this docker host can't take new deployments while it's %s", h.Status)}
		}
	}
}

// jobTimeout is how long a deploy job may take: longer on a Docker host,
// which may still be provisioning.
func jobTimeout(d Deployment) time.Duration {
	if d.HostID != 0 {
		return hostReadyTimeout + deployTimeout
	}
	return deployTimeout
}

// insert allocates a host port (Image Sources only) and stores the Deployment.
// Both happen under createMu so two creates can't grab the same port.
func (s *Service) insert(ctx context.Context, d Deployment) (Deployment, error) {
	s.createMu.Lock()
	defer s.createMu.Unlock()

	if d.Source.Type == runtime.SourceImage {
		port, err := s.freeHostPort(ctx)
		if err != nil {
			return Deployment{}, err
		}
		d.HostPort = port
	}
	return s.store.CreateDeployment(ctx, d)
}

func (s *Service) freeHostPort(ctx context.Context) (int, error) {
	used, err := s.store.UsedHostPorts(ctx)
	if err != nil {
		return 0, err
	}
	taken := make(map[int]bool, len(used))
	for _, p := range used {
		taken[p] = true
	}
	for p := FirstHostPort; p <= LastHostPort; p++ {
		if !taken[p] {
			return p, nil
		}
	}
	return 0, ErrNoFreePort
}

// deploy runs in the background with the Deployment's lock held. On a Docker
// host it first waits until the host is running.
func (s *Service) deploy(ctx context.Context, d Deployment) {
	if d.HostID != 0 {
		err := s.waitForHost(ctx, d.HostID)
		if errors.Is(err, context.Canceled) {
			return
		}
		if err != nil {
			s.setStatus(ctx, d.ID, StatusFailed, err.Error())
			return
		}
	}
	err := s.rt.Deploy(ctx, specFor(d))
	if errors.Is(err, context.Canceled) {
		return // Oblak is shutting down; RecoverInterrupted handles it on the next start.
	}
	if err != nil {
		s.setStatus(ctx, d.ID, StatusFailed, err.Error())
		return
	}
	s.setStatus(ctx, d.ID, StatusRunning, "")
}

// waitForHost returns once the Docker host is running, or an error that says
// what the User should do about it.
func (s *Service) waitForHost(ctx context.Context, id int64) error {
	for {
		h, err := s.hosts.Lookup(ctx, id)
		if errors.Is(err, hosts.ErrNotFound) {
			return errors.New("its docker host no longer exists")
		}
		if err != nil {
			return err
		}
		switch h.Status {
		case hosts.StatusRunning:
			return nil
		case hosts.StatusStopped:
			return errors.New("its docker host is stopped; start the docker host, then start this deployment")
		case hosts.StatusFailed:
			return fmt.Errorf("its docker host could not be prepared: %s", h.Error)
		case hosts.StatusDeleting:
			return errors.New("its docker host is being deleted")
		}
		t := time.NewTimer(s.HostPollInterval)
		select {
		case <-ctx.Done():
			t.Stop()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return errors.New("timed out waiting for its docker host to be ready")
			}
			return ctx.Err()
		case <-t.C:
		}
	}
}

// validate checks the input and returns a Deployment with the cleaned-up fields set.
func validate(in CreateInput) (Deployment, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Deployment{}, &ValidationError{"name is required"}
	}
	if utf8.RuneCountInString(name) > MaxNameLength {
		return Deployment{}, &ValidationError{fmt.Sprintf("name must be at most %d characters", MaxNameLength)}
	}
	planID := ""
	if in.HostID == 0 && in.NewHost == nil {
		// Only a local Deployment has a Plan of its own.
		if _, ok := plans.ByID(in.PlanID); !ok {
			return Deployment{}, &ValidationError{"unknown plan"}
		}
		planID = in.PlanID
	}

	src, err := validateSource(in.Source)
	if err != nil {
		return Deployment{}, err
	}
	return Deployment{Name: name, PlanID: planID, Source: src}, nil
}

func validateSource(in Source) (Source, error) {
	switch in.Type {
	case runtime.SourceImage:
		image := strings.TrimSpace(in.Image)
		if image == "" {
			return Source{}, &ValidationError{"image is required"}
		}
		if len(image) > MaxImageLength || strings.IndexFunc(image, unicode.IsSpace) >= 0 {
			return Source{}, &ValidationError{"image must be a valid image reference, e.g. nginx:latest"}
		}
		if in.ContainerPort < 1 || in.ContainerPort > 65535 {
			return Source{}, &ValidationError{"container port must be between 1 and 65535"}
		}
		if len(in.Env) > MaxEnvVars {
			return Source{}, &ValidationError{fmt.Sprintf("at most %d environment variables", MaxEnvVars)}
		}
		env := make(map[string]string, len(in.Env))
		for k, v := range in.Env {
			if !envKeyPattern.MatchString(k) {
				return Source{}, &ValidationError{fmt.Sprintf("invalid environment variable name %q", k)}
			}
			if len(v) > MaxEnvValueLength {
				return Source{}, &ValidationError{fmt.Sprintf("environment variable %s is too long", k)}
			}
			env[k] = v
		}
		return Source{Type: runtime.SourceImage, Image: image, ContainerPort: in.ContainerPort, Env: env}, nil

	case runtime.SourceCompose:
		if strings.TrimSpace(in.ComposeYAML) == "" {
			return Source{}, &ValidationError{"compose file is required"}
		}
		if len(in.ComposeYAML) > MaxComposeBytes {
			return Source{}, &ValidationError{"compose file is too large (max 64 KiB)"}
		}
		return Source{Type: runtime.SourceCompose, ComposeYAML: in.ComposeYAML}, nil

	default:
		return Source{}, &ValidationError{`source type must be "image" or "compose"`}
	}
}
