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
	"oblak/internal/projects"
	"oblak/internal/runtime"
	"oblak/internal/runtime/fake"
	"oblak/internal/store"
)

type fixture struct {
	svc      *deployments.Service
	projects *projects.Service
	rt       *fake.Runtime
	st       *store.Store
	ana      auth.User
	bojan    auth.User
	project  projects.Project // owned by ana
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

	rt := fake.New()
	rt.DeployDelay = 0
	svc := deployments.NewService(st, st, rt, nil)
	t.Cleanup(svc.Wait)
	projSvc := projects.NewService(st, svc)
	project, err := projSvc.Create(ctx, ana, "Blog")
	if err != nil {
		t.Fatal(err)
	}
	return fixture{svc: svc, projects: projSvc, rt: rt, st: st, ana: ana, bojan: bojan, project: project}
}

func nginx(name string) deployments.CreateInput {
	return deployments.CreateInput{
		Name:   name,
		PlanID: "mini",
		Source: deployments.Source{
			Type:          runtime.SourceImage,
			Image:         "nginx:latest",
			ContainerPort: 80,
			Env:           map[string]string{"GREETING": "zivjo"},
		},
	}
}

// create makes a Deployment and waits for the background deploy to finish.
func (f fixture) create(t *testing.T, in deployments.CreateInput) deployments.Deployment {
	t.Helper()
	d, err := f.svc.Create(context.Background(), f.ana, f.project.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != deployments.StatusPending {
		t.Fatalf("Create returned status %q, want pending", d.Status)
	}
	f.svc.Wait()
	return f.get(t, d.ID)
}

func (f fixture) get(t *testing.T, id int64) deployments.Deployment {
	t.Helper()
	d, err := f.svc.Get(context.Background(), f.ana, id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestCreateDeploysInBackground(t *testing.T) {
	f := newFixture(t)

	d := f.create(t, nginx("web"))
	if d.Status != deployments.StatusRunning || d.Error != "" {
		t.Fatalf("status = %q (%q), want running", d.Status, d.Error)
	}
	if d.HostPort != deployments.FirstHostPort {
		t.Errorf("host port = %d, want %d", d.HostPort, deployments.FirstHostPort)
	}
	if d.Source.Env["GREETING"] != "zivjo" {
		t.Errorf("env not stored: %+v", d.Source.Env)
	}

	second := f.create(t, nginx("web-2"))
	if second.HostPort != deployments.FirstHostPort+1 {
		t.Errorf("second host port = %d, want %d", second.HostPort, deployments.FirstHostPort+1)
	}

	logs, err := f.svc.Logs(context.Background(), f.ana, d.ID, 200)
	if err != nil || !strings.Contains(logs, "started") {
		t.Errorf("logs = %q, %v", logs, err)
	}
}

func TestFailedDeployRecordsError(t *testing.T) {
	f := newFixture(t)
	in := nginx("broken")
	in.Source.Image = "will-fail:1"

	d := f.create(t, in)
	if d.Status != deployments.StatusFailed || !strings.Contains(d.Error, "pull access denied") {
		t.Fatalf("status = %q, error = %q; want failed with pull error", d.Status, d.Error)
	}
}

func TestComposeDeploymentHasNoHostPort(t *testing.T) {
	f := newFixture(t)
	d := f.create(t, deployments.CreateInput{
		Name:   "stack",
		PlanID: "standard",
		Source: deployments.Source{Type: runtime.SourceCompose, ComposeYAML: "services:\n  web:\n    image: nginx\n"},
	})
	if d.Status != deployments.StatusRunning || d.HostPort != 0 {
		t.Fatalf("got status %q, host port %d", d.Status, d.HostPort)
	}
}

func TestCreateValidation(t *testing.T) {
	f := newFixture(t)
	cases := map[string]func(*deployments.CreateInput){
		"blank name":     func(in *deployments.CreateInput) { in.Name = " " },
		"unknown plan":   func(in *deployments.CreateInput) { in.PlanID = "gold" },
		"no image":       func(in *deployments.CreateInput) { in.Source.Image = "" },
		"space in image": func(in *deployments.CreateInput) { in.Source.Image = "nginx latest" },
		"port zero":      func(in *deployments.CreateInput) { in.Source.ContainerPort = 0 },
		"port too big":   func(in *deployments.CreateInput) { in.Source.ContainerPort = 70000 },
		"bad env key":    func(in *deployments.CreateInput) { in.Source.Env = map[string]string{"1BAD": "x"} },
		"bad type":       func(in *deployments.CreateInput) { in.Source.Type = "vm" },
		"empty compose": func(in *deployments.CreateInput) {
			in.Source = deployments.Source{Type: runtime.SourceCompose, ComposeYAML: "  "}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			in := nginx("web")
			mutate(&in)
			_, err := f.svc.Create(context.Background(), f.ana, f.project.ID, in)
			var verr *deployments.ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("err = %v, want ValidationError", err)
			}
		})
	}

	f.create(t, nginx("web"))
	if _, err := f.svc.Create(context.Background(), f.ana, f.project.ID, nginx("web")); !errors.Is(err, deployments.ErrNameTaken) {
		t.Fatalf("duplicate name: err = %v, want ErrNameTaken", err)
	}
}

func TestOtherUsersCannotSeeOrTouch(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	d := f.create(t, nginx("web"))

	if _, err := f.svc.Create(ctx, f.bojan, f.project.ID, nginx("evil")); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("create in other's project: err = %v", err)
	}
	if _, err := f.svc.List(ctx, f.bojan, f.project.ID); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("list other's project: err = %v", err)
	}
	if _, err := f.svc.Get(ctx, f.bojan, d.ID); !errors.Is(err, deployments.ErrNotFound) {
		t.Errorf("get: err = %v", err)
	}
	if _, err := f.svc.Stop(ctx, f.bojan, d.ID); !errors.Is(err, deployments.ErrNotFound) {
		t.Errorf("stop: err = %v", err)
	}
	if err := f.svc.Delete(ctx, f.bojan, d.ID); !errors.Is(err, deployments.ErrNotFound) {
		t.Errorf("delete: err = %v", err)
	}
	if _, err := f.svc.Logs(ctx, f.bojan, d.ID, 10); !errors.Is(err, deployments.ErrNotFound) {
		t.Errorf("logs: err = %v", err)
	}

	admin := auth.User{ID: 999, IsAdmin: true}
	if _, err := f.svc.Get(ctx, admin, d.ID); err != nil {
		t.Errorf("admin get: err = %v", err)
	}
}

