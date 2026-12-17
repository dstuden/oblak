package hosts_test

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"oblak/internal/agentapi"
	"oblak/internal/auth"
	"oblak/internal/hosts"
	"oblak/internal/proxmox"
	pxfake "oblak/internal/proxmox/fake"
	"oblak/internal/store"
)

type fixture struct {
	svc   *hosts.Service
	px    *pxfake.Client
	st    *store.Store
	ana   auth.User
	bojan auth.User
	admin auth.User
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	authSvc := auth.NewService(st, nil)
	ana, err := authSvc.Register(ctx, "ana@example.com", "geslo1234")
	if err != nil {
		t.Fatal(err)
	}
	bojan, err := authSvc.Register(ctx, "bojan@example.com", "geslo1234")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authSvc.EnsureAdmin(ctx, "admin@oblak.local", "admin"); err != nil {
		t.Fatal(err)
	}
	admin, _, err := st.UserByEmail(ctx, "admin@oblak.local")
	if err != nil {
		t.Fatal(err)
	}

	px := pxfake.New()
	px.TaskDelay, px.BootDelay = 0, 0
	svc := newService(st, px)
	t.Cleanup(svc.Wait)
	return fixture{svc: svc, px: px, st: st, ana: ana, bojan: bojan, admin: admin}
}

func newService(st *store.Store, px proxmox.Client) *hosts.Service {
	svc := hosts.NewService(st, px, hosts.Settings{Template: pxfake.TemplateDocker, Pool: "oblak", Bridge: "vmbr1", VLANTag: 20, CIUser: "oblak"})
	svc.PollInterval = time.Millisecond
	svc.BootTimeout = time.Second
	return svc
}

