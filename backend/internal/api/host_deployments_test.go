package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// waitForDeploymentStatus polls the Deployment until it reaches want.
func waitForDeploymentStatus(t *testing.T, c *http.Client, url, want string) deploymentJSON {
	t.Helper()
	var d deploymentJSON
	for range 200 {
		if code := do(t, c, "GET", url, nil, &d); code != 200 {
			t.Fatalf("get deployment = %d", code)
		}
		if string(d.Status) == want {
			return d
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("status = %q, want %q", d.Status, want)
	return d
}

func TestDeploymentOnNewHost(t *testing.T) {
	srv := newTestServer(t)
	ana := registeredClient(t, srv, "ana@example.com")
	bojan := registeredClient(t, srv, "bojan@example.com")

	var p projectJSON
	do(t, ana, "POST", srv.URL+"/api/projects", map[string]string{"name": "Trgovina"}, &p)

	var d deploymentJSON
	code := do(t, ana, "POST", fmt.Sprintf("%s/api/projects/%d/deployments", srv.URL, p.ID), map[string]any{
		"name":    "web",
		"source":  map[string]any{"type": "image", "image": "nginx:alpine", "containerPort": 80},
		"newHost": map[string]string{"name": "produkcija", "planId": "host-s"},
	}, &d)
	if code != 201 || d.HostID == nil || d.PlanID != "" {
		t.Fatalf("create = %d %+v, want 201 on a new docker host without a plan", code, d)
	}
	d = waitForDeploymentStatus(t, ana, fmt.Sprintf("%s/api/deployments/%d", srv.URL, d.ID), "running")

	hostURL := fmt.Sprintf("%s/api/hosts/%d", srv.URL, *d.HostID)
	var onHost []deploymentJSON
	if code := do(t, ana, "GET", hostURL+"/deployments", nil, &onHost); code != 200 || len(onHost) != 1 || onHost[0].ID != d.ID {
		t.Fatalf("host deployments = %d %+v", code, onHost)
	}
	if code := do(t, bojan, "GET", hostURL+"/deployments", nil, nil); code != 404 {
		t.Fatalf("bojan host deployments = %d, want 404", code)
	}

	// The host can't go while the deployment runs on it.
	if code := do(t, ana, "DELETE", hostURL, nil, nil); code != 409 {
		t.Fatalf("delete host with a deployment = %d, want 409", code)
	}

	// A second deployment on the same, now existing, host.
	var second deploymentJSON
	code = do(t, ana, "POST", fmt.Sprintf("%s/api/projects/%d/deployments", srv.URL, p.ID), map[string]any{
		"name":   "api",
		"source": map[string]any{"type": "image", "image": "nginx:alpine", "containerPort": 80},
		"hostId": *d.HostID,
	}, &second)
	if code != 201 || second.HostID == nil || *second.HostID != *d.HostID {
		t.Fatalf("create on existing host = %d %+v", code, second)
	}
	waitForDeploymentStatus(t, ana, fmt.Sprintf("%s/api/deployments/%d", srv.URL, second.ID), "running")

	// Bojan can't put a deployment on Ana's host.
	var bp projectJSON
	do(t, bojan, "POST", srv.URL+"/api/projects", map[string]string{"name": "Blog"}, &bp)
	code = do(t, bojan, "POST", fmt.Sprintf("%s/api/projects/%d/deployments", srv.URL, bp.ID), map[string]any{
		"name":   "web",
		"source": map[string]any{"type": "image", "image": "nginx:alpine", "containerPort": 80},
		"hostId": *d.HostID,
	}, nil)
	if code != 400 {
		t.Fatalf("bojan on ana's host = %d, want 400", code)
	}

	// Deleting the account removes deployments and hosts alike.
	if code := do(t, ana, "DELETE", srv.URL+"/api/users/me", map[string]string{"password": "geslo1234"}, nil); code != 204 {
		t.Fatalf("delete account = %d, want 204", code)
	}
}

func TestLocalDeploymentsStillWork(t *testing.T) {
	srv := newTestServer(t)
	ana := registeredClient(t, srv, "ana@example.com")
	var p projectJSON
	do(t, ana, "POST", srv.URL+"/api/projects", map[string]string{"name": "Trgovina"}, &p)

	var d deploymentJSON
	code := do(t, ana, "POST", fmt.Sprintf("%s/api/projects/%d/deployments", srv.URL, p.ID), map[string]any{
		"name":   "web",
		"planId": "mini",
		"source": map[string]any{"type": "image", "image": "nginx:alpine", "containerPort": 80},
	}, &d)
	if code != 201 || d.HostID != nil || d.PlanID != "mini" {
		t.Fatalf("local create = %d %+v", code, d)
	}
	waitForDeploymentStatus(t, ana, fmt.Sprintf("%s/api/deployments/%d", srv.URL, d.ID), "running")
}
