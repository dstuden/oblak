package api

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPlans(t *testing.T) {
	srv := newTestServer(t)
	c := registeredClient(t, srv, "ana@example.com")
	var plans []planJSON
	if code := do(t, c, "GET", srv.URL+"/api/plans", nil, &plans); code != 200 || len(plans) != 3 || plans[0].ID != "mini" {
		t.Fatalf("plans = %d %+v", code, plans)
	}
}

// waitForStatus polls the Deployment until it reaches want, like the UI does.
func waitForStatus(t *testing.T, c *http.Client, url, want string) deploymentJSON {
	t.Helper()
	var d deploymentJSON
	for i := 0; i < 50; i++ {
		if code := do(t, c, "GET", url, nil, &d); code != 200 {
			t.Fatalf("get deployment = %d", code)
		}
		if string(d.Status) == want {
			return d
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("status = %q, want %q", d.Status, want)
	return d
}

func TestDeploymentLifecycle(t *testing.T) {
	srv := newTestServer(t)
	ana := registeredClient(t, srv, "ana@example.com")
	bojan := registeredClient(t, srv, "bojan@example.com")

	var p projectJSON
	do(t, ana, "POST", srv.URL+"/api/projects", map[string]string{"name": "Blog"}, &p)
	projectURL := fmt.Sprintf("%s/api/projects/%d", srv.URL, p.ID)

	body := map[string]any{
		"name":   "web",
		"planId": "mini",
		"source": map[string]any{"type": "image", "image": "nginx:latest", "containerPort": 80, "env": map[string]string{"A": "1"}},
	}
	var d deploymentJSON
	if code := do(t, ana, "POST", projectURL+"/deployments", body, &d); code != 201 {
		t.Fatalf("create = %d", code)
	}
	if d.Status != "pending" || d.HostPort == nil || *d.HostPort != 20000 {
		t.Fatalf("created = %+v", d)
	}
	if code := do(t, bojan, "POST", projectURL+"/deployments", body, nil); code != 404 {
		t.Fatalf("bojan create in ana's project = %d, want 404", code)
	}
	body["planId"] = "gold"
	if code := do(t, ana, "POST", projectURL+"/deployments", body, nil); code != 400 {
		t.Fatalf("unknown plan = %d, want 400", code)
	}

	url := fmt.Sprintf("%s/api/deployments/%d", srv.URL, d.ID)
	d = waitForStatus(t, ana, url, "running")
	if code := do(t, bojan, "GET", url, nil, nil); code != 404 {
		t.Fatalf("bojan get = %d, want 404", code)
	}

	// The project detail includes its deployments.
	var detail struct {
		projectJSON
		Deployments []deploymentJSON `json:"deployments"`
	}
	if code := do(t, ana, "GET", projectURL, nil, &detail); code != 200 || len(detail.Deployments) != 1 {
		t.Fatalf("project detail = %d %+v", code, detail)
	}

	for _, step := range []struct{ action, want string }{
		{"stop", "stopped"}, {"start", "running"}, {"restart", "running"},
	} {
		if code := do(t, ana, "POST", url+"/"+step.action, nil, &d); code != 200 || string(d.Status) != step.want {
			t.Fatalf("%s = %d %q, want %q", step.action, code, d.Status, step.want)
		}
	}

	res, err := ana.Get(url + "/logs?tail=2")
	if err != nil {
		t.Fatal(err)
	}
	logs, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || strings.Count(string(logs), "\n") != 1 {
		t.Fatalf("logs = %d %q, want 2 lines", res.StatusCode, logs)
	}
	if code := do(t, ana, "GET", url+"/logs?tail=0", nil, nil); code != 400 {
		t.Fatalf("tail=0 = %d, want 400", code)
	}

	if code := do(t, ana, "DELETE", url, nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code := do(t, ana, "GET", url, nil, nil); code != 404 {
		t.Fatalf("get after delete = %d, want 404", code)
	}
}

func TestPlansArePublic(t *testing.T) {
	srv := newTestServer(t)
	var plans []planJSON
	if code := do(t, newClient(t), "GET", srv.URL+"/api/plans", nil, &plans); code != 200 || len(plans) != 3 {
		t.Fatalf("anonymous plans = %d %+v", code, plans)
	}
}
