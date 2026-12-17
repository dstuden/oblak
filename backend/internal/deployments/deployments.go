// Package deployments owns Deployments: creating them, the start/stop/restart/
// delete actions, logs, and keeping Status in step with the Runtime.
//
// It depends only on interfaces: Store and ProjectStore (SQLite in practice),
// Hosts (hosts.Service) and runtime.Runtime (in practice runtime/routing, which
// sends each Deployment to its Docker host). Deployments are immutable once
// created (ADR-0003): there is no edit.
//
// A Deployment runs on one of its User's Docker hosts (ADR-0008) and uses that
// host's Plan. Deployments without a Docker host ("local") run on Oblak's own
// machine with a Plan of their own; they exist from before Docker hosts, and
// the API still accepts them for development and tests.
//
// Concurrency: every Deployment has a lock. A background deploy holds it for
// the whole deploy; user actions only TryLock it and report ErrBusy if it's
// taken; the status sync skips locked Deployments. That keeps a user's Stop and
// a concurrent sync from overwriting each other's Status.
package deployments

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"oblak/internal/auth"
	"oblak/internal/hosts"
	"oblak/internal/plans"
	"oblak/internal/projects"
	"oblak/internal/runtime"
)

// Status is the lifecycle state of a Deployment.
type Status string

const (
	StatusPending Status = "pending" // being deployed
	StatusRunning Status = "running"
	StatusStopped Status = "stopped" // stopped on purpose by the User
	StatusFailed  Status = "failed"  // deploy failed, or it stopped on its own
)

// Source is what a Deployment is created from: an Image or a Compose file.
type Source struct {
	Type runtime.SourceType

	Image         string
	ContainerPort int
	Env           map[string]string

	ComposeYAML string
}

// Deployment is one unit of a User's software inside a Project.
type Deployment struct {
	ID        int64
	ProjectID int64
	Name      string
	Source    Source
	HostPort  int // 0 for Compose Deployments
	// HostID is the Docker host it runs on; 0 for a local Deployment.
	HostID int64
	// PlanID is set for local Deployments only; on a Docker host, the host's Plan applies.
	PlanID    string
	Status    Status
	Error     string // why it failed; empty unless Status is failed
	CreatedAt time.Time
}

// Store persists Deployments.
type Store interface {
	// CreateDeployment assigns the ID. Returns ErrNameTaken if the Project
	// already has a Deployment with that name.
	CreateDeployment(ctx context.Context, d Deployment) (Deployment, error)
	// DeploymentByID returns ErrNotFound if there is no such Deployment.
	DeploymentByID(ctx context.Context, id int64) (Deployment, error)
	// DeploymentsByProject returns the Project's Deployments, oldest first.
	DeploymentsByProject(ctx context.Context, projectID int64) ([]Deployment, error)
	AllDeployments(ctx context.Context) ([]Deployment, error)
	// DeploymentsByUser returns every Deployment in the User's Projects.
	DeploymentsByUser(ctx context.Context, userID int64) ([]Deployment, error)
	// DeploymentsByHost returns the Deployments on a Docker host, oldest first.
	DeploymentsByHost(ctx context.Context, hostID int64) ([]Deployment, error)
	UpdateStatus(ctx context.Context, id int64, status Status, errMsg string) error
	DeleteDeployment(ctx context.Context, id int64) error
	UsedHostPorts(ctx context.Context) ([]int, error)
}

// ProjectStore is the slice of the Project store this package needs for access checks.
type ProjectStore interface {
	ProjectByID(ctx context.Context, id int64) (projects.Project, error)
}

// Hosts is what Deployments need from Docker hosts (hosts.Service).
type Hosts interface {
	Get(ctx context.Context, actor auth.User, id int64) (hosts.Host, error)
	Create(ctx context.Context, actor auth.User, in hosts.CreateInput) (hosts.Host, error)
	// Lookup is for background jobs, which have no actor.
	Lookup(ctx context.Context, id int64) (hosts.Host, error)
}

var (
	ErrNotFound   = errors.New("deployment not found")
	ErrNameTaken  = errors.New("this project already has a deployment with this name")
	ErrBusy       = errors.New("deployment is busy, try again in a moment")
	ErrNoFreePort = errors.New("no free host port left")
)

// ValidationError is returned for bad input; its message is safe to show to users.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// Host ports handed out to Image Deployments.
const (
	FirstHostPort = 20000
	LastHostPort  = 20999
)

const (
	deployTimeout = 10 * time.Minute
	actionTimeout = 1 * time.Minute
	// hostReadyTimeout is how long a deploy waits for a new Docker host to be
	// provisioned, on top of deployTimeout.
	hostReadyTimeout = 20 * time.Minute
)

// Service implements the Deployment use cases.
type Service struct {
	// HostPollInterval is how often a deploy checks whether its Docker host is
	// ready. Tests shorten it.
	HostPollInterval time.Duration

	store    Store
	projects ProjectStore
	hosts    Hosts // nil: only local Deployments
	rt       runtime.Runtime
	now      func() time.Time

	createMu sync.Mutex // serializes host port allocation
	locks    sync.Map   // Deployment id -> *sync.Mutex
	jobs     sync.WaitGroup
	jobsCtx  context.Context // cancelled by Close
	cancel   context.CancelFunc
}

