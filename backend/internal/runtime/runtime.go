// Package runtime defines how Deployments are actually run (ADR-0002).
//
// The deployments package talks only to the Runtime interface. Implementations:
//   - runtime/fake: in memory, for UI development, tests and demos without Docker
//   - runtime/docker: real containers on this machine
//   - runtime/agent: real containers on a Docker host, through its Docker agent (ADR-0007)
//   - runtime/routing: sends each Deployment to its Docker host's Runtime (ADR-0008)
//
// A Runtime reports only whether a Deployment is running. It never decides
// whether a stopped container "failed": the deployments package knows what
// the User intended and makes that call.
package runtime

import (
	"context"
	"errors"
)

// SourceType says what a Deployment is created from.
type SourceType string

const (
	SourceImage   SourceType = "image"
	SourceCompose SourceType = "compose"
)

// Spec is everything a Runtime needs to start a Deployment.
type Spec struct {
	DeploymentID int64
	Type         SourceType

	// Image Sources.
	Image         string
	ContainerPort int
	HostPort      int
	Env           map[string]string

	// Compose-file Sources.
	ComposeYAML string

	// Limits from the Deployment's Plan. Applied to Image Sources only.
	CPUs     float64
	MemoryMB int
}

// State is what the Runtime observes about a Deployment.
type State string

const (
	StateRunning    State = "running"
	StateNotRunning State = "not_running" // exists, but not running
	StateMissing    State = "missing"     // the Runtime knows nothing about it
)

// ErrMissing is returned by Start, Stop and Logs when the Runtime knows nothing
// about the Deployment.
var ErrMissing = errors.New("deployment does not exist in the runtime")

// ErrUnavailable is returned when the Deployment's Docker host isn't running
// (stopped, failed, or being created or deleted), so nothing can be done
// there right now.
var ErrUnavailable = errors.New("the deployment's docker host is not running")

// Runtime runs Deployments. Every method is keyed by Deployment id.
type Runtime interface {
	// Name identifies the implementation ("fake" or "docker").
	Name() string
	// Deploy pulls/creates and starts the Deployment. It may take minutes.
	Deploy(ctx context.Context, spec Spec) error
	Start(ctx context.Context, id int64) error
	Stop(ctx context.Context, id int64) error
	// Remove deletes everything the Runtime holds for the Deployment.
	// Removing something that doesn't exist is not an error.
	Remove(ctx context.Context, id int64) error
	State(ctx context.Context, id int64) (State, error)
	// Logs returns up to the last tail lines of output.
	Logs(ctx context.Context, id int64, tail int) (string, error)
}
