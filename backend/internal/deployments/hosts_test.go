package deployments_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"oblak/internal/auth"
	"oblak/internal/deployments"
	"oblak/internal/hosts"
	"oblak/internal/projects"
	pxfake "oblak/internal/proxmox/fake"
	"oblak/internal/runtime"
	"oblak/internal/runtime/fake"
	"oblak/internal/runtime/routing"
	"oblak/internal/store"
)

// Deployments on Docker hosts (ADR-0008), wired as in main: the fake Proxmox,
// the real hosts service, and the router with a fake runtime per Docker host.

type hostFixture struct {
	svc     *deployments.Service
	hostSvc *hosts.Service
	st      *store.Store
	ana     auth.User
	bojan   auth.User
	project projects.Project
}

func newHostFixture(t *testing.T) hostFixture {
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

	px := pxfake.New()
	px.TaskDelay, px.BootDelay = 0, 0
	hostSvc := hosts.NewService(st, px, hosts.Settings{Template: pxfake.TemplateDocker, Pool: "oblak", Bridge: "vmbr0"})
	hostSvc.PollInterval = time.Millisecond
	t.Cleanup(hostSvc.Wait)

	router := routing.New(fake.New(), st, func(hosts.Host) (runtime.Runtime, error) {
		rt := fake.New()
		rt.DeployDelay = 0
		return rt, nil
	})
	svc := deployments.NewService(st, st, router, hostSvc)
	svc.HostPollInterval = time.Millisecond
	t.Cleanup(svc.Wait)

	project, err := projects.NewService(st, svc).Create(ctx, ana, "Trgovina")
	if err != nil {
		t.Fatal(err)
	}
	return hostFixture{svc: svc, hostSvc: hostSvc, st: st, ana: ana, bojan: bojan, project: project}
}

func imageInput(name string) deployments.CreateInput {
	return deployments.CreateInput{
		Name:   name,
		Source: deployments.Source{Type: runtime.SourceImage, Image: "nginx:alpine", ContainerPort: 80},
	}
}

// host creates a running Docker host for owner.
func (f hostFixture) host(t *testing.T, owner auth.User, name string) hosts.Host {
	t.Helper()
	h, err := f.hostSvc.Create(context.Background(), owner, hosts.CreateInput{Name: name, PlanID: "host-s"})
	if err != nil {
		t.Fatal(err)
	}
	f.hostSvc.Wait()
	return h
}

