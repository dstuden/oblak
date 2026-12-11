package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"oblak/internal/auth"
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

	srv := httptest.NewServer(NewHandler(Deps{Runtime: "fake", Auth: auth.NewService(st)}))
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
