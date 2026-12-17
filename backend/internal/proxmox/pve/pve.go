// Package pve is the real Proxmox VE client: proxmox.Client over the HTTP
// API (ADR-0005, ADR-0009).
//
// It authenticates with an API token, pins the server's TLS certificate when
// a fingerprint is configured, and turns Proxmox's error messages into the
// proxmox package's sentinel errors, so callers behave the same against it
// and against proxmox/fake.
package pve

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"oblak/internal/proxmox"
)

// Config says which Proxmox to talk to and how.
type Config struct {
	// URL is the API's address, e.g. "https://pve.lan:8006".
	URL string
	// Node is the Proxmox node Oblak's VMs live on.
	Node string
	// TokenID is "user@realm!tokenname", e.g. "oblak@pve!backend".
	TokenID string
	// TokenSecret is the token's UUID secret, shown once when it's created.
	TokenSecret string
	// Fingerprint is the SHA-256 fingerprint of the server's certificate, as
	// Proxmox shows it under Node → System → Certificates (colons and case
	// don't matter). Empty means: verify against the system's CAs, for a
	// Proxmox with a public certificate (e.g. from ACME).
	Fingerprint string
	// Timeout bounds each request; 0 means 30 seconds.
	Timeout time.Duration
}

// Client is a proxmox.Client for one Proxmox node.
type Client struct {
	base   string // https://host:8006/api2/json
	node   string
	auth   string // Authorization header value
	http   *http.Client
	pinned bool
}

var _ proxmox.Client = (*Client)(nil)

// maxResponse caps how much of a response is read. file-read returns up to
// 16 MiB, which JSON escaping can grow.
const maxResponse = 64 << 20

// New checks the configuration and returns a client. It doesn't contact
// Proxmox; Check does.
func New(cfg Config) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(cfg.URL, "/"))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("the Proxmox URL must look like https://pve.lan:8006, got %q", cfg.URL)
	}
	if cfg.Node == "" {
		return nil, errors.New("the Proxmox node name is required")
	}
	if !strings.Contains(cfg.TokenID, "@") || !strings.Contains(cfg.TokenID, "!") {
		return nil, fmt.Errorf("the Proxmox token id must look like oblak@pve!backend, got %q", cfg.TokenID)
	}
	if cfg.TokenSecret == "" {
		return nil, errors.New("the Proxmox token secret is required")
	}

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	pinned := cfg.Fingerprint != ""
	if pinned {
		want, err := parseFingerprint(cfg.Fingerprint)
		if err != nil {
			return nil, err
		}
		// The certificate is self-signed by the cluster's own CA, so normal
		// verification can't work; trusting exactly this certificate is
		// stricter than trusting a CA anyway.
		tlsCfg.InsecureSkipVerify = true
		tlsCfg.VerifyConnection = func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("the server sent no certificate")
			}
			got := sha256.Sum256(cs.PeerCertificates[0].Raw)
			if subtle.ConstantTimeCompare(got[:], want) != 1 {
				return fmt.Errorf("the server's certificate doesn't match OBLAK_PROXMOX_FINGERPRINT "+
					"(it has %s); if Proxmox renewed its certificate, update the fingerprint", formatFingerprint(got[:]))
			}
			return nil
		}
	}

	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsCfg
	// Proxmox is on the local network; a proxy from the environment would
	// only get in the way of the pinned connection.
	transport.Proxy = nil

	return &Client{
		base:   u.String() + "/api2/json",
		node:   cfg.Node,
		auth:   "PVEAPIToken=" + cfg.TokenID + "=" + cfg.TokenSecret,
		http:   &http.Client{Transport: transport, Timeout: timeout},
		pinned: pinned,
	}, nil
}

func parseFingerprint(s string) ([]byte, error) {
	clean := strings.NewReplacer(":", "", " ", "").Replace(strings.TrimSpace(s))
	b, err := hex.DecodeString(clean)
	if err != nil || len(b) != sha256.Size {
		return nil, fmt.Errorf("the Proxmox fingerprint must be a SHA-256 fingerprint like AB:CD:…, 32 bytes in hex, got %q", s)
	}
	return b, nil
}

func formatFingerprint(b []byte) string {
	h := strings.ToUpper(hex.EncodeToString(b))
	parts := make([]string, 0, len(b))
	for i := 0; i < len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return strings.Join(parts, ":")
}

// apiError is an error response from Proxmox. Its message is Proxmox's own;
// kind is the sentinel it maps to, if any.
type apiError struct {
	status int
	msg    string
	kind   error
}

func (e *apiError) Error() string { return "proxmox: " + e.msg }
func (e *apiError) Unwrap() error { return e.kind }

// errAuth is returned when Proxmox rejects the token itself.
var errAuth = errors.New("proxmox: the API token was rejected; check OBLAK_PROXMOX_TOKEN_ID and OBLAK_PROXMOX_TOKEN_SECRET")

// call kinds, for classify: guest agent calls map a few messages differently.
const (
	plain = false
	agent = true
)

