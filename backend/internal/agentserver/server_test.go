package agentserver_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"oblak/internal/agentapi"
	"oblak/internal/agentserver"
	"oblak/internal/runtime/fake"
)

// Request validation, tested on the handler directly (no TLS needed here; the
// client's contract tests in runtime/agent cover the full path).

func do(t *testing.T, h http.Handler, method, path, body, tok string) (int, agentapi.ErrorResponse) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var e agentapi.ErrorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	return rec.Code, e
}

func TestRequestValidation(t *testing.T) {
	h := agentserver.New(fake.New(), agentserver.StaticToken("tok"), "test")

	tests := []struct {
		name, method, path, body string
		status                   int
		code                     string
	}{
		{"no token", "GET", "/v1/health", "", 401, agentapi.CodeUnauthorized},
		{"bad id", "GET", "/v1/deployments/abc/state", "", 400, agentapi.CodeBadRequest},
		{"zero id", "GET", "/v1/deployments/0/state", "", 400, agentapi.CodeBadRequest},
		{"unknown type", "PUT", "/v1/deployments/1", `{"type":"vm"}`, 400, agentapi.CodeBadRequest},
		{"unknown field", "PUT", "/v1/deployments/1", `{"type":"image","privileged":true}`, 400, agentapi.CodeBadRequest},
		{"tail too big", "GET", "/v1/deployments/1/logs?tail=999999", "", 400, agentapi.CodeBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tok := "tok"
			if tc.name == "no token" {
				tok = ""
			}
			status, e := do(t, h, tc.method, tc.path, tc.body, tok)
			if status != tc.status || e.Error.Code != tc.code {
				t.Fatalf("got %d %q, want %d %q", status, e.Error.Code, tc.status, tc.code)
			}
		})
	}
}

func TestTokenFileIsPickedUpWithoutRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	h := agentserver.New(fake.New(), agentserver.TokenFile(path), "test")

	if status, e := do(t, h, "GET", "/v1/health", "", "tok"); status != 503 || e.Error.Code != agentapi.CodeNotReady {
		t.Fatalf("before the token file exists: %d %q, want 503 not_ready", status, e.Error.Code)
	}
	if err := os.WriteFile(path, []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if status, _ := do(t, h, "GET", "/v1/health", "", "tok"); status != 200 {
		t.Fatalf("after writing the token file: %d, want 200", status)
	}
}

func TestLoadOrCreateCert(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")

	_, fp1, err := agentserver.LoadOrCreateCert(dir)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "key.pem"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key.pem: %v, mode %v; want 0600", err, info.Mode().Perm())
	}

	// What Oblak reads through the guest agent gives the same fingerprint.
	certPEM, err := os.ReadFile(filepath.Join(dir, "cert.pem"))
	if err != nil {
		t.Fatal(err)
	}
	if fp, _ := agentapi.FingerprintPEM(certPEM); fp != fp1 {
		t.Fatalf("fingerprint of cert.pem = %s, want %s", fp, fp1)
	}

	// A restart keeps the certificate Oblak has pinned.
	if _, fp2, err := agentserver.LoadOrCreateCert(dir); err != nil || fp2 != fp1 {
		t.Fatalf("second start: %s, %v; want the same certificate", fp2, err)
	}

	// Half a pair is refused, not silently replaced.
	if err := os.Remove(filepath.Join(dir, "key.pem")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := agentserver.LoadOrCreateCert(dir); err == nil {
		t.Fatal("a certificate without its key was accepted")
	}
}