func TestStopStartRestart(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	d := f.create(t, nginx("web"))

	d, err := f.svc.Stop(ctx, f.ana, d.ID)
	if err != nil || d.Status != deployments.StatusStopped {
		t.Fatalf("stop = %q, %v", d.Status, err)
	}
	// A deliberate stop is not a failure, even after a status sync.
	f.svc.SyncStatuses(ctx)
	if got := f.get(t, d.ID); got.Status != deployments.StatusStopped {
		t.Fatalf("after sync = %q, want stopped", got.Status)
	}

	d, err = f.svc.Start(ctx, f.ana, d.ID)
	if err != nil || d.Status != deployments.StatusRunning {
		t.Fatalf("start = %q, %v", d.Status, err)
	}
	d, err = f.svc.Restart(ctx, f.ana, d.ID)
	if err != nil || d.Status != deployments.StatusRunning {
		t.Fatalf("restart = %q, %v", d.Status, err)
	}
	if state, _ := f.rt.State(ctx, d.ID); state != runtime.StateRunning {
		t.Fatalf("runtime state = %q, want running", state)
	}
}

func TestSyncDetectsCrashAndStartRedeploys(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	d := f.create(t, nginx("web"))

	f.rt.Crash(d.ID)
	f.svc.SyncStatuses(ctx)
	d = f.get(t, d.ID)
	if d.Status != deployments.StatusFailed || !strings.Contains(d.Error, "unexpectedly") {
		t.Fatalf("after crash = %q (%q), want failed", d.Status, d.Error)
	}

	d, err := f.svc.Start(ctx, f.ana, d.ID)
	if err != nil || d.Status != deployments.StatusPending {
		t.Fatalf("start failed deployment = %q, %v; want pending (redeploy)", d.Status, err)
	}
	f.svc.Wait()
	if d = f.get(t, d.ID); d.Status != deployments.StatusRunning {
		t.Fatalf("after redeploy = %q, want running", d.Status)
	}
}

