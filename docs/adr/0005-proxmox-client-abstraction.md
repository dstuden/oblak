# Proxmox is reached through a Client interface

Oblak provisions and manages VMs only through the `proxmox.Client` interface (`backend/internal/proxmox`), never through HTTP directly. This is the same idea as the Runtime interface (ADR-0002), applied to Proxmox: the code that provisions VMs can be developed, tested and demoed without a Proxmox host, and the real API stays an implementation detail.

The interface covers only the endpoints Oblak uses, not the whole Proxmox API. Oblak runs on a single Proxmox node, so the node name is part of a client's configuration, not of each call.

## Considered Options

- **A generic Proxmox mock server** (e.g. the community proxmox-sdk mock): it stores and returns data, but doesn't behave like Proxmox. It has no tasks that take time, no locks and no guest agent that starts after boot. That behaviour is exactly what the provisioning code has to handle, so we fake it ourselves.
- **Testing only against the real host**: slow, needs the homelab to be reachable, and can't produce failures on demand.

## Consequences

- `proxmox/fake` imitates the behaviour Oblak depends on: every change is a task that takes `TaskDelay`, the VM is locked until it ends, the guest agent answers only after `BootDelay`, cloud-init applies on the next boot, and a failed clone leaves no VM behind. Its clock can be replaced, so tests control time.
- Demo tricks, by VM name: `fail` makes the clone fail, `noagent` makes the guest agent never answer, `nodhcp` leaves the VM without an IPv4 address.
- Calls that change a VM return a task id and don't wait. Callers wait with `proxmox.WaitTask` and `proxmox.WaitAgent`, always with a context deadline.
- The real HTTP client (`proxmox/pve`) must return the same sentinel errors (`ErrNotFound`, `ErrLocked`, ...) so callers behave the same against both. ADR-0009 describes it.