// deploy creates a Deployment and waits for its deploy job.
func (f hostFixture) deploy(t *testing.T, in deployments.CreateInput) deployments.Deployment {
	t.Helper()
	ctx := context.Background()
	d, err := f.svc.Create(ctx, f.ana, f.project.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.Wait()
	f.hostSvc.Wait()
	d, err = f.svc.Get(ctx, f.ana, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDeployOnANewHost(t *testing.T) {
	ctx := context.Background()
	f := newHostFixture(t)

	in := imageInput("web")
	in.NewHost = &hosts.CreateInput{Name: "produkcija", PlanID: "host-m"}
	d := f.deploy(t, in)

	if d.Status != deployments.StatusRunning || d.HostID == 0 || d.PlanID != "" {
		t.Fatalf("deployment = %+v, want running on a Docker host without a plan of its own", d)
	}
	h, err := f.hostSvc.Get(ctx, f.ana, d.HostID)
	if err != nil || h.Name != "produkcija" || h.Status != hosts.StatusRunning {
		t.Fatalf("its docker host = %+v, %v", h, err)
	}
	list, err := f.svc.ListOnHost(ctx, f.ana, h.ID)
	if err != nil || len(list) != 1 || list[0].ID != d.ID {
		t.Fatalf("ListOnHost = %+v, %v", list, err)
	}
}

func TestDeployOnAnExistingHost(t *testing.T) {
	f := newHostFixture(t)
	h := f.host(t, f.ana, "produkcija")

	in := imageInput("web")
	in.HostID = h.ID
	if d := f.deploy(t, in); d.Status != deployments.StatusRunning || d.HostID != h.ID {
		t.Fatalf("deployment = %+v, want running on host %d", d, h.ID)
	}
}

func TestDeployFailsWithItsHost(t *testing.T) {
	f := newHostFixture(t)

	in := imageInput("web")
	in.NewHost = &hosts.CreateInput{Name: "fail-demo", PlanID: "host-s"} // the fake's clone fails
	d := f.deploy(t, in)
	if d.Status != deployments.StatusFailed || !strings.Contains(d.Error, "could not be prepared") {
		t.Fatalf("deployment = %+v, want failed because of its host", d)
	}
}

func TestBadHostChoicesAreRejected(t *testing.T) {
	ctx := context.Background()
	f := newHostFixture(t)
	bojans := f.host(t, f.bojan, "bojanov")
	stopped := f.host(t, f.ana, "ustavljen")
	if _, err := f.hostSvc.Stop(ctx, f.ana, stopped.ID); err != nil {
		t.Fatal(err)
	}

	cases := map[string]func(*deployments.CreateInput){
		"unknown host":   func(in *deployments.CreateInput) { in.HostID = 999 },
		"someone else's": func(in *deployments.CreateInput) { in.HostID = bojans.ID },
		"stopped host":   func(in *deployments.CreateInput) { in.HostID = stopped.ID },
		"both": func(in *deployments.CreateInput) {
			in.HostID = stopped.ID
			in.NewHost = &hosts.CreateInput{Name: "x", PlanID: "host-s"}
		},
		"bad new host plan": func(in *deployments.CreateInput) { in.NewHost = &hosts.CreateInput{Name: "x", PlanID: "mini"} },
		"new host name used": func(in *deployments.CreateInput) {
			in.NewHost = &hosts.CreateInput{Name: "ustavljen", PlanID: "host-s"}
		},
	}
	for name, change := range cases {
		in := imageInput("web")
		change(&in)
		var verr *deployments.ValidationError
		if _, err := f.svc.Create(ctx, f.ana, f.project.ID, in); !errors.As(err, &verr) {
			t.Errorf("%s: err = %v, want ValidationError", name, err)
		}
	}
}

func TestNameTakenDoesNotCreateAHost(t *testing.T) {
	ctx := context.Background()
	f := newHostFixture(t)
	h := f.host(t, f.ana, "produkcija")
	in := imageInput("web")
	in.HostID = h.ID
	f.deploy(t, in)

	again := imageInput("web")
	again.NewHost = &hosts.CreateInput{Name: "nov", PlanID: "host-s"}
	if _, err := f.svc.Create(ctx, f.ana, f.project.ID, again); !errors.Is(err, deployments.ErrNameTaken) {
		t.Fatalf("err = %v, want ErrNameTaken", err)
	}
	if list, _ := f.hostSvc.List(ctx, f.ana); len(list) != 1 {
		t.Fatalf("docker hosts = %d, want only the first one", len(list))
	}
}

func TestStoppedHostFailsItsDeploymentsUntilRestarted(t *testing.T) {
	ctx := context.Background()
	f := newHostFixture(t)
	h := f.host(t, f.ana, "produkcija")
	in := imageInput("web")
	in.HostID = h.ID
	d := f.deploy(t, in)

	if _, err := f.hostSvc.Stop(ctx, f.ana, h.ID); err != nil {
		t.Fatal(err)
	}
	f.svc.SyncStatuses(ctx)
	d, _ = f.svc.Get(ctx, f.ana, d.ID)
	if d.Status != deployments.StatusFailed || !strings.Contains(d.Error, "docker host is not running") {
		t.Fatalf("after its host stopped: %+v, want failed", d)
	}
	if logs, err := f.svc.Logs(ctx, f.ana, d.ID, 10); err != nil || logs != "" {
		t.Fatalf("logs while the host is down = %q, %v; want empty", logs, err)
	}

	if _, err := f.hostSvc.Start(ctx, f.ana, h.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Start(ctx, f.ana, d.ID); err != nil {
		t.Fatal(err)
	}
	f.svc.Wait()
	if d, _ = f.svc.Get(ctx, f.ana, d.ID); d.Status != deployments.StatusRunning {
		t.Fatalf("after starting host and deployment: %s, want running", d.Status)
	}
}

func TestHostWithDeploymentsCannotBeDeleted(t *testing.T) {
	ctx := context.Background()
	f := newHostFixture(t)
	h := f.host(t, f.ana, "produkcija")
	in := imageInput("web")
	in.HostID = h.ID
	d := f.deploy(t, in)

	if _, err := f.hostSvc.Delete(ctx, f.ana, h.ID); !errors.Is(err, hosts.ErrHasDeployments) {
		t.Fatalf("delete host with a deployment: err = %v, want ErrHasDeployments", err)
	}
	if err := f.svc.Delete(ctx, f.ana, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.hostSvc.Delete(ctx, f.ana, h.ID); err != nil {
		t.Fatalf("delete empty host: %v", err)
	}
}

func TestDeleteDeploymentOnStoppedHost(t *testing.T) {
	ctx := context.Background()
	f := newHostFixture(t)
	h := f.host(t, f.ana, "produkcija")
	in := imageInput("web")
	in.HostID = h.ID
	d := f.deploy(t, in)
	if _, err := f.hostSvc.Stop(ctx, f.ana, h.ID); err != nil {
		t.Fatal(err)
	}

	if err := f.svc.Delete(ctx, f.ana, d.ID); err != nil {
		t.Fatalf("delete while the host is stopped: %v", err)
	}
	if _, err := f.svc.Get(ctx, f.ana, d.ID); !errors.Is(err, deployments.ErrNotFound) {
		t.Fatalf("Get after delete: err = %v, want ErrNotFound", err)
	}
}

func TestHostDeploymentsCostNothingExtra(t *testing.T) {
	ctx := context.Background()
	f := newHostFixture(t)
	in := imageInput("web")
	in.NewHost = &hosts.CreateInput{Name: "produkcija", PlanID: "host-m"}
	f.deploy(t, in)

	u, err := f.svc.UsageFor(ctx, f.ana)
	if err != nil {
		t.Fatal(err)
	}
	// The host's Plan is counted by the hosts service; the Deployment adds nothing.
	if u.Running != 1 || u.MonthlyCostEURCents != 0 {
		t.Fatalf("usage = %+v, want 1 running and no cost of its own", u)
	}
}

func TestOthersCannotListAHostsDeployments(t *testing.T) {
	f := newHostFixture(t)
	h := f.host(t, f.ana, "produkcija")
	if _, err := f.svc.ListOnHost(context.Background(), f.bojan, h.ID); !errors.Is(err, hosts.ErrNotFound) {
		t.Fatalf("bojan ListOnHost: err = %v, want hosts.ErrNotFound", err)
	}
}