func TestActionsDuringDeployAreBusy(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.rt.DeployDelay = 300 * time.Millisecond

	d, err := f.svc.Create(ctx, f.ana, f.project.ID, nginx("web"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Stop(ctx, f.ana, d.ID); !errors.Is(err, deployments.ErrBusy) {
		t.Errorf("stop while deploying: err = %v, want ErrBusy", err)
	}
	if err := f.svc.Delete(ctx, f.ana, d.ID); !errors.Is(err, deployments.ErrBusy) {
		t.Errorf("delete while deploying: err = %v, want ErrBusy", err)
	}
	if err := f.projects.Delete(ctx, f.ana, f.project.ID); !errors.Is(err, deployments.ErrBusy) {
		t.Errorf("delete project while deploying: err = %v, want ErrBusy", err)
	}

	f.svc.Wait()
	if _, err := f.svc.Stop(ctx, f.ana, d.ID); err != nil {
		t.Errorf("stop after deploy: err = %v", err)
	}
}

func TestDeleteFreesHostPortAndRuntime(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	d := f.create(t, nginx("web"))

	if err := f.svc.Delete(ctx, f.ana, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(ctx, f.ana, d.ID); !errors.Is(err, deployments.ErrNotFound) {
		t.Fatalf("get after delete: err = %v", err)
	}
	if state, _ := f.rt.State(ctx, d.ID); state != runtime.StateMissing {
		t.Fatalf("runtime state after delete = %q, want missing", state)
	}
	if again := f.create(t, nginx("web")); again.HostPort != d.HostPort {
		t.Fatalf("host port not reused: got %d, want %d", again.HostPort, d.HostPort)
	}
}

func TestDeleteProjectTearsDownDeployments(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a := f.create(t, nginx("web"))
	b := f.create(t, nginx("api"))

	if err := f.projects.Delete(ctx, f.ana, f.project.ID); err != nil {
		t.Fatal(err)
	}
	for _, d := range []deployments.Deployment{a, b} {
		if state, _ := f.rt.State(ctx, d.ID); state != runtime.StateMissing {
			t.Errorf("deployment %d still in runtime: %q", d.ID, state)
		}
		if _, err := f.st.DeploymentByID(ctx, d.ID); !errors.Is(err, deployments.ErrNotFound) {
			t.Errorf("deployment %d still in database: %v", d.ID, err)
		}
	}
}

func TestRecoverInterrupted(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// Simulate a Deployment left pending by a crash of Oblak itself.
	d, err := f.st.CreateDeployment(ctx, deployments.Deployment{
		ProjectID: f.project.ID, Name: "orphan", PlanID: "mini", Status: deployments.StatusPending,
		Source:    deployments.Source{Type: runtime.SourceImage, Image: "nginx", ContainerPort: 80},
		CreatedAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := f.svc.RecoverInterrupted(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t, d.ID); got.Status != deployments.StatusFailed || got.Error == "" {
		t.Fatalf("after recover = %q (%q), want failed with reason", got.Status, got.Error)
	}
}

func TestCloseCancelsDeployAndRestartRecovers(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.rt.DeployDelay = time.Hour

	d, err := f.svc.Create(ctx, f.ana, f.project.ID, nginx("web"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { f.svc.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not cancel the in-flight deploy")
	}
	if got, _ := f.st.DeploymentByID(ctx, d.ID); got.Status != deployments.StatusPending {
		t.Fatalf("after Close = %q, want still pending", got.Status)
	}

	// "Next start": a fresh service over the same database.
	next := deployments.NewService(f.st, f.st, f.rt, nil)
	if err := next.RecoverInterrupted(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.st.DeploymentByID(ctx, d.ID); got.Status != deployments.StatusFailed {
		t.Fatalf("after recover = %q, want failed", got.Status)
	}
}

func TestUsageCountsOnlyRunningInCost(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	web := nginx("web") // mini, 5 €
	f.create(t, web)
	api := nginx("api")
	api.PlanID = "pro" // 20 €
	f.create(t, api)
	stopped := nginx("stopped")
	stopped.PlanID = "standard" // 10 €, but stopped: not counted
	d := f.create(t, stopped)
	if _, err := f.svc.Stop(ctx, f.ana, d.ID); err != nil {
		t.Fatal(err)
	}
	broken := nginx("broken")
	broken.Source.Image = "fail/me" // failed: not counted
	f.create(t, broken)

	u, err := f.svc.UsageFor(ctx, f.ana)
	if err != nil {
		t.Fatal(err)
	}
	want := deployments.Usage{Deployments: 4, Running: 2, MonthlyCostEURCents: 2500}
	if u != want {
		t.Fatalf("usage = %+v, want %+v", u, want)
	}

	if u, _ := f.svc.UsageFor(ctx, f.bojan); u != (deployments.Usage{}) {
		t.Fatalf("bojan's usage = %+v, want zero", u)
	}
}

func TestDeleteUserTearsDownEverything(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	d := f.create(t, nginx("web"))

	authSvc := auth.NewService(f.st, f.projects)
	if err := authSvc.DeleteUser(ctx, f.ana, "geslo1234"); err != nil {
		t.Fatal(err)
	}
	if state, _ := f.rt.State(ctx, d.ID); state != runtime.StateMissing {
		t.Errorf("container still in runtime: %q", state)
	}
	if _, err := f.st.DeploymentByID(ctx, d.ID); !errors.Is(err, deployments.ErrNotFound) {
		t.Errorf("deployment still in database: %v", err)
	}
}
