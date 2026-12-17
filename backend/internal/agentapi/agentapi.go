// Package agentapi is the contract between Oblak and the Docker agent that
// runs on every Docker host (ADR-0007): file paths on the VM, the JSON on the
// wire, error codes, and the certificate the agent identifies itself with.
//
// Both sides import it, so they can't drift apart: the agent
// (internal/agentserver, cmd/oblak-agent) and Oblak's client
// (internal/runtime/agent). It uses only the standard library.
//
// The API mirrors runtime.Runtime one endpoint per method, under /v1:
//
//	PUT    /v1/deployments/{id}         Deploy; body: Spec        -> 204
//	POST   /v1/deployments/{id}/start   Start                     -> 204, 404 missing
//	POST   /v1/deployments/{id}/stop    Stop                      -> 204, 404 missing
//	DELETE /v1/deployments/{id}         Remove                    -> 204, also if missing
//	GET    /v1/deployments/{id}/state   State                     -> 200 StateResponse
//	GET    /v1/deployments/{id}/logs    Logs; ?tail=N             -> 200 text/plain, 404 missing
//	GET    /v1/health                                             -> 200 Health
//
// Every request carries "Authorization: Bearer <token>".
package agentapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
)

// Files on the Docker host's VM.
const (
	// TokenPath holds the token Oblak authenticates with. Oblak writes it
	// through the Proxmox guest agent after the VM's first boot.
	TokenPath = "/etc/oblak-agent/token"
	// StateDir is where the agent keeps its own key and certificate.
	StateDir = "/var/lib/oblak-agent"
	// CertPath is the agent's self-signed certificate. Oblak reads it through
	// the guest agent and from then on trusts only that certificate.
	CertPath = StateDir + "/cert.pem"
	// KeyPath is the certificate's private key; it never leaves the VM.
	KeyPath = StateDir + "/key.pem"
)

// DefaultPort is the port the agent listens on.
const DefaultPort = 7070

// Spec is a runtime.Spec on the wire. The Deployment id is in the URL.
type Spec struct {
	Type          string            `json:"type"` // "image" or "compose"
	Image         string            `json:"image,omitempty"`
	ContainerPort int               `json:"containerPort,omitempty"`
	HostPort      int               `json:"hostPort,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	ComposeYAML   string            `json:"composeYaml,omitempty"`
	CPUs          float64           `json:"cpus,omitempty"`
	MemoryMB      int               `json:"memoryMb,omitempty"`
}

// StateResponse answers GET .../state. State is a runtime.State:
// "running", "not_running" or "missing".
type StateResponse struct {
	State string `json:"state"`
}

// Health answers GET /v1/health.
type Health struct {
	AgentVersion string `json:"agentVersion"`
	Runtime      string `json:"runtime"` // the agent's own Runtime: "docker", or "fake" for testing
}

// Error codes in ErrorResponse.
const (
	CodeMissing      = "missing"      // 404: the Runtime knows nothing about the Deployment
	CodeUnauthorized = "unauthorized" // 401: missing or wrong token
	CodeNotReady     = "not_ready"    // 503: no token on the VM yet
	CodeBadRequest   = "bad_request"  // 400
	CodeInternal     = "internal"     // 500: the Runtime failed; Message says how
)

// ErrorResponse is the body of every error.
type ErrorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Fingerprint is the SHA-256 of a certificate's DER bytes, as lowercase hex.
// It is what Oblak pins: it trusts an agent only if its certificate has
// exactly this fingerprint.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// FingerprintPEM returns the Fingerprint of the first certificate in PEM data,
// such as the agent's cert.pem read through the guest agent.
func FingerprintPEM(data []byte) (string, error) {
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			return "", errors.New("no certificate in PEM data")
		}
		if block.Type == "CERTIFICATE" {
			return Fingerprint(block.Bytes), nil
		}
	}
}
