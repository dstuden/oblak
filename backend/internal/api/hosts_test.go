package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// waitForHostStatus polls the Docker host until it reaches want, like the UI does.
func waitForHostStatus(t *testing.T, c *http.Client, url, want string) hostJSON {
	t.Helper()
	var h hostJSON
	for range 100 {
		if code := do(t, c, "GET", url, nil, &h); code != 200 {
			t.Fatalf("get docker host = %d", code)
		}
		if string(h.Status) == want {
			return h
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("status = %q, want %q", h.Status, want)
	return h
}

func TestHostPlansArePublic(t *testing.T) {
	srv := newTestServer(t)
	var plans []hostPlanJSON
	if code := do(t, newClient(t), "GET", srv.URL+"/api/host-plans", nil, &plans); code != 200 || len(plans) != 3 || plans[0].ID != "host-s" {
		t.Fatalf("host plans = %d %+v", code, plans)
	}
}

func TestHostLifecycle(t *testing.T) {
	srv := newTestServer(t)
	ana := registeredClient(t, srv, "ana@example.com")
	bojan := registeredClient(t, srv, "bojan@example.com")

	if code := do(t, newClient(t), "GET", srv.URL+"/api/hosts", nil, nil); code != 401 {
		t.Fatalf("anonymous list = %d, want 401", code)
	}

	var h hostJSON
	if code := do(t, ana, "POST", srv.URL+"/api/hosts", map[string]string{"name": "web", "planId": "host-m"}, &h); code != 201 {
		t.Fatalf("create = %d", code)
	}
	if h.Status != "provisioning" || h.IP != "" {
		t.Fatalf("created = %+v, want provisioning without an IP", h)
	}
	for name, body := range map[string]map[string]string{
		"duplicate":    {"name": "web", "planId": "host-s"},
		"blank name":   {"name": "", "planId": "host-s"},
		"unknown plan": {"name": "db", "planId": "mini"},
	} {
		want := 400
		if name == "duplicate" {
			want = 409
		}
		if code := do(t, ana, "POST", srv.URL+"/api/hosts", body, nil); code != want {
			t.Fatalf("%s = %d, want %d", name, code, want)
		}
	}

	url := fmt.Sprintf("%s/api/hosts/%d", srv.URL, h.ID)
	h = waitForHostStatus(t, ana, url, "running")
	if h.IP == "" {
		t.Fatalf("running docker host has no IP: %+v", h)
	}

	// Never leaks the agent token or the Proxmox VM id.
	var raw map[string]any
	do(t, ana, "GET", url, nil, &raw)
	for _, key := range []string{"agentToken", "vmid", "VMID"} {
		if _, ok := raw[key]; ok {
			t.Fatalf("response has %q: %v", key, raw)
		}
	}

	if code := do(t, bojan, "GET", url, nil, nil); code != 404 {
		t.Fatalf("bojan get = %d, want 404", code)
	}
	if code := do(t, bojan, "POST", url+"/stop", nil, nil); code != 404 {
		t.Fatalf("bojan stop = %d, want 404", code)
	}
	var list []hostJSON
	if code := do(t, ana, "GET", srv.URL+"/api/hosts", nil, &list); code != 200 || len(list) != 1 {
		t.Fatalf("ana list = %d %+v", code, list)
	}

	for _, step := range []struct{ action, want string }{
		{"stop", "stopped"}, {"start", "running"}, {"reboot", "running"},
	} {
		if code := do(t, ana, "POST", url+"/"+step.action, nil, &h); code != 200 || string(h.Status) != step.want {
			t.Fatalf("%s = %d %q, want %q", step.action, code, h.Status, step.want)
		}
	}

	if code := do(t, ana, "DELETE", url, nil, &h); code != 202 || h.Status != "deleting" {
		t.Fatalf("delete = %d %+v, want 202 deleting", code, h)
	}
	for range 100 {
		if code := do(t, ana, "GET", url, nil, nil); code == 404 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("docker host still exists after delete")
}

func TestFailedHostShowsError(t *testing.T) {
	srv := newTestServer(t)
	ana := registeredClient(t, srv, "ana@example.com")

	// "fail" in the name makes the fake Proxmox fail the clone.
	var h hostJSON
	if code := do(t, ana, "POST", srv.URL+"/api/hosts", map[string]string{"name": "fail-demo", "planId": "host-s"}, &h); code != 201 {
		t.Fatalf("create = %d", code)
	}
	h = waitForHostStatus(t, ana, fmt.Sprintf("%s/api/hosts/%d", srv.URL, h.ID), "failed")
	if h.Error == "" {
		t.Fatalf("failed docker host has no error: %+v", h)
	}
}

func TestProfileCountsHosts(t *testing.T) {
	srv := newTestServer(t)
	ana := registeredClient(t, srv, "ana@example.com")

	var h hostJSON
	do(t, ana, "POST", srv.URL+"/api/hosts", map[string]string{"name": "web", "planId": "host-m"}, &h)
	waitForHostStatus(t, ana, fmt.Sprintf("%s/api/hosts/%d", srv.URL, h.ID), "running")

	var profile struct {
		Usage usageJSON `json:"usage"`
	}
	if code := do(t, ana, "GET", srv.URL+"/api/users/me", nil, &profile); code != 200 {
		t.Fatalf("profile = %d", code)
	}
	if u := profile.Usage; u.Hosts != 1 || u.RunningHosts != 1 || u.MonthlyCostEURCents != 1200 {
		t.Fatalf("usage = %+v, want 1 running host costing 12 €", u)
	}

	// Deleting the account removes the Docker host too.
	if code := do(t, ana, "DELETE", srv.URL+"/api/users/me", map[string]string{"password": "geslo1234"}, nil); code != 204 {
		t.Fatalf("delete account = %d", code)
	}
}