// create makes a Docker host and waits for its provisioning job.
func (f fixture) create(t *testing.T, owner auth.User, name, planID string) hosts.Host {
	t.Helper()
	ctx := context.Background()
	h, err := f.svc.Create(ctx, owner, hosts.CreateInput{Name: name, PlanID: planID})
	if err != nil {
		t.Fatal(err)
	}
	if h.Status != hosts.StatusProvisioning {
		t.Fatalf("new docker host status = %s, want provisioning", h.Status)
	}
	f.svc.Wait()
	h, err = f.svc.Get(ctx, owner, h.ID)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// userVMs lists the fake's VMs, without templates.
func (f fixture) userVMs(t *testing.T) []proxmox.VMInfo {
	t.Helper()
	all, err := f.px.ListVMs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var vms []proxmox.VMInfo
	for _, v := range all {
		if !v.Template {
			vms = append(vms, v)
		}
	}
	return vms
}

func TestProvisioningBuildsTheVM(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	h := f.create(t, f.ana, "Web server", "host-m")
	if h.Status != hosts.StatusRunning || h.Error != "" || h.IP == "" || h.VMID == 0 || len(h.AgentToken) != 64 {
		t.Fatalf("docker host = %+v, want running with an IP, a VM and a token", h)
	}

	st, err := f.px.Status(ctx, h.VMID)
	if err != nil {
		t.Fatal(err)
	}
	// Plan M: 2 cores, 2 GB, 40 GB disk (the template has 20 GB, so it grew).
	if st.State != proxmox.Running || st.Cores != 2 || st.MemoryMB != 2048 || st.DiskGB != 40 {
		t.Fatalf("VM = %+v, want running with plan M's size", st)
	}
	if want := "oblak-h" + strconv.FormatInt(h.ID, 10) + "-web-server"; st.Name != want {
		t.Fatalf("VM name = %q, want %q", st.Name, want)
	}
	token, err := f.px.AgentReadFile(ctx, h.VMID, agentapi.TokenPath)
	if err != nil || string(token) != h.AgentToken {
		t.Fatalf("agent token on the VM = %q, %v; want the stored token", token, err)
	}
	// The pinned fingerprint is the one of the certificate on the VM.
	certPEM, err := f.px.AgentReadFile(ctx, h.VMID, agentapi.CertPath)
	if err != nil {
		t.Fatal(err)
	}
	if fp, _ := agentapi.FingerprintPEM(certPEM); h.AgentCertSHA256 == "" || h.AgentCertSHA256 != fp {
		t.Fatalf("stored fingerprint = %q, want %q", h.AgentCertSHA256, fp)
	}
	if vms := f.userVMs(t); len(vms) != 1 || vms[0].Pool != "oblak" {
		t.Fatalf("VMs = %+v, want one in pool oblak", vms)
	}
}

func TestEveryHostHasItsOwnAgentCertificate(t *testing.T) {
	f := newFixture(t)
	a := f.create(t, f.ana, "web", "host-s")
	b := f.create(t, f.ana, "db", "host-s")
	if a.AgentCertSHA256 == b.AgentCertSHA256 {
		t.Fatal("two Docker hosts share one agent certificate")
	}
}

func TestTemplateWithoutAgentFailsClearly(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	// A template someone forgot to install oblak-agent in.
	f.px.AddTemplate(pxfake.Template{ID: 9100, Name: "tpl-no-agent", Cores: 1, MemoryMB: 1024, DiskGB: 20})
	svc := hosts.NewService(f.st, f.px, hosts.Settings{Template: 9100, Pool: "oblak", Bridge: "vmbr1"})
	svc.PollInterval, svc.BootTimeout = time.Millisecond, 30*time.Millisecond
	t.Cleanup(svc.Wait)

	h, err := svc.Create(ctx, f.ana, hosts.CreateInput{Name: "web", PlanID: "host-s"})
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	h, _ = svc.Get(ctx, f.ana, h.ID)
	if h.Status != hosts.StatusFailed || !strings.Contains(h.Error, "oblak-agent installed") {
		t.Fatalf("docker host = %+v, want failed pointing at the missing agent", h)
	}
	if vms := f.userVMs(t); len(vms) != 0 {
		t.Fatalf("VMs left behind: %+v", vms)
	}
}

func TestFailedProvisioningRemovesTheVM(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	// "fail" in the name makes the fake's clone fail.
	h := f.create(t, f.ana, "fail-demo", "host-s")
	if h.Status != hosts.StatusFailed || !strings.Contains(h.Error, "clone template") || h.VMID != 0 {
		t.Fatalf("docker host = %+v, want failed in the clone with no VM", h)
	}
	if vms := f.userVMs(t); len(vms) != 0 {
		t.Fatalf("VMs left behind: %+v", vms)
	}

	// Start retries from scratch (and fails the same way here).
	h, err := f.svc.Start(ctx, f.ana, h.ID)
	if err != nil || h.Status != hosts.StatusProvisioning {
		t.Fatalf("Start on failed = %+v, %v; want provisioning", h, err)
	}
	f.svc.Wait()
	if h, _ = f.svc.Get(ctx, f.ana, h.ID); h.Status != hosts.StatusFailed {
		t.Fatalf("after retry = %s, want failed", h.Status)
	}
}

func TestGuestAgentTimeout(t *testing.T) {
	f := newFixture(t)
	f.svc.BootTimeout = 30 * time.Millisecond

	// "noagent" in the name: the fake's guest agent never answers.
	h := f.create(t, f.ana, "noagent", "host-s")
	if h.Status != hosts.StatusFailed || !strings.Contains(h.Error, "guest agent") {
		t.Fatalf("docker host = %+v, want failed waiting for the guest agent", h)
	}
	if vms := f.userVMs(t); len(vms) != 0 {
		t.Fatalf("VMs left behind: %+v", vms)
	}
}

func TestNoDHCPAddress(t *testing.T) {
	f := newFixture(t)
	f.svc.BootTimeout = 30 * time.Millisecond

	// "nodhcp": the guest agent answers, but eth0 never gets an address.
	// Docker's 172.17.0.1 is there and must not be taken instead.
	h := f.create(t, f.ana, "nodhcp", "host-s")
	if h.Status != hosts.StatusFailed || !strings.Contains(h.Error, "DHCP") {
		t.Fatalf("docker host = %+v, want failed waiting for an address", h)
	}
	if vms := f.userVMs(t); len(vms) != 0 {
		t.Fatalf("VMs left behind: %+v", vms)
	}
}

func TestPowerActions(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	h := f.create(t, f.ana, "web", "host-s")

	steps := []struct {
		name   string
		action func(context.Context, auth.User, int64) (hosts.Host, error)
		want   hosts.Status
		vm     proxmox.PowerState
	}{
		{"stop", f.svc.Stop, hosts.StatusStopped, proxmox.Stopped},
		{"stop again (no-op)", f.svc.Stop, hosts.StatusStopped, proxmox.Stopped},
		{"start", f.svc.Start, hosts.StatusRunning, proxmox.Running},
		{"reboot", f.svc.Reboot, hosts.StatusRunning, proxmox.Running},
	}
	for _, step := range steps {
		got, err := step.action(ctx, f.ana, h.ID)
		if err != nil || got.Status != step.want {
			t.Fatalf("%s = %s, %v; want %s", step.name, got.Status, err, step.want)
		}
		if st, _ := f.px.Status(ctx, h.VMID); st.State != step.vm {
			t.Fatalf("%s: VM is %s, want %s", step.name, st.State, step.vm)
		}
	}
}

func TestDeleteRemovesVMAndHost(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	h := f.create(t, f.ana, "web", "host-s")

	got, err := f.svc.Delete(ctx, f.ana, h.ID)
	if err != nil || got.Status != hosts.StatusDeleting {
		t.Fatalf("Delete = %+v, %v; want deleting", got, err)
	}
	f.svc.Wait()
	if _, err := f.svc.Get(ctx, f.ana, h.ID); !errors.Is(err, hosts.ErrNotFound) {
		t.Fatalf("Get after delete: err = %v, want ErrNotFound", err)
	}
	if vms := f.userVMs(t); len(vms) != 0 {
		t.Fatalf("VMs left behind: %+v", vms)
	}
}

func TestBusyWhileProvisioningAndRecovery(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	clk := &clock{t: time.Now()}
	f.px.Now = clk.now
	f.px.TaskDelay = time.Hour // the clone never finishes on its own

	h, err := f.svc.Create(ctx, f.ana, hosts.CreateInput{Name: "web", PlanID: "host-s"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { got, _ := f.st.HostByID(ctx, h.ID); return got.VMID != 0 })
	if _, err := f.svc.Stop(ctx, f.ana, h.ID); !errors.Is(err, hosts.ErrBusy) {
		t.Fatalf("Stop while provisioning: err = %v, want ErrBusy", err)
	}
	if _, err := f.svc.Delete(ctx, f.ana, h.ID); !errors.Is(err, hosts.ErrBusy) {
		t.Fatalf("Delete while provisioning: err = %v, want ErrBusy", err)
	}

	// Oblak stops mid-provisioning; on the next start the Docker host is failed
	// but keeps its VM id, so a retry can clean up the half-built VM.
	f.svc.Close()
	f.px.TaskDelay = 0
	clk.advance(time.Hour) // the old clone task ends
	svc := newService(f.st, f.px)
	t.Cleanup(svc.Wait)
	if err := svc.RecoverInterrupted(ctx); err != nil {
		t.Fatal(err)
	}
	h, _ = svc.Get(ctx, f.ana, h.ID)
	if h.Status != hosts.StatusFailed || !strings.Contains(h.Error, "interrupted") || h.VMID == 0 {
		t.Fatalf("after restart = %+v, want failed with its VM id kept", h)
	}

	if _, err := svc.Start(ctx, f.ana, h.ID); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	h, _ = svc.Get(ctx, f.ana, h.ID)
	if h.Status != hosts.StatusRunning {
		t.Fatalf("after retry = %+v, want running", h)
	}
	if vms := f.userVMs(t); len(vms) != 1 || vms[0].ID != h.VMID {
		t.Fatalf("VMs = %+v, want only the new one", vms)
	}
}

func TestRecoverResumesDelete(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	h := f.create(t, f.ana, "web", "host-s")

	// As if Oblak stopped while deleting it.
	if err := f.st.UpdateHostStatus(ctx, h.ID, hosts.StatusDeleting, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RecoverInterrupted(ctx); err != nil {
		t.Fatal(err)
	}
	f.svc.Wait()
	if _, err := f.svc.Get(ctx, f.ana, h.ID); !errors.Is(err, hosts.ErrNotFound) {
		t.Fatalf("Get after resumed delete: err = %v, want ErrNotFound", err)
	}
	if vms := f.userVMs(t); len(vms) != 0 {
		t.Fatalf("VMs left behind: %+v", vms)
	}
}

func TestStatusSync(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	h := f.create(t, f.ana, "web", "host-s")

	f.px.Crash(h.VMID) // powered off from inside, say
	f.svc.SyncStatuses(ctx)
	if h, _ = f.svc.Get(ctx, f.ana, h.ID); h.Status != hosts.StatusStopped {
		t.Fatalf("after power-off = %s, want stopped", h.Status)
	}

	f.px.DeleteOutside(h.VMID) // deleted in the Proxmox UI
	f.svc.SyncStatuses(ctx)
	if h, _ = f.svc.Get(ctx, f.ana, h.ID); h.Status != hosts.StatusFailed || !strings.Contains(h.Error, "no longer exists") {
		t.Fatalf("after VM deleted = %+v, want failed", h)
	}
}

func TestOwnership(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	h := f.create(t, f.ana, "web", "host-s")

	if _, err := f.svc.Get(ctx, f.bojan, h.ID); !errors.Is(err, hosts.ErrNotFound) {
		t.Fatalf("bojan Get: err = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.Stop(ctx, f.bojan, h.ID); !errors.Is(err, hosts.ErrNotFound) {
		t.Fatalf("bojan Stop: err = %v, want ErrNotFound", err)
	}
	if list, _ := f.svc.List(ctx, f.bojan); len(list) != 0 {
		t.Fatalf("bojan List = %+v, want empty", list)
	}
	if _, err := f.svc.Get(ctx, f.admin, h.ID); err != nil {
		t.Fatalf("admin Get: %v", err)
	}
}

func TestCreateValidates(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.create(t, f.ana, "web", "host-s")

	for name, in := range map[string]hosts.CreateInput{
		"blank name":   {Name: "  ", PlanID: "host-s"},
		"long name":    {Name: strings.Repeat("x", 65), PlanID: "host-s"},
		"unknown plan": {Name: "db", PlanID: "mini"},
	} {
		var verr *hosts.ValidationError
		if _, err := f.svc.Create(ctx, f.ana, in); !errors.As(err, &verr) {
			t.Errorf("%s: err = %v, want ValidationError", name, err)
		}
	}
	if _, err := f.svc.Create(ctx, f.ana, hosts.CreateInput{Name: "web", PlanID: "host-s"}); !errors.Is(err, hosts.ErrNameTaken) {
		t.Fatalf("duplicate name: err = %v, want ErrNameTaken", err)
	}
	// Names are per User.
	if _, err := f.svc.Create(ctx, f.bojan, hosts.CreateInput{Name: "web", PlanID: "host-s"}); err != nil {
		t.Fatalf("bojan's web: %v", err)
	}
}

func TestTeardownUserRemovesAllVMs(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.create(t, f.ana, "web", "host-s")
	f.create(t, f.ana, "db", "host-m")
	f.create(t, f.bojan, "web", "host-s")

	if err := f.svc.TeardownUser(ctx, f.ana.ID); err != nil {
		t.Fatal(err)
	}
	f.svc.Wait()
	if vms := f.userVMs(t); len(vms) != 1 {
		t.Fatalf("VMs = %+v, want only bojan's", vms)
	}
}

func TestUsageCountsRunningHosts(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.create(t, f.ana, "web", "host-m")
	db := f.create(t, f.ana, "db", "host-s")
	if _, err := f.svc.Stop(ctx, f.ana, db.ID); err != nil {
		t.Fatal(err)
	}

	u, err := f.svc.UsageFor(ctx, f.ana)
	if err != nil {
		t.Fatal(err)
	}
	if u.Hosts != 2 || u.Running != 1 || u.MonthlyCostEURCents != 1200 {
		t.Fatalf("usage = %+v, want 2 hosts, 1 running, 12 €", u)
	}
}

// clock is a manual clock for the fake, safe to advance from the test while
// jobs read it.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for range 200 {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}
