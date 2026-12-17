# The Docker agent mirrors the Runtime interface over pinned TLS

Every Docker host (ADR-0006) runs a small program, the Docker agent (`cmd/oblak-agent`), that runs Deployments on that VM's own Docker engine. Oblak talks to it through `runtime/agent`, a third implementation of the Runtime interface (ADR-0002), so the deployments package doesn't change at all.

The agent's API is the Runtime interface over HTTP, one endpoint per method, keyed by Deployment id (the contract is in `internal/agentapi`). Inside, the agent uses the same `runtime/docker` code Oblak used to run locally. The agent knows nothing about Users, Projects or Plans and stores nothing: Docker's container labels are its state.

## Authentication and transport

- **Oblak to agent:** a random bearer token per Docker host. Oblak generates it, stores it, and writes it to `/etc/oblak-agent/token` on the VM through the Proxmox guest agent.
- **Agent to Oblak:** on its first start, the agent creates a self-signed certificate. Oblak reads that certificate through the guest agent and from then on accepts a TLS connection to that Docker host only if the server presents exactly that certificate (its SHA-256 fingerprint is stored with the Docker host).

Both secrets travel through the hypervisor's guest agent channel, not the network, so another tenant on the same VLAN can neither read the token nor slip in its own certificate.

## Considered Options

- **Plain HTTP on the tenant VLAN, token only:** every tenant shares that VLAN, so a malicious VM could intercept traffic (e.g. ARP spoofing) and steal another host's token, which is root on that User's VM.
- **The platform's wildcard certificate on every VM:** the User controls the VM, so they'd get the private key and could impersonate any name under the domain, including Oblak's login page.
- **A private CA (e.g. step-ca) issuing short-lived certificates:** correct at scale, but one more service to run, and renewals to get right, for no extra safety at our size.
- **An agent API by stack name with its own job tracking:** the earlier sketch. Names, Projects and job state belong to Oblak; mirroring the Runtime interface keeps the agent dumb and lets Oblak's existing Deployment logic, locks and status sync work unchanged.

## Consequences

- The certificate is valid for 20 years: nothing validates it against a CA, so expiry would only add a renewal chore. If a VM is rebuilt, its new certificate is read again during provisioning.
- Calls are synchronous, including Deploy (which can take minutes for an image pull); Oblak already runs Deploy in a background job with a deadline.
- `runtime.ErrMissing` crosses the wire as `404` with code `missing`, so start and stop logic can still tell "doesn't exist" from "broken".
- The agent runs as root (it drives the Docker socket, which is root-equivalent). That is acceptable only because the VM belongs to one User.
- The agent listens on port 7070 on all of the VM's interfaces; the tenant VLAN's firewall must allow that port only from Oblak.
