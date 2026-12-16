# Docker hosts are dedicated VMs

Every User's containers will run on their own Docker hosts: virtual machines that Oblak creates on Proxmox (through the `proxmox.Client` of ADR-0005), one VM per Docker host, never shared between Users. The User sees their Docker hosts and chooses, for each new Deployment, whether it goes on an existing one or a new one.

This replaces running every User's containers on the one Docker engine of the machine that hosts Oblak. A shared engine means shared root: anyone who can start a container with `privileged: true` or a host bind mount owns the machine, including every other User's containers. Filtering compose files only narrows that risk. Separate VMs put the boundary where the hypervisor already enforces it, which is also how large providers separate customers.

## Considered Options

- **One shared Docker engine, with filtered compose files** (the MVP): simplest, but the filter is the only thing between Users, and every new Docker feature is a new way around it.
- **One shared Kubernetes cluster with a namespace per User**: namespaces separate teams that trust each other, not strangers.
- **A hidden VM per User**: the same isolation, but the User can't see or size their machine, and the cost of a new VM would be invisible.

## Consequences

- A Docker host's Plan is the VM's size (CPU cores, memory, disk). For now Docker hosts have their own Plan list and Deployments keep theirs; when Deployments move onto Docker hosts, the Deployment Plans go away.
- Monthly cost adds the Plan prices of running Docker hosts.
- Provisioning takes minutes, so it runs as a background job: clone the template, set size and network, start it, wait for the guest agent, read its IP and write the Docker agent's token into it. A job that fails deletes the half-built VM; a job interrupted by a restart leaves the VM id in the database, so retrying or deleting the Docker host cleans it up.
- The VM's Proxmox name is `oblak-h<id>-<name>` (DNS-safe). Proxmox VM ids never leave the backend.
- The agent token is stored in plain text for now. It must be encrypted at rest before Oblak manages real Docker hosts.
- Next: the Docker agent on each host, and a routing Runtime that sends each Deployment's calls to its Docker host's agent. ADR-0004 (local-only) needs a successor then, because Deployments will be published on the Docker host, not on loopback.
