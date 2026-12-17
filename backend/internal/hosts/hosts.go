// Package hosts owns Docker hosts: dedicated VMs that belong to one User and
// will run their Deployments' containers (ADR-0006). It creates and manages
// them on Proxmox through proxmox.Client only (ADR-0005).
//
// It depends only on interfaces: Store (SQLite in practice) and proxmox.Client
// (fake or, later, the real API).
//
// Concurrency follows the deployments package: every Docker host has a lock.
// Background jobs (provisioning, deleting) hold it for the whole job; user
// actions only TryLock it and report ErrBusy if it's taken; the status sync
// skips locked Docker hosts.
package hosts

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"oblak/internal/auth"
	"oblak/internal/plans"
	"oblak/internal/proxmox"
)

// Status is the lifecycle state of a Docker host.
type Status string

const (
	StatusProvisioning Status = "provisioning" // the VM is being created
	StatusRunning      Status = "running"
	StatusStopped      Status = "stopped"
	StatusFailed       Status = "failed"   // provisioning or deleting failed, or the VM disappeared
	StatusDeleting     Status = "deleting" // the VM is being removed
)

// Host is a Docker host: one User's dedicated VM.
type Host struct {
	ID     int64
	UserID int64
	Name   string
	PlanID string
	Status Status
	Error  string // why it failed; empty unless Status is failed

	// VMID is the Proxmox VM id; 0 until provisioning allocates one, and again
	// after a failed provisioning cleaned up its VM. Never shown to Users.
	VMID proxmox.VMID
	// IP is the VM's address, read from the guest agent; empty until it has run.
	IP string
	// AgentToken authenticates Oblak to the Docker agent on the VM.
	// Stored in plain text for now; see ADR-0006.
	AgentToken string
	// AgentCertSHA256 is the fingerprint of the Docker agent's certificate,
	// read during provisioning. Oblak trusts the agent only if it presents
	// exactly this certificate (ADR-0007).
	AgentCertSHA256 string

	CreatedAt time.Time
}

// VisibleTo reports whether the User may see and manage the Docker host.
func (h Host) VisibleTo(u auth.User) bool {
	return h.UserID == u.ID || u.IsAdmin
}

// Store persists Docker hosts.
type Store interface {
	// CreateHost assigns the ID. Returns ErrNameTaken if the User already has
	// a Docker host with that name.
	CreateHost(ctx context.Context, h Host) (Host, error)
	// HostByID returns ErrNotFound if there is no such Docker host.
	HostByID(ctx context.Context, id int64) (Host, error)
	// HostsByUser returns the User's Docker hosts, newest first.
	HostsByUser(ctx context.Context, userID int64) ([]Host, error)
	AllHosts(ctx context.Context) ([]Host, error)
	UpdateHostStatus(ctx context.Context, id int64, status Status, errMsg string) error
	// SetHostVM records the Docker host's VM id; 0 clears it.
	SetHostVM(ctx context.Context, id int64, vmid proxmox.VMID) error
	// SetHostReady marks the Docker host running, with its address and what
	// Oblak needs to reach its Docker agent: the token and the certificate fingerprint.
	SetHostReady(ctx context.Context, id int64, ip, agentToken, agentCertSHA256 string) error
	DeleteHost(ctx context.Context, id int64) error
	// CountDeploymentsOnHost counts the Deployments that run on the Docker host.
	CountDeploymentsOnHost(ctx context.Context, id int64) (int, error)
}

var (
	ErrNotFound  = errors.New("docker host not found")
	ErrNameTaken = errors.New("you already have a docker host with this name")
	ErrBusy      = errors.New("docker host is busy, try again in a moment")
	// ErrActionFailed wraps a start, stop or reboot that Proxmox didn't carry out.
	ErrActionFailed = errors.New("the action failed on the server")
	// ErrHasDeployments refuses to delete a Docker host that Deployments still run on.
	ErrHasDeployments = errors.New("this docker host still has deployments; delete them first")
)

