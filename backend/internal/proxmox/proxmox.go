// Package proxmox defines how Oblak talks to the Proxmox VE API (ADR-0005).
//
// Everything that provisions or manages VMs goes through the Client interface,
// never through HTTP directly. Implementations:
//   - proxmox/fake: in memory, for UI development, tests and demos without Proxmox
//   - proxmox/pve: the real HTTP client (ADR-0009)
//
// The interface covers only the endpoints Oblak uses, not the whole Proxmox
// API. Oblak runs on a single Proxmox node, so the node name belongs to a
// client's configuration, not to each call.
//
// Calls that change a VM don't wait: they return a TaskID (a Proxmox UPID),
// and the VM stays locked until the task ends. Use WaitTask to wait for one.
// A change Proxmox finished at once returns an empty TaskID.
package proxmox

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"time"
)

// VMID is a Proxmox VM id. Ids below 100 are reserved by Proxmox.
type VMID int

// TaskID identifies a Proxmox task (a UPID such as "UPID:pve:...:qmclone:105:...").
type TaskID string

// Errors every Client implementation returns, so callers can use errors.Is.
var (
	ErrNotFound        = errors.New("proxmox: VM or task does not exist")
	ErrConflict        = errors.New("proxmox: VM id is already in use")
	ErrLocked          = errors.New("proxmox: VM is locked by a running task")
	ErrRunning         = errors.New("proxmox: VM must be stopped first")
	ErrInvalid         = errors.New("proxmox: invalid request")
	ErrAgentNotRunning = errors.New("proxmox: QEMU guest agent is not running")
	ErrFileNotFound    = errors.New("proxmox: file does not exist in the guest")
)

// TaskError is returned by WaitTask when a task ends without success. Its
// message is Proxmox's own; Task identifies the task for the logs.
type TaskError struct {
	Task       TaskID
	ExitStatus string // Proxmox's message, e.g. "clone failed: ..."
}

func (e *TaskError) Error() string {
	return "proxmox task failed: " + e.ExitStatus
}

// CloneRequest describes a full clone of a template. Oblak always makes full
// clones, so a VM never depends on its template's disk.
type CloneRequest struct {
	Template VMID   // the template to clone
	NewID    VMID   // usually from NextID
	Name     string // the new VM's name; DNS-safe
	Pool     string // resource pool the API token may manage, e.g. "platform"
	Storage  string // target storage; "" means the template's storage
}

// Config changes a VM's settings. Zero values leave a setting unchanged.
//
// Cloud-init settings (CIUser, SSHKeys, IPConfig, Nameserver) take effect on
// the VM's next boot, not on a running VM.
type Config struct {
	Cores    int
	MemoryMB int

	CIUser     string
	SSHKeys    []string // OpenSSH public keys, one per entry; the real client encodes them
	IPConfig   string   // ipconfig0: "ip=10.20.0.15/24,gw=10.20.0.1" or "ip=dhcp"
	Nameserver string

	// Bridge and VLANTag set net0. VLANTag is only valid together with Bridge.
	Bridge  string
	VLANTag int

	// Agent enables the QEMU guest agent; false leaves the setting unchanged.
	// Oblak's templates already have it enabled.
	Agent bool
}

// PowerAction is a change of a VM's power state.
type PowerAction string

const (
	Start    PowerAction = "start"
	Shutdown PowerAction = "shutdown" // graceful, through ACPI or the guest agent
	Stop     PowerAction = "stop"     // immediate, like pulling the plug
	Reboot   PowerAction = "reboot"
)

// PowerState is what Proxmox reports about a VM.
type PowerState string

const (
	Running PowerState = "running"
	Stopped PowerState = "stopped"
)

// VMStatus is a VM's current state and size.
type VMStatus struct {
	ID       VMID
	Name     string
	State    PowerState
	Cores    int
	MemoryMB int
	DiskGB   int
	Uptime   time.Duration
	Lock     string // non-empty while a task holds the VM, e.g. "clone"
	Template bool
}

// VMInfo is one entry of ListVMs.
type VMInfo struct {
	ID       VMID
	Name     string
	State    PowerState
	Pool     string
	Template bool
}

