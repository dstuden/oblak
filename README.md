# Oblak

**Oblak** ("cloud" in Slovenian) is a small, self-hosted cloud panel: a lightweight, Slovenian-language take on the "deploy a container in a few clicks" part of AWS. Users sign up, create Projects and deploy Docker images or `docker-compose` files from a web UI. Apps run on the machine that hosts Oblak, and each one is reachable at `http://localhost:<port>`.

It's a student demo project, not a production cloud. The original project idea (in Slovenian) is in [`docs/IDEA.md`](docs/IDEA.md).

> **Status:** Image Deployments run as real Docker containers. Compose files, the Admin overview and polish are next. See the milestones in [`docs/PLAN.md`](docs/PLAN.md#build-order-milestones).

## Features (MVP)

- Register / log in; one seeded **Admin** who sees everything
- **Projects** that group your Deployments
- **Deployments** from a Docker **Image** (image, port, env vars) or a pasted **Compose file**
- Live **Status** (pending / running / stopped / failed), logs, start / stop / restart / delete
- Fixed-price **Plans** (Mini / Standard / Pro) with CPU and memory limits and a monthly cost estimate (display only, no payments)
- UI in Slovenian

Out of scope for the MVP: VMs, Kubernetes, teams/roles, real billing, support tickets, editing Deployments.

## Architecture

```
┌──────────────────────┐   HTTP/JSON    ┌──────────────────────────────────────────────┐
│ React + Vite + TS    │ ─────────────► │ Go backend (single binary, embeds the UI)    │
│ Mantine, TanStack    │   /api/...     │                                              │
│ Query (polls ~3 s)   │                │  api ──► deployments (domain logic)          │
└──────────────────────┘                │              │               │               │
                                        │        Store interface  Runtime interface    │
                                        │              │               │               │
                                        │          SQLite      FakeRuntime │ DockerRuntime
                                        └──────────────────────────────────┼───────────┘
                                                                           ▼
                                                              Docker on localhost
                                                       (SDK for images, `docker compose` CLI)
```

- The domain logic never talks to Docker directly; it goes through the `Runtime` interface ([ADR-0002](docs/adr/0002-runtime-abstraction.md)).
- `FakeRuntime` lets you develop and demo without Docker.
- The whole platform ships as one binary with SQLite ([ADR-0001](docs/adr/0001-go-sqlite-single-binary.md)).

## Getting started

### Prerequisites

- Go 1.22+
- Node.js 20+
- Docker with the Compose plugin (optional: without it, use `OBLAK_RUNTIME=fake`)

### Development

```sh
make install  # once: installs frontend dependencies
make dev      # Go API on :8080 + Vite dev server (proxies /api) on :5173
make test         # go vet + Go tests (no Docker needed)
make test-docker  # integration tests against your local Docker engine
make help         # list all tasks
```

### Demo build

```sh
make build    # builds the frontend, embeds it, produces ./oblak
./oblak       # open http://localhost:8080
```

The Docker agent that runs on every Docker host is a separate binary for Linux VMs: `make build-agent` produces `./oblak-agent` (see [deploy/README.md](deploy/README.md) and [ADR-0007](docs/adr/0007-docker-agent-protocol.md)).

### Configuration

| Variable | Default | Description |
|---|---|---|
| `OBLAK_ADDR` | `127.0.0.1:8080` | HTTP listen address (local only, see below) |
| `OBLAK_DB` | `oblak.db` | SQLite file path |
| `OBLAK_RUNTIME` | `docker` | `docker` or `fake` (falls back to `fake` if Docker is unreachable) |
| `OBLAK_ADMIN_EMAIL` | `admin@oblak.local` | Admin seeded on first start |
| `OBLAK_ADMIN_PASSWORD` | `admin` | Change this for anything but local dev |
| `OBLAK_PROXMOX` | `fake` | Proxmox client for Docker hosts. Only `fake` exists so far: hosts are simulated in memory and vanish when Oblak restarts ([ADR-0005](docs/adr/0005-proxmox-client-abstraction.md)) |
| `OBLAK_PROXMOX_TEMPLATE` | `9001` | VM id of the Docker host template |
| `OBLAK_PROXMOX_POOL` | `oblak` | Proxmox resource pool for Oblak's VMs |
| `OBLAK_PROXMOX_BRIDGE` | `vmbr0` | Network bridge for the VMs |
| `OBLAK_PROXMOX_VLAN` | `0` | VLAN tag of the tenant network; `0` = untagged |

### Demo tips

- **Pull images before the demo** (`docker pull nginx:alpine`). Oblak pulls an image only if it isn't on the machine yet, so a first pull on slow Wi-Fi can leave a Deployment in "v pripravi" for minutes. Already-present images start in about a second.
- **No Docker?** Run `OBLAK_RUNTIME=fake ./oblak`. Everything works, but nothing really runs, and the header shows a "testni način" badge. Oblak also falls back to this automatically when Docker isn't reachable.
- **Showing a failure:** an image that doesn't exist (e.g. `oblak-test/nope:1`) fails with Docker's error message. In fake mode, any image name containing `fail` does the same.
- **Docker hosts in fake mode:** creating one takes about 20 seconds (simulated clone, boot and guest agent). A name containing `fail` makes provisioning fail; `noagent` makes it time out waiting for the guest agent.
- **Showing crash detection:** `docker kill oblak-<id>` and, within about 10 s, the Deployment turns to "napaka".
- **Everything is local-only.** The panel and Deployments (ports 20000–20999) listen on `127.0.0.1`, so nothing is reachable from other machines, even on shared Wi-Fi ([ADR-0004](docs/adr/0004-local-only.md)). Containers are named `oblak-<id>` and labelled `oblak.deployment=<id>`.

## Repository layout

```
backend/       Go: cmd/oblak + internal/{api, auth, config, deployments, hosts, plans, proxmox, runtime, store, web}
               cmd/oblak-agent + internal/{agentapi, agentserver}: the Docker agent on each Docker host
frontend/      React app
deploy/        Docker host template: agent systemd unit and how to build the template
docs/
  PLAN.md      implementation plan, data model, API, milestones
  adr/         architecture decision records
  IDEA.md      original project proposal (Slovenian)
GLOSSARY.md    domain vocabulary — read this first
```

## Contributing

1. Read [`GLOSSARY.md`](GLOSSARY.md) and use its terms in code and UI (Deployment, not "service" or "container").
2. Check [`docs/PLAN.md`](docs/PLAN.md) for the API contract and where things live.
3. If you make a decision that's hard to reverse, add an ADR in [`docs/adr/`](docs/adr/).
4. Want a new kind of workload (e.g. VMs)? Add a new `Runtime` implementation; the domain and API layers shouldn't need to change.