// NewService wires the Service. hostSvc may be nil; then only local
// Deployments can be created.
func NewService(store Store, projectStore ProjectStore, rt runtime.Runtime, hostSvc Hosts) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		HostPollInterval: 2 * time.Second,
		store:            store,
		projects:         projectStore,
		hosts:            hostSvc,
		rt:               rt,
		now:              time.Now,
		jobsCtx:          ctx,
		cancel:           cancel,
	}
}

// Wait blocks until every background deploy has finished. Used in tests.
func (s *Service) Wait() {
	s.jobs.Wait()
}

// Close cancels background deploys and waits for them to stop. Deployments
// interrupted this way stay pending and are marked failed by
// RecoverInterrupted on the next start.
func (s *Service) Close() {
	s.cancel()
	s.jobs.Wait()
}

// List returns a Project's Deployments if the actor may see the Project.
func (s *Service) List(ctx context.Context, actor auth.User, projectID int64) ([]Deployment, error) {
	if err := s.checkProject(ctx, actor, projectID); err != nil {
		return nil, err
	}
	return s.store.DeploymentsByProject(ctx, projectID)
}

// Get returns the Deployment if the actor may see its Project, otherwise ErrNotFound.
func (s *Service) Get(ctx context.Context, actor auth.User, id int64) (Deployment, error) {
	d, err := s.store.DeploymentByID(ctx, id)
	if err != nil {
		return Deployment{}, err
	}
	if err := s.checkProject(ctx, actor, d.ProjectID); err != nil {
		if errors.Is(err, projects.ErrNotFound) {
			return Deployment{}, ErrNotFound
		}
		return Deployment{}, err
	}
	return d, nil
}

// ListOnHost returns the Deployments on a Docker host the actor may see.
func (s *Service) ListOnHost(ctx context.Context, actor auth.User, hostID int64) ([]Deployment, error) {
	if s.hosts == nil {
		return nil, hosts.ErrNotFound
	}
	if _, err := s.hosts.Get(ctx, actor, hostID); err != nil {
		return nil, err
	}
	return s.store.DeploymentsByHost(ctx, hostID)
}

// Usage summarises a User's Deployments.
type Usage struct {
	Deployments int
	Running     int
	// MonthlyCostEURCents is the sum of the Plan prices of running local
	// Deployments; Deployments on Docker hosts are paid for by the host's Plan.
	// Display only: no money moves.
	MonthlyCostEURCents int
}

// UsageFor returns the actor's own usage.
func (s *Service) UsageFor(ctx context.Context, actor auth.User) (Usage, error) {
	list, err := s.store.DeploymentsByUser(ctx, actor.ID)
	if err != nil {
		return Usage{}, err
	}
	u := Usage{Deployments: len(list)}
	for _, d := range list {
		if d.Status != StatusRunning {
			continue
		}
		u.Running++
		if p, ok := plans.ByID(d.PlanID); ok {
			u.MonthlyCostEURCents += p.PriceEURCents
		}
	}
	return u, nil
}

// checkProject returns projects.ErrNotFound unless the actor may see the Project.
func (s *Service) checkProject(ctx context.Context, actor auth.User, projectID int64) error {
	p, err := s.projects.ProjectByID(ctx, projectID)
	if err != nil {
		return err
	}
	if !p.VisibleTo(actor) {
		return projects.ErrNotFound
	}
	return nil
}

// lock returns the Deployment's lock.
func (s *Service) lock(id int64) *sync.Mutex {
	m, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// background runs fn after the request has returned, with the Deployment's lock
// already held by the caller. It releases the lock when fn is done.
func (s *Service) background(id int64, timeout time.Duration, fn func(ctx context.Context)) {
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer s.lock(id).Unlock()
		ctx, cancel := context.WithTimeout(s.jobsCtx, timeout)
		defer cancel()
		fn(ctx)
	}()
}

// setStatus records a Status change, logging (not returning) store errors:
// it runs in background jobs where there's nobody to return them to.
func (s *Service) setStatus(ctx context.Context, id int64, status Status, errMsg string) {
	if err := s.store.UpdateStatus(context.WithoutCancel(ctx), id, status, errMsg); err != nil {
		slog.Error("update deployment status", "id", id, "status", status, "err", err)
	}
}

func specFor(d Deployment) runtime.Spec {
	plan, _ := plans.ByID(d.PlanID)
	return runtime.Spec{
		DeploymentID:  d.ID,
		Type:          d.Source.Type,
		Image:         d.Source.Image,
		ContainerPort: d.Source.ContainerPort,
		HostPort:      d.HostPort,
		Env:           d.Source.Env,
		ComposeYAML:   d.Source.ComposeYAML,
		CPUs:          plan.CPUs,
		MemoryMB:      plan.MemoryMB,
	}
}
