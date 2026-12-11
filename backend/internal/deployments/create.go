package deployments

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"oblak/internal/auth"
	"oblak/internal/plans"
	"oblak/internal/runtime"
)

// CreateInput is what a User submits to create a Deployment.
type CreateInput struct {
	Name   string
	PlanID string
	Source Source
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
func (s *Service) Create(ctx context.Context, actor auth.User, projectID int64, in CreateInput) (Deployment, error) {
	if err := s.checkProject(ctx, actor, projectID); err != nil {
		return Deployment{}, err
	}
	d, err := validate(in)
	if err != nil {
		return Deployment{}, err
	}
	d.ProjectID = projectID
	d.Status = StatusPending
	d.CreatedAt = s.now()

	d, err = s.insert(ctx, d)
	if err != nil {
		return Deployment{}, err
	}

	// A brand-new id: nobody else can hold this lock yet.
	s.lock(d.ID).Lock()
	s.background(d.ID, deployTimeout, func(ctx context.Context) { s.deploy(ctx, d) })
	return d, nil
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

// deploy runs in the background with the Deployment's lock held.
func (s *Service) deploy(ctx context.Context, d Deployment) {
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

// validate checks the input and returns a Deployment with the cleaned-up fields set.
func validate(in CreateInput) (Deployment, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Deployment{}, &ValidationError{"name is required"}
	}
	if utf8.RuneCountInString(name) > MaxNameLength {
		return Deployment{}, &ValidationError{fmt.Sprintf("name must be at most %d characters", MaxNameLength)}
	}
	if _, ok := plans.ByID(in.PlanID); !ok {
		return Deployment{}, &ValidationError{"unknown plan"}
	}

	src, err := validateSource(in.Source)
	if err != nil {
		return Deployment{}, err
	}
	return Deployment{Name: name, PlanID: in.PlanID, Source: src}, nil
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