// ValidationError is returned for bad input; its message is safe to show to users.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// Settings say how Docker hosts are created on Proxmox.
type Settings struct {
	Template proxmox.VMID // the Docker host template to clone
	Pool     string       // resource pool the API token may manage
	Storage  string       // storage for the VMs' disks; "" = the template's
	Bridge   string       // network bridge for the VMs' NIC
	VLANTag  int          // VLAN of the tenant network; 0 = untagged
	CIUser   string       // the cloud-init user on the VM
}

const (
	provisionTimeout = 15 * time.Minute
	deleteTimeout    = 10 * time.Minute
	actionTimeout    = 2 * time.Minute
)

// Service implements the Docker host use cases.
type Service struct {
	// PollInterval is how often jobs check Proxmox tasks and the guest agent.
	PollInterval time.Duration
	// BootTimeout is how long provisioning waits for the guest agent to answer.
	BootTimeout time.Duration

	store Store
	px    proxmox.Client
	cfg   Settings
	now   func() time.Time

	allocMu sync.Mutex // serializes VM id allocation and cloning
	locks   sync.Map   // Docker host id -> *sync.Mutex
	jobs    sync.WaitGroup
	jobsCtx context.Context // cancelled by Close
	cancel  context.CancelFunc
}

func NewService(store Store, px proxmox.Client, cfg Settings) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		PollInterval: 2 * time.Second,
		BootTimeout:  5 * time.Minute,
		store:        store,
		px:           px,
		cfg:          cfg,
		now:          time.Now,
		jobsCtx:      ctx,
		cancel:       cancel,
	}
}

// Wait blocks until every background job has finished. Used in tests.
func (s *Service) Wait() {
	s.jobs.Wait()
}

// Close cancels background jobs and waits for them to stop. RecoverInterrupted
// deals with what they leave behind on the next start.
func (s *Service) Close() {
	s.cancel()
	s.jobs.Wait()
}

// List returns the actor's own Docker hosts.
func (s *Service) List(ctx context.Context, actor auth.User) ([]Host, error) {
	return s.store.HostsByUser(ctx, actor.ID)
}

// Get returns the Docker host if the actor may see it, otherwise ErrNotFound.
func (s *Service) Get(ctx context.Context, actor auth.User, id int64) (Host, error) {
	h, err := s.store.HostByID(ctx, id)
	if err != nil {
		return Host{}, err
	}
	if !h.VisibleTo(actor) {
		return Host{}, ErrNotFound
	}
	return h, nil
}

// Lookup returns the Docker host without an access check. For other services'
// background jobs, which have no actor; never for answering a request.
func (s *Service) Lookup(ctx context.Context, id int64) (Host, error) {
	return s.store.HostByID(ctx, id)
}

// Usage summarises a User's Docker hosts.
type Usage struct {
	Hosts   int
	Running int
	// MonthlyCostEURCents is the sum of the Plan prices of running Docker
	// hosts. Display only: no money moves.
	MonthlyCostEURCents int
}

// UsageFor returns the actor's own usage.
func (s *Service) UsageFor(ctx context.Context, actor auth.User) (Usage, error) {
	list, err := s.store.HostsByUser(ctx, actor.ID)
	if err != nil {
		return Usage{}, err
	}
	u := Usage{Hosts: len(list)}
	for _, h := range list {
		if h.Status != StatusRunning {
			continue
		}
		u.Running++
		if p, ok := plans.HostPlanByID(h.PlanID); ok {
			u.MonthlyCostEURCents += p.PriceEURCents
		}
	}
	return u, nil
}

// lock returns the Docker host's lock.
func (s *Service) lock(id int64) *sync.Mutex {
	m, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// background runs fn after the request has returned, with the Docker host's
// lock already held by the caller. It releases the lock when fn is done.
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
	if err := s.store.UpdateHostStatus(context.WithoutCancel(ctx), id, status, errMsg); err != nil {
		slog.Error("update docker host status", "id", id, "status", status, "err", err)
	}
}

// setVM records the VM id, logging store errors like setStatus.
func (s *Service) setVM(ctx context.Context, id int64, vmid proxmox.VMID) {
	if err := s.store.SetHostVM(context.WithoutCancel(ctx), id, vmid); err != nil {
		slog.Error("update docker host vm id", "id", id, "vmid", vmid, "err", err)
	}
}
