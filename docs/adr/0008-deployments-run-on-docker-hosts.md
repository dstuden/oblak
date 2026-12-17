# Deployments run on Docker hosts, published on the host's address

A Deployment runs on one of its User's Docker hosts (ADR-0006). When creating it, the User picks an existing Docker host or creates a new one in the same step; with a new one, the deploy waits until the host is provisioned. Oblak's `runtime/routing` looks up each Deployment's Docker host and sends the call there: to the Docker agent (ADR-0007), or, while Proxmox is faked, to an in-memory fake runtime per host. The deployments package is unchanged in how it talks to its Runtime.

On a Docker host, the agent publishes ports on the VM's own network (`0.0.0.0`), so an app is reachable at `http://<host IP>:<port>` from wherever the tenant VLAN's firewall allows. This replaces ADR-0004's loopback-only rule **for Docker hosts**: there, the VM belongs to one User and the network boundary is the VLAN firewall, not the loopback interface. Oblak's own machine stays local-only.

## Considered Options

- **Keep loopback-only on the VMs, reach apps through SSH tunnels:** private, but nobody can show a hosted app to anyone, which is the point of a hosting platform.
- **An edge reverse proxy with the wildcard certificate** (`https://<app>.<domain>`): the end goal, but it needs DNS, routing rules and certificate renewal of its own. It comes later and builds on this: the proxy will reach Deployments on the host's address, and the VLAN firewall can then allow the ports only from the proxy.
- **Host choice hidden from the User** (Oblak picks or creates hosts by itself): simpler forms, but the User couldn't see what they pay for or share one host between Projects.

## Consequences

- A Deployment on a Docker host has no Plan of its own: the host's Plan is what costs money (ADR-0006). Monthly cost counts running Docker hosts plus running local Deployments.
- Local Deployments (no Docker host) keep working, with their Plan, until deleted. The API still accepts new ones for development and tests; the UI only offers Docker hosts.
- A Docker host with Deployments can't be deleted; the User removes its Deployments first. Deleting a whole account still removes everything.
- If a Docker host stops or fails, the status sync marks its running Deployments failed ("its docker host is not running"). Containers have no restart policy, so after the host is back, the User starts each Deployment again, the same way as after a crash.
- Removing a Deployment from a host that isn't running only removes it from Oblak; a container left on a stopped host goes away with the host.
- Host ports stay unique across the whole platform (20000–20999), not per host: the `UNIQUE` on `deployments.host_port` can only change by rebuilding the table. That caps the platform at 1,000 image Deployments, which is enough for now.
- While Proxmox is faked, Deployments on Docker hosts don't run real containers, even with `OBLAK_RUNTIME=docker`; local Deployments still do.