// TaskStatus is a task's progress.
type TaskStatus struct {
	Running bool
	// ExitStatus is empty while running, "OK" on success, and Proxmox's error
	// message on failure. "WARNINGS: n" also counts as success.
	ExitStatus string
}

// Succeeded reports whether the task has ended successfully.
func (s TaskStatus) Succeeded() bool {
	return !s.Running && (s.ExitStatus == "OK" || strings.HasPrefix(s.ExitStatus, "WARNINGS:"))
}

// NetInterface is a network interface as the guest agent reports it.
type NetInterface struct {
	Name      string
	MAC       string
	Addresses []netip.Prefix
}

// Timeframe selects the range of Metrics.
type Timeframe string

const (
	Hour Timeframe = "hour"
	Day  Timeframe = "day"
	Week Timeframe = "week"
)

// MetricPoint is one sample of a VM's resource usage.
type MetricPoint struct {
	Time       time.Time
	CPU        float64 // share of the VM's cores in use, 0 to 1
	MemUsed    uint64  // bytes
	MemTotal   uint64  // bytes
	NetInRate  float64 // bytes per second
	NetOutRate float64 // bytes per second
}

// Client is the part of the Proxmox VE API that Oblak uses.
type Client interface {
	// NextID returns a free VM id. It doesn't reserve it: two callers can get
	// the same id, and the second Clone then fails with ErrConflict.
	NextID(ctx context.Context) (VMID, error)

	// Clone starts a full clone of a template.
	Clone(ctx context.Context, req CloneRequest) (TaskID, error)
	// Configure changes CPU, memory, cloud-init and network settings.
	Configure(ctx context.Context, id VMID, cfg Config) (TaskID, error)
	// GrowDisk adds addGB to the VM's disk (e.g. "scsi0"). Disks only grow.
	GrowDisk(ctx context.Context, id VMID, disk string, addGB int) (TaskID, error)
	// Power starts, shuts down, stops or reboots the VM.
	Power(ctx context.Context, id VMID, action PowerAction) (TaskID, error)
	// Delete removes a stopped VM and its disks. A running VM gives ErrRunning.
	Delete(ctx context.Context, id VMID) (TaskID, error)
	// TaskStatus reports a task's progress.
	TaskStatus(ctx context.Context, task TaskID) (TaskStatus, error)

	// Status returns the VM's current state. It never waits on a lock.
	Status(ctx context.Context, id VMID) (VMStatus, error)
	// ListVMs returns every VM and template, for the drift check.
	ListVMs(ctx context.Context) ([]VMInfo, error)
	// Metrics returns resource usage over the timeframe, oldest first.
	Metrics(ctx context.Context, id VMID, tf Timeframe) ([]MetricPoint, error)

	// The guest agent calls return ErrAgentNotRunning until the VM has booted
	// far enough for the agent to answer.
	AgentPing(ctx context.Context, id VMID) error
	AgentInterfaces(ctx context.Context, id VMID) ([]NetInterface, error)
	AgentWriteFile(ctx context.Context, id VMID, path string, content []byte) error
	AgentReadFile(ctx context.Context, id VMID, path string) ([]byte, error)
}

// WaitTask polls a task every interval until it ends. It returns nil on
// success, a *TaskError on failure, and ctx.Err() if ctx ends first, so give
// every wait a deadline.
//
// An empty task means the change finished without one (Proxmox does that for
// quick config changes and resizes), so there is nothing to wait for.
func WaitTask(ctx context.Context, c Client, task TaskID, interval time.Duration) error {
	if task == "" {
		return nil
	}
	for {
		st, err := c.TaskStatus(ctx, task)
		if err != nil {
			return err
		}
		if !st.Running {
			if st.Succeeded() {
				return nil
			}
			return &TaskError{Task: task, ExitStatus: st.ExitStatus}
		}
		if err := sleep(ctx, interval); err != nil {
			return err
		}
	}
}

// WaitAgent polls the guest agent every interval until it answers, any error
// other than ErrAgentNotRunning occurs, or ctx ends.
func WaitAgent(ctx context.Context, c Client, id VMID, interval time.Duration) error {
	for {
		err := c.AgentPing(ctx, id)
		if !errors.Is(err, ErrAgentNotRunning) {
			return err
		}
		if err := sleep(ctx, interval); err != nil {
			return err
		}
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
