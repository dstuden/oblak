# Deployments are run through a Runtime interface

The domain logic (`internal/deployments`) never talks to Docker directly. It depends on a small `Runtime` interface (deploy, start, stop, remove, status, logs) with two implementations: `FakeRuntime` (in-memory, for UI development, tests, and as a fallback in the demo) and `DockerRuntime` (real containers on localhost). A config flag picks one. This let us build the full UI before any Docker code existed, and it is the extension point for future kinds of workloads (e.g. VMs) without touching the domain or API layers.

## Consequences

- Image Sources use the Docker Go SDK; Compose-file Sources call the `docker compose` CLI (`-p oblak-<id>`), because the Go compose library is heavy. Both hide behind the same interface.
- Every container carries the label `oblak.deployment=<id>`. The status sync and cleanup look containers up by this label, never by name.
- The database stores Status, and a background sync (~10 s) reconciles it with the Runtime, so containers that crash or are stopped by hand show up correctly.
