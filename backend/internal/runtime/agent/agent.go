// Package agent is the Runtime that runs Deployments on a Docker host, by
// calling the Docker agent on its VM (ADR-0007). One Client talks to one
// Docker host.
//
// It trusts the agent only if the agent's TLS certificate has exactly the
// fingerprint recorded during provisioning. No CA, hostname or expiry check is
// involved: the pin replaces them.
package agent

import (
	"bytes"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oblak/internal/agentapi"
	"oblak/internal/runtime"
)

// ErrCertMismatch means the agent presented a different certificate than the
// one recorded for its Docker host: either the VM was rebuilt, or something
// else is answering at that address. Either way, nothing is sent to it.
var ErrCertMismatch = errors.New("docker agent certificate does not match the pinned fingerprint")

// Client is a runtime.Runtime backed by one Docker host's agent.
type Client struct {
	base  string // https://<ip>:<port>
	token string
	http  *http.Client
}

var _ runtime.Runtime = (*Client)(nil)

// New returns a Client for the agent at addr ("10.20.0.15:7070"), which must
// present the certificate with the given fingerprint (agentapi.Fingerprint).
func New(addr, token, fingerprint string) (*Client, error) {
	if token == "" || fingerprint == "" {
		return nil, errors.New("agent client needs a token and a certificate fingerprint")
	}
	pin := []byte(strings.ToLower(fingerprint))
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS13,
		// The usual chain and hostname checks are replaced by the pin below:
		// the certificate is self-signed and the address is a bare IP.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return ErrCertMismatch
			}
			got := []byte(agentapi.Fingerprint(cs.PeerCertificates[0].Raw))
			if subtle.ConstantTimeCompare(got, pin) != 1 {
				return ErrCertMismatch
			}
			return nil
		},
	}
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSClientConfig:     tlsCfg,
		TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout:     90 * time.Second,
		MaxIdleConnsPerHost: 4,
		// No ResponseHeaderTimeout: Deploy answers only after the image pull.
		// Every call's deadline comes from its context.
	}
	return &Client{
		base:  "https://" + addr,
		token: token,
		http:  &http.Client{Transport: transport},
	}, nil
}

// Name identifies the Runtime.
func (c *Client) Name() string { return "agent" }

// Close releases idle connections.
func (c *Client) Close() { c.http.CloseIdleConnections() }

func (c *Client) Deploy(ctx context.Context, spec runtime.Spec) error {
	body, err := json.Marshal(agentapi.Spec{
		Type:          string(spec.Type),
		Image:         spec.Image,
		ContainerPort: spec.ContainerPort,
		HostPort:      spec.HostPort,
		Env:           spec.Env,
		ComposeYAML:   spec.ComposeYAML,
		CPUs:          spec.CPUs,
		MemoryMB:      spec.MemoryMB,
	})
	if err != nil {
		return err
	}
	return c.call(ctx, http.MethodPut, deploymentPath(spec.DeploymentID, ""), body, nil)
}

func (c *Client) Start(ctx context.Context, id int64) error {
	return c.call(ctx, http.MethodPost, deploymentPath(id, "/start"), nil, nil)
}

func (c *Client) Stop(ctx context.Context, id int64) error {
	return c.call(ctx, http.MethodPost, deploymentPath(id, "/stop"), nil, nil)
}

func (c *Client) Remove(ctx context.Context, id int64) error {
	return c.call(ctx, http.MethodDelete, deploymentPath(id, ""), nil, nil)
}

func (c *Client) State(ctx context.Context, id int64) (runtime.State, error) {
	var out agentapi.StateResponse
	if err := c.call(ctx, http.MethodGet, deploymentPath(id, "/state"), nil, &out); err != nil {
		return "", err
	}
	switch st := runtime.State(out.State); st {
	case runtime.StateRunning, runtime.StateNotRunning, runtime.StateMissing:
		return st, nil
	default:
		return "", fmt.Errorf("docker agent reported unknown state %q", out.State)
	}
}

func (c *Client) Logs(ctx context.Context, id int64, tail int) (string, error) {
	var out bytes.Buffer
	path := deploymentPath(id, "/logs") + "?" + url.Values{"tail": {strconv.Itoa(tail)}}.Encode()
	if err := c.call(ctx, http.MethodGet, path, nil, &out); err != nil {
		return "", err
	}
	return out.String(), nil
}

// Health asks the agent for its version and Runtime. Oblak can use it to check
// a freshly provisioned Docker host before deploying to it.
func (c *Client) Health(ctx context.Context) (agentapi.Health, error) {
	var out agentapi.Health
	err := c.call(ctx, http.MethodGet, "/v1/health", nil, &out)
	return out, err
}

// call sends one request. out may be nil (no body expected), a *bytes.Buffer
// (raw body) or a pointer to decode JSON into.
func (c *Client) call(ctx context.Context, method, path string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, ErrCertMismatch) {
			return ErrCertMismatch
		}
		return fmt.Errorf("docker agent unreachable: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return responseError(resp)
	}
	switch o := out.(type) {
	case nil:
		return nil
	case *bytes.Buffer:
		_, err := io.Copy(o, io.LimitReader(resp.Body, 16<<20))
		return err
	default:
		return json.NewDecoder(resp.Body).Decode(o)
	}
}

// responseError turns an error response back into the error the Runtime
// interface promises: ErrMissing stays ErrMissing.
func responseError(resp *http.Response) error {
	var e agentapi.ErrorResponse
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e)
	switch {
	case e.Error.Code == agentapi.CodeMissing:
		return runtime.ErrMissing
	case e.Error.Message != "":
		return fmt.Errorf("docker agent: %s", e.Error.Message)
	default:
		return fmt.Errorf("docker agent: unexpected status %s", resp.Status)
	}
}

func deploymentPath(id int64, suffix string) string {
	return "/v1/deployments/" + strconv.FormatInt(id, 10) + suffix
}
