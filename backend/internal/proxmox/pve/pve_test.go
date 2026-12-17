package pve

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"oblak/internal/proxmox"
)

const (
	testTokenID     = "oblak@pve!backend"
	testTokenSecret = "6f2a0b1c-1d2e-4f30-8a9b-0c1d2e3f4a5b"
	testUPID        = "UPID:pve:0012D2A1:0A1B2C3D:67E0A1B2:qmclone:9001:oblak@pve!backend:"
)

// newTestPVE starts a TLS server standing in for Proxmox. Handlers go on mux
// under /api2/json/…; every request must carry the test token, as Proxmox
// demands. The client pins the server's certificate, like in production.
func newTestPVE(t *testing.T) (*Client, *http.ServeMux) {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PVEAPIToken="+testTokenID+"="+testTokenSecret {
			http.Error(w, `{"data":null}`, http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	sum := sha256.Sum256(srv.Certificate().Raw)
	c, err := New(Config{
		URL:         srv.URL,
		Node:        "pve",
		TokenID:     testTokenID,
		TokenSecret: testTokenSecret,
		Fingerprint: formatFingerprint(sum[:]),
		Timeout:     5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c, mux
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func reply(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json;charset=UTF-8")
		fmt.Fprint(w, body)
	}
}

// fail answers like Proxmox does on an error: the message in the body and,
// for older versions, in the reason phrase.
func fail(status int, msg string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json;charset=UTF-8")
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"data":null,"message":%q}`, msg+"\n")
	}
}

// form records a request's parameters (query or form body) for assertions.
func form(t *testing.T, got *url.Values, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		*got = r.Form
		reply(body)(w, r)
	}
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestNewRejectsBadSettings(t *testing.T) {
	good := Config{URL: "https://pve.lan:8006", Node: "pve", TokenID: testTokenID, TokenSecret: "x"}
	if _, err := New(good); err != nil {
		t.Fatalf("good config: %v", err)
	}
	for name, mutate := range map[string]func(*Config){
		"http URL":          func(c *Config) { c.URL = "http://pve.lan:8006" },
		"no node":           func(c *Config) { c.Node = "" },
		"token without !":   func(c *Config) { c.TokenID = "oblak@pve" },
		"no secret":         func(c *Config) { c.TokenSecret = "" },
		"short fingerprint": func(c *Config) { c.Fingerprint = "AB:CD" },
		"not hex":           func(c *Config) { c.Fingerprint = strings.Repeat("ZZ:", 31) + "ZZ" },
	} {
		cfg := good
		mutate(&cfg)
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestPinnedCertificate(t *testing.T) {
	c, mux := newTestPVE(t)
	mux.HandleFunc("GET /api2/json/version", reply(fixture(t, "version.json")))
	if err := c.do(ctx(t), http.MethodGet, "/version", nil, nil, plain); err != nil {
		t.Fatalf("the right fingerprint: %v", err)
	}

	// The same server with a different pinned fingerprint must be refused.
	wrong := *c
	other, err := New(Config{
		URL: strings.TrimSuffix(c.base, "/api2/json"), Node: "pve",
		TokenID: testTokenID, TokenSecret: testTokenSecret,
		Fingerprint: strings.Repeat("ab", 32),
	})
	if err != nil {
		t.Fatal(err)
	}
	wrong.http = other.http
	err = wrong.do(ctx(t), http.MethodGet, "/version", nil, nil, plain)
	if err == nil || !strings.Contains(err.Error(), "OBLAK_PROXMOX_FINGERPRINT") {
		t.Fatalf("wrong fingerprint: got %v, want a fingerprint mismatch", err)
	}

	// Lowercase without colons is the same fingerprint.
	if _, err := parseFingerprint(strings.ToLower(strings.ReplaceAll(formatFingerprint(make([]byte, 32)), ":", ""))); err != nil {
		t.Fatal(err)
	}
}

func TestRejectedToken(t *testing.T) {
	c, _ := newTestPVE(t)
	c.auth = "PVEAPIToken=" + testTokenID + "=wrong"
	_, err := c.NextID(ctx(t))
	if !errors.Is(err, errAuth) {
		t.Fatalf("got %v, want errAuth", err)
	}
}

func TestCheck(t *testing.T) {
	c, mux := newTestPVE(t)
	mux.HandleFunc("GET /api2/json/version", reply(fixture(t, "version.json")))
	mux.HandleFunc("GET /api2/json/cluster/resources", reply(fixture(t, "cluster_resources.json")))

	v, err := c.Check(ctx(t), 9001)
	if err != nil {
		t.Fatal(err)
	}
	if v.Version != "9.1.1" {
		t.Errorf("version = %q", v.Version)
	}
	if _, err := c.Check(ctx(t), 105); err == nil || !strings.Contains(err.Error(), "not a template") {
		t.Errorf("a plain VM as template: got %v", err)
	}
	if _, err := c.Check(ctx(t), 9999); err == nil || !strings.Contains(err.Error(), "VM.Audit") {
		t.Errorf("a missing template: got %v", err)
	}
	if _, err := c.Check(ctx(t), 301); err == nil {
		t.Error("a VM on another node passed the check")
	}
}

func TestNextID(t *testing.T) {
	c, mux := newTestPVE(t)
	mux.HandleFunc("GET /api2/json/cluster/nextid", reply(`{"data":"105"}`))
	id, err := c.NextID(ctx(t))
	if err != nil || id != 105 {
		t.Fatalf("NextID = %d, %v", id, err)
	}
}

func TestClone(t *testing.T) {
	c, mux := newTestPVE(t)
	var got url.Values
	mux.HandleFunc("POST /api2/json/nodes/pve/qemu/9001/clone", form(t, &got, `{"data":"`+testUPID+`"}`))

	task, err := c.Clone(ctx(t), proxmox.CloneRequest{Template: 9001, NewID: 105, Name: "oblak-h3-api", Pool: "oblak", Storage: "local-lvm"})
	if err != nil {
		t.Fatal(err)
	}
	if task != testUPID {
		t.Errorf("task = %q", task)
	}
	want := url.Values{"newid": {"105"}, "name": {"oblak-h3-api"}, "full": {"1"}, "pool": {"oblak"}, "storage": {"local-lvm"}}
	if got.Encode() != want.Encode() {
		t.Errorf("params = %v, want %v", got, want)
	}
}

func TestConfigureKeepsTheNIC(t *testing.T) {
	c, mux := newTestPVE(t)
	mux.HandleFunc("GET /api2/json/nodes/pve/qemu/105/config", reply(fixture(t, "config.json")))
	var got url.Values
	mux.HandleFunc("POST /api2/json/nodes/pve/qemu/105/config", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got, _ = url.ParseQuery(string(raw))
		// Quick changes finish without a task: data is null.
		reply(`{"data":null}`)(w, r)
	})

	task, err := c.Configure(ctx(t), 105, proxmox.Config{
		Cores: 4, MemoryMB: 8192, CIUser: "oblak", IPConfig: "ip=dhcp",
		SSHKeys: []string{"ssh-ed25519 AAAAC3Nza user@mac", "ssh-ed25519 AAAAB other"},
		Bridge:  "vmbr1", VLANTag: 20, Agent: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if task != "" {
		t.Errorf("task = %q, want empty for a synchronous change", task)
	}
	checks := map[string]string{
		"cores":     "4",
		"memory":    "8192",
		"ciuser":    "oblak",
		"ipconfig0": "ip=dhcp",
		"agent":     "1",
		// Model, MAC and firewall stay; bridge and tag change.
		"net0": "virtio=BC:24:11:12:34:56,firewall=1,bridge=vmbr1,tag=20",
		// Encoded once more on top of the form encoding, spaces as %20.
		"sshkeys": "ssh-ed25519%20AAAAC3Nza%20user%40mac%0Assh-ed25519%20AAAAB%20other",
	}
	for k, want := range checks {
		if got.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, got.Get(k), want)
		}
	}
}

func TestWithBridge(t *testing.T) {
	cases := []struct {
		net0, bridge string
		tag          int
		want         string
	}{
		{"virtio=BC:24:11:12:34:56,bridge=vmbr0", "vmbr1", 0, "virtio=BC:24:11:12:34:56,bridge=vmbr1"},
		{"virtio=BC:24:11:12:34:56,bridge=vmbr0,tag=5", "vmbr0", 0, "virtio=BC:24:11:12:34:56,bridge=vmbr0"},
		{"e1000=BC:24:11:00:00:01,bridge=vmbr0,rate=10", "vmbr2", 7, "e1000=BC:24:11:00:00:01,rate=10,bridge=vmbr2,tag=7"},
		{"", "vmbr0", 3, "virtio,bridge=vmbr0,tag=3"},
	}
	for _, c := range cases {
		if got := withBridge(c.net0, c.bridge, c.tag); got != c.want {
			t.Errorf("withBridge(%q, %q, %d) = %q, want %q", c.net0, c.bridge, c.tag, got, c.want)
		}
	}
}

func TestConfigureWithoutChangesSendsNothing(t *testing.T) {
	c, _ := newTestPVE(t) // no handlers: any request would fail
	task, err := c.Configure(ctx(t), 105, proxmox.Config{})
	if err != nil || task != "" {
		t.Fatalf("got %q, %v", task, err)
	}
	if _, err := c.Configure(ctx(t), 105, proxmox.Config{VLANTag: 3}); !errors.Is(err, proxmox.ErrInvalid) {
		t.Fatalf("VLAN without bridge: got %v", err)
	}
}

func TestGrowDisk(t *testing.T) {
	c, mux := newTestPVE(t)
	var got url.Values
	mux.HandleFunc("PUT /api2/json/nodes/pve/qemu/105/resize", form(t, &got, `{"data":"`+testUPID+`"}`))
	task, err := c.GrowDisk(ctx(t), 105, "scsi0", 30)
	if err != nil || task != testUPID {
		t.Fatalf("got %q, %v", task, err)
	}
	if got.Get("disk") != "scsi0" || got.Get("size") != "+30G" {
		t.Errorf("params = %v", got)
	}
	if _, err := c.GrowDisk(ctx(t), 105, "scsi0", 0); !errors.Is(err, proxmox.ErrInvalid) {
		t.Errorf("growing by 0: got %v", err)
	}
}

func TestPowerAndDelete(t *testing.T) {
	c, mux := newTestPVE(t)
	mux.HandleFunc("POST /api2/json/nodes/pve/qemu/105/status/shutdown", reply(`{"data":"`+testUPID+`"}`))
	if task, err := c.Power(ctx(t), 105, proxmox.Shutdown); err != nil || task != testUPID {
		t.Fatalf("shutdown: %q, %v", task, err)
	}
	if _, err := c.Power(ctx(t), 105, "suspend"); !errors.Is(err, proxmox.ErrInvalid) {
		t.Errorf("unknown action: got %v", err)
	}

	// 105 is running (status_current.json): Delete refuses before asking
	// Proxmox to delete anything.
	mux.HandleFunc("GET /api2/json/nodes/pve/qemu/105/status/current", reply(fixture(t, "status_current.json")))
	deleted := false
	mux.HandleFunc("DELETE /api2/json/nodes/pve/qemu/105", func(w http.ResponseWriter, r *http.Request) { deleted = true })
	if _, err := c.Delete(ctx(t), 105); !errors.Is(err, proxmox.ErrRunning) {
		t.Fatalf("deleting a running VM: got %v", err)
	}
	if deleted {
		t.Fatal("a running VM was sent to DELETE")
	}

	var got url.Values
	mux.HandleFunc("GET /api2/json/nodes/pve/qemu/106/status/current", reply(`{"data":{"vmid":106,"status":"stopped"}}`))
	mux.HandleFunc("DELETE /api2/json/nodes/pve/qemu/106", form(t, &got, `{"data":"`+testUPID+`"}`))
	if _, err := c.Delete(ctx(t), 106); err != nil {
		t.Fatal(err)
	}
	if got.Get("purge") != "1" || got.Get("destroy-unreferenced-disks") != "1" {
		t.Errorf("delete params = %v", got)
	}
}

func TestTaskStatus(t *testing.T) {
	c, mux := newTestPVE(t)
	answer := "task_running.json"
	// The node comes from the UPID, not from the client's configuration.
	mux.HandleFunc("GET /api2/json/nodes/pve/tasks/{upid}/status", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("upid") != testUPID {
			t.Errorf("upid = %q", r.PathValue("upid"))
		}
		reply(fixture(t, answer))(w, r)
	})

	st, err := c.TaskStatus(ctx(t), testUPID)
	if err != nil || !st.Running {
		t.Fatalf("running: %+v, %v", st, err)
	}
	answer = "task_ok.json"
	if st, _ = c.TaskStatus(ctx(t), testUPID); !st.Succeeded() {
		t.Errorf("ok: %+v", st)
	}
	answer = "task_failed.json"
	err = proxmox.WaitTask(ctx(t), c, testUPID, time.Millisecond)
	var te *proxmox.TaskError
	if !errors.As(err, &te) || !strings.Contains(te.ExitStatus, "storage 'fast' does not exist") {
		t.Errorf("failed task: got %v", err)
	}
	if _, err := c.TaskStatus(ctx(t), "not-a-upid"); !errors.Is(err, proxmox.ErrInvalid) {
		t.Errorf("bad UPID: got %v", err)
	}
}

func TestStatus(t *testing.T) {
	c, mux := newTestPVE(t)
	mux.HandleFunc("GET /api2/json/nodes/pve/qemu/105/status/current", reply(fixture(t, "status_current.json")))
	st, err := c.Status(ctx(t), 105)
	if err != nil {
		t.Fatal(err)
	}
	want := proxmox.VMStatus{ID: 105, Name: "oblak-h3-api", State: proxmox.Running, Cores: 2, MemoryMB: 4096, DiskGB: 40, Uptime: 3725 * time.Second}
	if st != want {
		t.Errorf("Status = %+v\nwant     %+v", st, want)
	}
}

func TestListVMs(t *testing.T) {
	c, mux := newTestPVE(t)
	mux.HandleFunc("GET /api2/json/cluster/resources", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("type") != "vm" {
			t.Errorf("type = %q", r.URL.Query().Get("type"))
		}
		reply(fixture(t, "cluster_resources.json"))(w, r)
	})
	vms, err := c.ListVMs(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	// The container and the VM on pve2 are left out.
	want := []proxmox.VMInfo{
		{ID: 105, Name: "oblak-h3-api", State: proxmox.Running, Pool: "oblak"},
		{ID: 9001, Name: "oblak-docker-template", State: proxmox.Stopped, Template: true},
		{ID: 120, Name: "jellyfin", State: proxmox.Running},
	}
	if fmt.Sprint(vms) != fmt.Sprint(want) {
		t.Errorf("ListVMs = %+v\nwant      %+v", vms, want)
	}
}

func TestMetrics(t *testing.T) {
	c, mux := newTestPVE(t)
	mux.HandleFunc("GET /api2/json/nodes/pve/qemu/105/rrddata", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("timeframe") != "hour" || q.Get("cf") != "AVERAGE" {
			t.Errorf("query = %v", q)
		}
		reply(fixture(t, "rrddata.json"))(w, r)
	})
	points, err := c.Metrics(ctx(t), 105, proxmox.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 2 {
		t.Fatalf("got %d points, want 2 (the empty row skipped)", len(points))
	}
	p := points[1]
	if !p.Time.Equal(time.Unix(1742770920, 0)) || p.CPU != 0.5 || p.MemUsed != 2147483648 || p.MemTotal != 4294967296 || p.NetInRate != 2048 || p.NetOutRate != 512 {
		t.Errorf("point = %+v", p)
	}
}

func TestAgentInterfaces(t *testing.T) {
	c, mux := newTestPVE(t)
	mux.HandleFunc("GET /api2/json/nodes/pve/qemu/105/agent/network-get-interfaces", reply(fixture(t, "network_get_interfaces.json")))
	ifaces, err := c.AgentInterfaces(ctx(t), 105)
	if err != nil {
		t.Fatal(err)
	}
	if len(ifaces) != 3 {
		t.Fatalf("got %d interfaces", len(ifaces))
	}
	eth := ifaces[1]
	if eth.Name != "eth0" || eth.MAC != "bc:24:11:12:34:56" || len(eth.Addresses) != 2 || eth.Addresses[0] != netip.MustParsePrefix("10.20.0.15/24") {
		t.Errorf("eth0 = %+v", eth)
	}
}

func TestAgentFiles(t *testing.T) {
	c, mux := newTestPVE(t)
	var got url.Values
	mux.HandleFunc("POST /api2/json/nodes/pve/qemu/105/agent/file-write", form(t, &got, `{"data":null}`))
	token := []byte("token-\x00-with-any-bytes\n")
	if err := c.AgentWriteFile(ctx(t), 105, "/etc/oblak-agent/token", token); err != nil {
		t.Fatal(err)
	}
	if got.Get("file") != "/etc/oblak-agent/token" || got.Get("encode") != "0" || got.Get("content") != base64.StdEncoding.EncodeToString(token) {
		t.Errorf("file-write params = %v", got)
	}

	cert := "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n"
	mux.HandleFunc("GET /api2/json/nodes/pve/qemu/105/agent/file-read", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("file") {
		case "/var/lib/oblak-agent/cert.pem":
			fmt.Fprintf(w, `{"data":{"content":%q,"bytes-read":%d}}`, cert, len(cert))
		case "/big":
			fmt.Fprint(w, `{"data":{"content":"…","truncated":1}}`)
		default:
			fail(500, "Agent error: Failed to open file '"+r.URL.Query().Get("file")+"': No such file or directory")(w, r)
		}
	})
	data, err := c.AgentReadFile(ctx(t), 105, "/var/lib/oblak-agent/cert.pem")
	if err != nil || string(data) != cert {
		t.Fatalf("read cert: %q, %v", data, err)
	}
	if _, err := c.AgentReadFile(ctx(t), 105, "/missing"); !errors.Is(err, proxmox.ErrFileNotFound) {
		t.Errorf("missing file: got %v", err)
	}
	if _, err := c.AgentReadFile(ctx(t), 105, "/big"); err == nil {
		t.Error("a truncated read returned no error")
	}
	if _, err := c.AgentReadFile(ctx(t), 105, "relative"); !errors.Is(err, proxmox.ErrInvalid) {
		t.Errorf("relative path: got %v", err)
	}
}

// TestErrorMessages pins how Proxmox's messages map to sentinels. Proxmox has
// no error codes, so this is the list to update when a version rewords one.
func TestErrorMessages(t *testing.T) {
	cases := []struct {
		name   string
		status int
		msg    string
		call   func(*Client) error
		want   error
	}{
		{"missing VM", 500, "Configuration file 'nodes/pve/qemu-server/999.conf' does not exist",
			func(c *Client) error { _, err := c.Status(context.Background(), 999); return err }, proxmox.ErrNotFound},
		{"id taken", 500, "unable to create VM 105: config file already exists",
			func(c *Client) error {
				_, err := c.Clone(context.Background(), proxmox.CloneRequest{Template: 9001, NewID: 105, Name: "x"})
				return err
			}, proxmox.ErrConflict},
		{"locked", 500, "VM is locked (clone)",
			func(c *Client) error { _, err := c.Power(context.Background(), 105, proxmox.Start); return err }, proxmox.ErrLocked},
		{"agent not running", 500, "QEMU guest agent is not running",
			func(c *Client) error { return c.AgentPing(context.Background(), 105) }, proxmox.ErrAgentNotRunning},
		{"VM not running", 500, "VM 105 not running",
			func(c *Client) error { return c.AgentPing(context.Background(), 105) }, proxmox.ErrAgentNotRunning},
		{"agent timeout", 500, "VM 105 qmp command 'guest-ping' failed - got timeout",
			func(c *Client) error { return c.AgentPing(context.Background(), 105) }, proxmox.ErrAgentNotRunning},
		{"agent disabled", 500, "No QEMU guest agent configured",
			func(c *Client) error { return c.AgentPing(context.Background(), 105) }, proxmox.ErrInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, mux := newTestPVE(t)
			mux.HandleFunc("/", fail(tc.status, tc.msg))
			err := tc.call(c)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if !strings.Contains(err.Error(), tc.msg) {
				t.Errorf("%q lost Proxmox's message", err)
			}
		})
	}

	t.Run("bad parameter", func(t *testing.T) {
		c, mux := newTestPVE(t)
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"data":null,"errors":{"memory":"value must have a minimum value of 16"},"message":"Parameter verification failed.\n"}`)
		})
		_, err := c.Power(context.Background(), 105, proxmox.Start)
		if !errors.Is(err, proxmox.ErrInvalid) || !strings.Contains(err.Error(), "memory: value must have a minimum value of 16") {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("message only in the reason phrase", func(t *testing.T) {
		if got := errorMessage("500 VM 105 is running - destroy failed", []byte(`{"data":null}`)); got != "VM 105 is running - destroy failed" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("permission denied keeps the privilege", func(t *testing.T) {
		c, mux := newTestPVE(t)
		mux.HandleFunc("/", fail(403, "Permission check failed (/vms/105, VM.PowerMgmt)"))
		_, err := c.Power(context.Background(), 105, proxmox.Start)
		if err == nil || !strings.Contains(err.Error(), "VM.PowerMgmt") {
			t.Fatalf("got %v", err)
		}
	})
}
