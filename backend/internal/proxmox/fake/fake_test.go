package fake_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"oblak/internal/proxmox"
	"oblak/internal/proxmox/fake"
)

// clock is a manual clock, so tests decide when tasks end and VMs boot.
type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

const (
	taskDelay = 2 * time.Second
	bootDelay = 15 * time.Second
)

func newFake(t *testing.T) (*fake.Client, *clock) {
	t.Helper()
	clk := &clock{t: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)}
	c := fake.New()
	c.TaskDelay, c.BootDelay, c.Now = taskDelay, bootDelay, clk.now
	return c, clk
}

// finish lets a task end and checks that it succeeded.
func finish(t *testing.T, c *fake.Client, clk *clock, task proxmox.TaskID) {
	t.Helper()
	clk.advance(taskDelay)
	st, err := c.TaskStatus(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Succeeded() {
		t.Fatalf("task %s: %+v, want success", task, st)
	}
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// clone creates a VM from the Docker template and waits for the clone.
func clone(t *testing.T, c *fake.Client, clk *clock, name string) proxmox.VMID {
	t.Helper()
	ctx := context.Background()
	id := must[proxmox.VMID](t)(c.NextID(ctx))
	task := must[proxmox.TaskID](t)(c.Clone(ctx, proxmox.CloneRequest{Template: fake.TemplateDocker, NewID: id, Name: name, Pool: "platform"}))
	finish(t, c, clk, task)
	return id
}

func TestProvisioningHappyPath(t *testing.T) {
	ctx := context.Background()
	c, clk := newFake(t)

	id := must[proxmox.VMID](t)(c.NextID(ctx))
	if id != 100 {
		t.Fatalf("NextID = %d, want 100", id)
	}
	task := must[proxmox.TaskID](t)(c.Clone(ctx, proxmox.CloneRequest{Template: fake.TemplateDocker, NewID: id, Name: "ana-docker-1", Pool: "platform"}))

	// The VM exists at once but is locked while the clone runs.
	st := must[proxmox.VMStatus](t)(c.Status(ctx, id))
	if st.Lock != "clone" {
		t.Fatalf("lock during clone = %q, want clone", st.Lock)
	}
	if _, err := c.Configure(ctx, id, proxmox.Config{Cores: 2}); !errors.Is(err, proxmox.ErrLocked) {
		t.Fatalf("Configure during clone: err = %v, want ErrLocked", err)
	}
	finish(t, c, clk, task)

	finish(t, c, clk, must[proxmox.TaskID](t)(c.Configure(ctx, id, proxmox.Config{
		Cores: 2, MemoryMB: 4096, CIUser: "oblak", SSHKeys: []string{"ssh-ed25519 AAAA ana@laptop"},
		IPConfig: "ip=10.20.0.15/24,gw=10.20.0.1", Bridge: "vmbr1", VLANTag: 20,
	})))
	finish(t, c, clk, must[proxmox.TaskID](t)(c.GrowDisk(ctx, id, "scsi0", 20)))
	finish(t, c, clk, must[proxmox.TaskID](t)(c.Power(ctx, id, proxmox.Start)))

	// Running, but the guest agent only answers once the VM has booted.
	if err := c.AgentPing(ctx, id); !errors.Is(err, proxmox.ErrAgentNotRunning) {
		t.Fatalf("AgentPing right after start: err = %v, want ErrAgentNotRunning", err)
	}
	clk.advance(bootDelay)
	if err := c.AgentPing(ctx, id); err != nil {
		t.Fatalf("AgentPing after boot: %v", err)
	}

	ifaces := must[[]proxmox.NetInterface](t)(c.AgentInterfaces(ctx, id))
	if got, want := eth0(t, ifaces).Addresses[0], netip.MustParsePrefix("10.20.0.15/24"); got != want {
		t.Fatalf("eth0 address = %v, want %v", got, want)
	}

	// The worker hands the Docker agent its token through the guest agent.
	if err := c.AgentWriteFile(ctx, id, "/etc/oblak-agent/token", []byte("s3cret")); err != nil {
		t.Fatal(err)
	}
	if got := string(must[[]byte](t)(c.AgentReadFile(ctx, id, "/etc/oblak-agent/token"))); got != "s3cret" {
		t.Fatalf("token read back = %q", got)
	}
	// Like the real guest agent, file-write doesn't create directories.
	if err := c.AgentWriteFile(ctx, id, "/etc/nowhere/token", []byte("x")); !errors.Is(err, proxmox.ErrFileNotFound) {
		t.Fatalf("write into a missing directory: err = %v, want ErrFileNotFound", err)
	}

	st = must[proxmox.VMStatus](t)(c.Status(ctx, id))
	if st.State != proxmox.Running || st.Cores != 2 || st.MemoryMB != 4096 || st.DiskGB != 40 || st.Lock != "" {
		t.Fatalf("status = %+v", st)
	}
	if st.Uptime != bootDelay {
		t.Fatalf("uptime = %v, want %v", st.Uptime, bootDelay)
	}
}

func TestFailedCloneLeavesNothingBehind(t *testing.T) {
	ctx := context.Background()
	c, clk := newFake(t)

	id := must[proxmox.VMID](t)(c.NextID(ctx))
	task := must[proxmox.TaskID](t)(c.Clone(ctx, proxmox.CloneRequest{Template: fake.TemplateDocker, NewID: id, Name: "fail-demo"}))
	clk.advance(taskDelay)

	st := must[proxmox.TaskStatus](t)(c.TaskStatus(ctx, task))
	if st.Running || st.Succeeded() || !strings.Contains(st.ExitStatus, "clone failed") {
		t.Fatalf("task status = %+v, want a failed clone", st)
	}
	if _, err := c.Status(ctx, id); !errors.Is(err, proxmox.ErrNotFound) {
		t.Fatalf("Status after failed clone: err = %v, want ErrNotFound", err)
	}
	if again := must[proxmox.VMID](t)(c.NextID(ctx)); again != id {
		t.Fatalf("NextID after failed clone = %d, want %d again", again, id)
	}
}

func TestCloneRejectsBadRequests(t *testing.T) {
	ctx := context.Background()
	c, clk := newFake(t)
	used := clone(t, c, clk, "ana-docker-1")

	tests := map[string]struct {
		req  proxmox.CloneRequest
		want error
	}{
		"id in use":        {proxmox.CloneRequest{Template: fake.TemplateDocker, NewID: used, Name: "x"}, proxmox.ErrConflict},
		"missing template": {proxmox.CloneRequest{Template: 4242, NewID: 200, Name: "x"}, proxmox.ErrNotFound},
		"not a template":   {proxmox.CloneRequest{Template: used, NewID: 200, Name: "x"}, proxmox.ErrInvalid},
		"reserved id":      {proxmox.CloneRequest{Template: fake.TemplateDocker, NewID: 99, Name: "x"}, proxmox.ErrInvalid},
		"no name":          {proxmox.CloneRequest{Template: fake.TemplateDocker, NewID: 200}, proxmox.ErrInvalid},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := c.Clone(ctx, tc.req); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestConfigureValidates(t *testing.T) {
	ctx := context.Background()
	c, clk := newFake(t)
	id := clone(t, c, clk, "ana-docker-1")

	for name, cfg := range map[string]proxmox.Config{
		"tag without bridge": {VLANTag: 20},
		"tag out of range":   {Bridge: "vmbr1", VLANTag: 5000},
		"bad ipconfig":       {IPConfig: "ip=10.20.0.15"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := c.Configure(ctx, id, cfg); !errors.Is(err, proxmox.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
	if _, err := c.GrowDisk(ctx, id, "scsi0", -5); !errors.Is(err, proxmox.ErrInvalid) {
		t.Fatalf("shrinking a disk: err = %v, want ErrInvalid", err)
	}
}

func TestCloudInitAppliesOnNextBoot(t *testing.T) {
	ctx := context.Background()
	c, clk := newFake(t)
	id := clone(t, c, clk, "ana-docker-1")

	finish(t, c, clk, must[proxmox.TaskID](t)(c.Power(ctx, id, proxmox.Start)))
	clk.advance(bootDelay)
	dhcp := eth0(t, must[[]proxmox.NetInterface](t)(c.AgentInterfaces(ctx, id))).Addresses[0]

	static := netip.MustParsePrefix("10.20.0.30/24")
	finish(t, c, clk, must[proxmox.TaskID](t)(c.Configure(ctx, id, proxmox.Config{IPConfig: "ip=" + static.String()})))
	if got := eth0(t, must[[]proxmox.NetInterface](t)(c.AgentInterfaces(ctx, id))).Addresses[0]; got != dhcp {
		t.Fatalf("address changed to %v without a reboot", got)
	}

	finish(t, c, clk, must[proxmox.TaskID](t)(c.Power(ctx, id, proxmox.Reboot)))
	clk.advance(bootDelay)
	if got := eth0(t, must[[]proxmox.NetInterface](t)(c.AgentInterfaces(ctx, id))).Addresses[0]; got != static {
		t.Fatalf("address after reboot = %v, want %v", got, static)
	}
}

func TestPowerStateRules(t *testing.T) {
	ctx := context.Background()
	c, clk := newFake(t)
	id := clone(t, c, clk, "ana-docker-1")

	// Shutting down a stopped VM fails; stopping one succeeds and does nothing.
	shutdown := must[proxmox.TaskID](t)(c.Power(ctx, id, proxmox.Shutdown))
	clk.advance(taskDelay)
	if st := must[proxmox.TaskStatus](t)(c.TaskStatus(ctx, shutdown)); st.Succeeded() {
		t.Fatal("shutdown of a stopped VM succeeded")
	}
	finish(t, c, clk, must[proxmox.TaskID](t)(c.Power(ctx, id, proxmox.Stop)))

	finish(t, c, clk, must[proxmox.TaskID](t)(c.Power(ctx, id, proxmox.Start)))
	start := must[proxmox.TaskID](t)(c.Power(ctx, id, proxmox.Start))
	clk.advance(taskDelay)
	if st := must[proxmox.TaskStatus](t)(c.TaskStatus(ctx, start)); !strings.Contains(st.ExitStatus, "already running") {
		t.Fatalf("second start: %+v, want already running", st)
	}

	// Delete needs a stopped VM.
	if _, err := c.Delete(ctx, id); !errors.Is(err, proxmox.ErrRunning) {
		t.Fatalf("Delete of a running VM: err = %v, want ErrRunning", err)
	}
	finish(t, c, clk, must[proxmox.TaskID](t)(c.Power(ctx, id, proxmox.Shutdown)))
	finish(t, c, clk, must[proxmox.TaskID](t)(c.Delete(ctx, id)))
	if _, err := c.Status(ctx, id); !errors.Is(err, proxmox.ErrNotFound) {
		t.Fatalf("Status after delete: err = %v, want ErrNotFound", err)
	}
}

func TestK3sCloneHasKubeconfigAfterFirstBoot(t *testing.T) {
	ctx := context.Background()
	c, clk := newFake(t)

	id := must[proxmox.VMID](t)(c.NextID(ctx))
	finish(t, c, clk, must[proxmox.TaskID](t)(c.Clone(ctx, proxmox.CloneRequest{Template: fake.TemplateK3s, NewID: id, Name: "ana-k3s-1"})))
	finish(t, c, clk, must[proxmox.TaskID](t)(c.Power(ctx, id, proxmox.Start)))
	clk.advance(bootDelay)

	kubeconfig := string(must[[]byte](t)(c.AgentReadFile(ctx, id, fake.KubeconfigPath)))
	// Like the real one, it points at loopback; the backend must rewrite it.
	if !strings.Contains(kubeconfig, "server: https://127.0.0.1:6443") {
		t.Fatalf("kubeconfig = %q", kubeconfig)
	}
	if _, err := c.AgentReadFile(ctx, id, "/nope"); !errors.Is(err, proxmox.ErrFileNotFound) {
		t.Fatalf("missing file: err = %v, want ErrFileNotFound", err)
	}
}

func TestDriftIsVisibleInListVMs(t *testing.T) {
	ctx := context.Background()
	c, clk := newFake(t)
	keep := clone(t, c, clk, "ana-docker-1")
	gone := clone(t, c, clk, "ana-docker-2")
	finish(t, c, clk, must[proxmox.TaskID](t)(c.Power(ctx, keep, proxmox.Start)))

	c.Crash(keep)
	c.DeleteOutside(gone)

	list := must[[]proxmox.VMInfo](t)(c.ListVMs(ctx))
	var ids []proxmox.VMID
	for _, v := range list {
		if !v.Template {
			ids = append(ids, v.ID)
		}
	}
	if len(ids) != 1 || ids[0] != keep {
		t.Fatalf("VMs = %v, want only %d", ids, keep)
	}
	if st := must[proxmox.VMStatus](t)(c.Status(ctx, keep)); st.State != proxmox.Stopped {
		t.Fatalf("crashed VM state = %s, want stopped", st.State)
	}
}

func TestMetrics(t *testing.T) {
	ctx := context.Background()
	c, clk := newFake(t)
	id := clone(t, c, clk, "ana-docker-1")

	for _, p := range must[[]proxmox.MetricPoint](t)(c.Metrics(ctx, id, proxmox.Hour)) {
		if p.CPU != 0 || p.MemUsed != 0 {
			t.Fatalf("stopped VM uses resources: %+v", p)
		}
	}
	finish(t, c, clk, must[proxmox.TaskID](t)(c.Power(ctx, id, proxmox.Start)))
	points := must[[]proxmox.MetricPoint](t)(c.Metrics(ctx, id, proxmox.Day))
	if len(points) != 60 || points[59].CPU <= 0 || points[59].MemUsed >= points[59].MemTotal {
		t.Fatalf("running VM metrics look wrong: %d points, last %+v", len(points), points[len(points)-1])
	}
	if _, err := c.Metrics(ctx, id, "year"); !errors.Is(err, proxmox.ErrInvalid) {
		t.Fatalf("unknown timeframe: err = %v, want ErrInvalid", err)
	}
}

// The wait helpers run on the real clock with short delays.
func TestWaitHelpers(t *testing.T) {
	ctx := context.Background()
	c := fake.New()
	c.TaskDelay, c.BootDelay = 20*time.Millisecond, 20*time.Millisecond
	const poll = 5 * time.Millisecond

	id := must[proxmox.VMID](t)(c.NextID(ctx))
	task := must[proxmox.TaskID](t)(c.Clone(ctx, proxmox.CloneRequest{Template: fake.TemplateDocker, NewID: id, Name: "ok"}))
	if err := proxmox.WaitTask(ctx, c, task, poll); err != nil {
		t.Fatalf("WaitTask: %v", err)
	}
	start := must[proxmox.TaskID](t)(c.Power(ctx, id, proxmox.Start))
	if err := proxmox.WaitTask(ctx, c, start, poll); err != nil {
		t.Fatal(err)
	}
	if err := proxmox.WaitAgent(ctx, c, id, poll); err != nil {
		t.Fatalf("WaitAgent: %v", err)
	}

	// A failed task comes back as a *TaskError.
	bad := must[proxmox.TaskID](t)(c.Clone(ctx, proxmox.CloneRequest{Template: fake.TemplateDocker, NewID: id + 1, Name: "fail"}))
	var taskErr *proxmox.TaskError
	if err := proxmox.WaitTask(ctx, c, bad, poll); !errors.As(err, &taskErr) {
		t.Fatalf("WaitTask on a failing clone: err = %v, want *TaskError", err)
	}

	// An agent that never answers ends with the caller's deadline.
	silent := id + 2
	if err := proxmox.WaitTask(ctx, c, must[proxmox.TaskID](t)(c.Clone(ctx, proxmox.CloneRequest{Template: fake.TemplateDocker, NewID: silent, Name: "noagent"})), poll); err != nil {
		t.Fatal(err)
	}
	if err := proxmox.WaitTask(ctx, c, must[proxmox.TaskID](t)(c.Power(ctx, silent, proxmox.Start)), poll); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if err := proxmox.WaitAgent(short, c, silent, poll); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitAgent on a silent VM: err = %v, want DeadlineExceeded", err)
	}
}

// eth0 finds the VM's own interface; Docker hosts also report docker0.
func eth0(t *testing.T, ifaces []proxmox.NetInterface) proxmox.NetInterface {
	t.Helper()
	for _, i := range ifaces {
		if i.Name == "eth0" {
			return i
		}
	}
	t.Fatalf("no eth0 in %+v", ifaces)
	return proxmox.NetInterface{}
}
