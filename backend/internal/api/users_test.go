package api

import (
	"fmt"
	"testing"
)

type profileJSON struct {
	userJSON
	Usage usageJSON `json:"usage"`
}

func TestMyProfile(t *testing.T) {
	srv := newTestServer(t)
	ana := registeredClient(t, srv, "ana@example.com")

	if code := do(t, newClient(t), "GET", srv.URL+"/api/users/me", nil, nil); code != 401 {
		t.Fatalf("anonymous = %d, want 401", code)
	}

	var p projectJSON
	do(t, ana, "POST", srv.URL+"/api/projects", map[string]string{"name": "Blog"}, &p)
	var d deploymentJSON
	do(t, ana, "POST", fmt.Sprintf("%s/api/projects/%d/deployments", srv.URL, p.ID), map[string]any{
		"name": "web", "planId": "standard",
		"source": map[string]any{"type": "image", "image": "nginx", "containerPort": 80},
	}, &d)
	waitForStatus(t, ana, fmt.Sprintf("%s/api/deployments/%d", srv.URL, d.ID), "running")

	var profile profileJSON
	if code := do(t, ana, "GET", srv.URL+"/api/users/me", nil, &profile); code != 200 {
		t.Fatalf("profile = %d", code)
	}
	if profile.Email != "ana@example.com" || profile.CreatedAt.IsZero() {
		t.Errorf("user = %+v", profile.userJSON)
	}
	want := usageJSON{Projects: 1, Deployments: 1, Running: 1, MonthlyCostEURCents: 1000}
	if profile.Usage != want {
		t.Errorf("usage = %+v, want %+v", profile.Usage, want)
	}
}

func TestDeleteMe(t *testing.T) {
	srv := newTestServer(t)
	ana := registeredClient(t, srv, "ana@example.com")
	var p projectJSON
	do(t, ana, "POST", srv.URL+"/api/projects", map[string]string{"name": "Blog"}, &p)

	if code := do(t, ana, "DELETE", srv.URL+"/api/users/me", map[string]string{"password": "nope"}, nil); code != 403 {
		t.Fatalf("wrong password = %d, want 403", code)
	}
	if code := do(t, ana, "DELETE", srv.URL+"/api/users/me", map[string]string{"password": "geslo1234"}, nil); code != 204 {
		t.Fatalf("delete = %d, want 204", code)
	}
	if code := do(t, ana, "GET", srv.URL+"/api/auth/me", nil, nil); code != 401 {
		t.Fatalf("me after delete = %d, want 401", code)
	}
	if code := do(t, newClient(t), "POST", srv.URL+"/api/auth/login", credentials{Email: "ana@example.com", Password: "geslo1234"}, nil); code != 401 {
		t.Fatalf("login after delete = %d, want 401", code)
	}
}