// do sends one request. GET and DELETE carry params in the query, POST and
// PUT as a form. The response's "data" is decoded into out, if out isn't nil.
func (c *Client) do(ctx context.Context, method, path string, params url.Values, out any, isAgent bool) error {
	u := c.base + path
	var body io.Reader
	if method == http.MethodGet || method == http.MethodDelete {
		if len(params) > 0 {
			u += "?" + params.Encode()
		}
	} else if len(params) > 0 {
		body = strings.NewReader(params.Encode())
	}

	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.auth)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Drop net/http's "Get \"https://…\":" wrapper; the path says enough.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("proxmox: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return fmt.Errorf("proxmox: read response of %s %s: %w", method, path, err)
	}

	if resp.StatusCode == http.StatusUnauthorized {
		return errAuth
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := errorMessage(resp.Status, raw)
		return &apiError{status: resp.StatusCode, msg: msg, kind: classify(resp.StatusCode, msg, isAgent)}
	}
	if out == nil {
		return nil
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("proxmox: %s %s: unexpected response: %w", method, path, err)
	}
	if len(env.Data) == 0 || bytes.Equal(env.Data, []byte("null")) {
		return nil
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return fmt.Errorf("proxmox: %s %s: unexpected response: %w", method, path, err)
	}
	return nil
}

// errorMessage builds a readable message from an error response: Proxmox's
// "message", the per-parameter "errors", or else the HTTP reason phrase,
// which is where older versions put it.
func errorMessage(status string, raw []byte) string {
	var body struct {
		Message string            `json:"message"`
		Errors  map[string]string `json:"errors"`
	}
	_ = json.Unmarshal(raw, &body)

	msg := strings.TrimSpace(body.Message)
	if msg == "" {
		// "500 VM 105 is running - destroy failed" → the part after the code.
		if _, reason, ok := strings.Cut(status, " "); ok {
			msg = strings.TrimSpace(reason)
		}
	}
	if len(body.Errors) > 0 {
		keys := make([]string, 0, len(body.Errors))
		for k := range body.Errors {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		details := make([]string, 0, len(keys))
		for _, k := range keys {
			details = append(details, k+": "+strings.TrimSpace(body.Errors[k]))
		}
		msg = strings.TrimSuffix(msg, ".") + " (" + strings.Join(details, "; ") + ")"
	}
	if msg == "" {
		msg = status
	}
	return msg
}

// classify maps Proxmox's error messages to the proxmox package's sentinels.
// Proxmox has no error codes, so this matches on its wording; ADR-0009 lists
// the messages, and pve_test.go pins each one.
func classify(status int, msg string, isAgent bool) error {
	m := strings.ToLower(msg)
	switch {
	case isAgent && strings.Contains(m, "no qemu guest agent configured"):
		// agent=0 on the VM: waiting won't help, so it's not ErrAgentNotRunning.
		return proxmox.ErrInvalid
	case isAgent && (strings.Contains(m, "not running") || strings.Contains(m, "got timeout")):
		// "QEMU guest agent is not running", "VM 105 not running", or the
		// agent still starting up and not answering in time.
		return proxmox.ErrAgentNotRunning
	case isAgent && strings.Contains(m, "no such file or directory"):
		return proxmox.ErrFileNotFound
	case strings.Contains(m, "does not exist") || strings.Contains(m, "no such task") || strings.Contains(m, "no such vm"):
		return proxmox.ErrNotFound
	case strings.Contains(m, "already exists"):
		return proxmox.ErrConflict
	case strings.Contains(m, "is locked"):
		return proxmox.ErrLocked
	case strings.Contains(m, "is running"):
		return proxmox.ErrRunning
	case status == http.StatusBadRequest:
		return proxmox.ErrInvalid
	}
	return nil
}

// Version is what GET /version reports.
type Version struct {
	Version string `json:"version"`
	Release string `json:"release"`
}

// Check confirms that Oblak can work with this Proxmox: the token is
// accepted, the node answers, and template is a VM template the token can
// see. Run it at startup, so a wrong setting shows up immediately rather than
// as the first Docker host's failure.
func (c *Client) Check(ctx context.Context, template proxmox.VMID) (Version, error) {
	var v Version
	if err := c.do(ctx, http.MethodGet, "/version", nil, &v, plain); err != nil {
		return Version{}, err
	}
	vms, err := c.ListVMs(ctx)
	if err != nil {
		return v, err
	}
	for _, vm := range vms {
		if vm.ID != template {
			continue
		}
		if !vm.Template {
			return v, fmt.Errorf("proxmox: VM %d on node %s is not a template; convert it in Proxmox (More → Convert to template)", template, c.node)
		}
		return v, nil
	}
	return v, fmt.Errorf("proxmox: template %d isn't visible on node %s: it doesn't exist there, or the token lacks VM.Audit on /vms/%d (a privilege-separated token needs it granted to its user as well)", template, c.node, template)
}

// num decodes a JSON number that Proxmox may also send as a string, a bool,
// or an empty string.
type num float64

func (n *num) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	switch s {
	case "", "null", "false":
		*n = 0
		return nil
	case "true":
		*n = 1
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("not a number: %s", b)
	}
	*n = num(f)
	return nil
}
