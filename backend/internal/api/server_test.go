package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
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

// newTestServer starts the API on a real HTTP server backed by a temp database.
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	px := pxfake.New()
	px.TaskDelay, px.BootDelay = 0, 0
	hostSvc := hosts.NewService(st, px, hosts.Settings{Template: pxfake.TemplateDocker, Pool: "oblak", Bridge: "vmbr0"})
	hostSvc.PollInterval = time.Millisecond
	t.Cleanup(hostSvc.Wait)

	// Like main: local Deployments on rt, the rest on a fake runtime per Docker host.
	rt := fake.New()
	rt.DeployDelay = 0
	router := routing.New(rt, st, func(hosts.Host) (runtime.Runtime, error) {
		hostRT := fake.New()
		hostRT.DeployDelay = 0
		return hostRT, nil
	})
	deploySvc := deployments.NewService(st, st, router, hostSvc)
	deploySvc.HostPollInterval = time.Millisecond
	t.Cleanup(deploySvc.Wait)

	projSvc := projects.NewService(st, deploySvc)
	srv := httptest.NewServer(NewHandler(Deps{
		Runtime:     rt.Name(),
		Proxmox:     "fake",
		Auth:        auth.NewService(st, auth.Teardowns{hostSvc, projSvc}),
		Projects:    projSvc,
		Deployments: deploySvc,
		Hosts:       hostSvc,
	}))
	t.Cleanup(srv.Close)
	return srv
}

// newClient returns an HTTP client that keeps cookies, like a browser.
func newClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

// do sends a JSON request and decodes a JSON response into out (if non-nil).
func do(t *testing.T, c *http.Client, method, url string, body, out any) int {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: decode: %v", method, url, err)
		}
	}
	return res.StatusCode
}

func TestHealth(t *testing.T) {
	srv := newTestServer(t)
	var body map[string]string
	if code := do(t, srv.Client(), "GET", srv.URL+"/api/health", nil, &body); code != 200 {
		t.Fatalf("status = %d", code)
	}
	if body["status"] != "ok" || body["runtime"] != "fake" {
		t.Fatalf("body = %v", body)
	}
}

func TestUnknownAPIRouteIsJSON404(t *testing.T) {
	srv := newTestServer(t)
	var body map[string]string
	if code := do(t, srv.Client(), "GET", srv.URL+"/api/nope", nil, &body); code != 404 {
		t.Fatalf("status = %d", code)
	}
	if body["error"] == "" {
		t.Fatalf("body = %v", body)
	}
}

func TestAuthFlow(t *testing.T) {
	srv := newTestServer(t)
	c := newClient(t)
	creds := credentials{Email: "ana@example.com", Password: "geslo1234"}

	if code := do(t, c, "GET", srv.URL+"/api/auth/me", nil, nil); code != 401 {
		t.Fatalf("me before register = %d, want 401", code)
	}

	var user userJSON
	if code := do(t, c, "POST", srv.URL+"/api/auth/register", creds, &user); code != 201 {
		t.Fatalf("register = %d", code)
	}
	if code := do(t, c, "POST", srv.URL+"/api/auth/register", creds, nil); code != 409 {
		t.Fatalf("duplicate register = %d, want 409", code)
	}

	// Register logs in: the cookie works right away.
	var me userJSON
	if code := do(t, c, "GET", srv.URL+"/api/auth/me", nil, &me); code != 200 || me != user {
		t.Fatalf("me = %d %+v, want %+v", code, me, user)
	}

	if code := do(t, c, "POST", srv.URL+"/api/auth/logout", nil, nil); code != 204 {
		t.Fatalf("logout = %d", code)
	}
	if code := do(t, c, "GET", srv.URL+"/api/auth/me", nil, nil); code != 401 {
		t.Fatalf("me after logout = %d, want 401", code)
	}

	bad := credentials{Email: creds.Email, Password: "wrong-password"}
	if code := do(t, c, "POST", srv.URL+"/api/auth/login", bad, nil); code != 401 {
		t.Fatalf("login with wrong password = %d, want 401", code)
	}
	if code := do(t, c, "POST", srv.URL+"/api/auth/login", creds, nil); code != 200 {
		t.Fatalf("login = %d", code)
	}
	if code := do(t, c, "GET", srv.URL+"/api/auth/me", nil, &me); code != 200 || me.Email != creds.Email {
		t.Fatalf("me after login = %d %+v", code, me)
	}
}

func TestRegisterValidation(t *testing.T) {
	srv := newTestServer(t)
	var body map[string]string
	code := do(t, newClient(t), "POST", srv.URL+"/api/auth/register", credentials{Email: "x", Password: "geslo1234"}, &body)
	if code != 400 || body["error"] == "" {
		t.Fatalf("register with bad email = %d %v, want 400 with message", code, body)
	}
}

// registeredClient registers a new User and returns a logged-in client.
func registeredClient(t *testing.T, srv *httptest.Server, email string) *http.Client {
	t.Helper()
	c := newClient(t)
	if code := do(t, c, "POST", srv.URL+"/api/auth/register", credentials{Email: email, Password: "geslo1234"}, nil); code != 201 {
		t.Fatalf("register %s = %d", email, code)
	}
	return c
}

func TestProjectsCRUDAndOwnership(t *testing.T) {
	srv := newTestServer(t)
	ana := registeredClient(t, srv, "ana@example.com")
	bojan := registeredClient(t, srv, "bojan@example.com")

	if code := do(t, newClient(t), "GET", srv.URL+"/api/projects", nil, nil); code != 401 {
		t.Fatalf("anonymous list = %d, want 401", code)
	}

	var p projectJSON
	if code := do(t, ana, "POST", srv.URL+"/api/projects", map[string]string{"name": "Blog"}, &p); code != 201 {
		t.Fatalf("create = %d", code)
	}
	if code := do(t, ana, "POST", srv.URL+"/api/projects", map[string]string{"name": "Blog"}, nil); code != 409 {
		t.Fatalf("duplicate create = %d, want 409", code)
	}
	if code := do(t, ana, "POST", srv.URL+"/api/projects", map[string]string{"name": ""}, nil); code != 400 {
		t.Fatalf("blank create = %d, want 400", code)
	}

	var list []projectJSON
	if code := do(t, ana, "GET", srv.URL+"/api/projects", nil, &list); code != 200 || len(list) != 1 || list[0].ID != p.ID {
		t.Fatalf("ana list = %d %+v", code, list)
	}
	if code := do(t, bojan, "GET", srv.URL+"/api/projects", nil, &list); code != 200 || len(list) != 0 {
		t.Fatalf("bojan list = %d %+v, want empty", code, list)
	}

	url := fmt.Sprintf("%s/api/projects/%d", srv.URL, p.ID)
	if code := do(t, bojan, "GET", url, nil, nil); code != 404 {
		t.Fatalf("bojan get ana's project = %d, want 404", code)
	}
	if code := do(t, bojan, "DELETE", url, nil, nil); code != 404 {
		t.Fatalf("bojan delete ana's project = %d, want 404", code)
	}
	if code := do(t, ana, "GET", srv.URL+"/api/projects/abc", nil, nil); code != 404 {
		t.Fatalf("bad id = %d, want 404", code)
	}

	if code := do(t, ana, "DELETE", url, nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code := do(t, ana, "GET", url, nil, nil); code != 404 {
		t.Fatalf("get after delete = %d, want 404", code)
	}
}
