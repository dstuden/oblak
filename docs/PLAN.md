# Oblak: MVP implementation plan

Read [`GLOSSARY.md`](../GLOSSARY.md) first; the code uses its terms. Decisions are in [`docs/adr/`](adr/).

## Scope

**In:** Users (register/login), one Admin, Projects, Deployments from an Image or a Compose file, Status + logs, start/stop/restart/delete, hardcoded Plans with a display-only monthly cost, Slovenian UI.

**Out (shown as "kmalu" / coming soon cards at most):** VMs, Kubernetes, teams/roles, support tickets, real billing/invoices, autoscaling, editing Deployments (ADR-0003).

## Stack

| Layer    | Choice |
|----------|--------|
| Frontend | React + Vite + TypeScript, Mantine, React Router, TanStack Query |
| Backend  | Go 1.22+, `net/http` (stdlib routing), `database/sql` |
| DB       | SQLite via `modernc.org/sqlite`, one embedded `schema.sql` |
| Auth     | bcrypt + session cookie (`sessions` table) |
| Runtime  | `FakeRuntime` / `DockerRuntime` (Docker Go SDK + `docker compose` CLI) |

## Repo layout

```
backend/
  cmd/oblak/main.go         wiring: config, store, runtime, http server, embed frontend
  internal/
    config/                 env vars → Config
    store/                  SQLite implementation of the Store interface, schema.sql
    auth/                   password hashing, sessions, middleware (current user, admin check)
    plans/                  the hardcoded Plans
    deployments/            domain service: create/start/stop/restart/delete, status sync, port allocation
    runtime/                Runtime interface + fake/ + docker/
    api/                    thin HTTP handlers, JSON in/out, route table
    web/                    serves the UI; `npm run build` writes into web/dist, embedded only with `-tags prod`
frontend/
  src/
    api/                    typed fetch client + TanStack Query hooks
    pages/                  Login, Register, Projects, ProjectDetail, NewDeployment, DeploymentDetail, Admin
    components/
docs/adr/, docs/PLAN.md, GLOSSARY.md, README.md, Makefile
```

Dependency rule: `api → deployments → (Store, Runtime interfaces)`. `deployments` imports neither `store` nor `runtime/docker`, and `main.go` does the wiring.

## Data model

```
users        id, email UNIQUE, password_hash, is_admin, created_at
sessions     token_hash PK (SHA-256 of the cookie value), user_id → users, expires_at
projects     id, user_id → users, name, created_at
deployments  id, project_id → projects (ON DELETE CASCADE), name,
             source_type ('image'|'compose'),
             image, container_port, env_json,       -- image only
             compose_yaml,                          -- compose only
             host_port,                             -- image only, 20000–20999
             plan_id, status ('pending'|'running'|'stopped'|'failed'),
             error, created_at
```

## Runtime interface

See `backend/internal/runtime/runtime.go` for the full contract.

```go
type Runtime interface {
    Name() string                                              // "fake" or "docker"
    Deploy(ctx context.Context, spec Spec) error               // pull + create + start; may take minutes
    Start(ctx context.Context, id int64) error
    Stop(ctx context.Context, id int64) error
    Remove(ctx context.Context, id int64) error                // idempotent
    State(ctx context.Context, id int64) (State, error)        // running | not_running | missing
    Logs(ctx context.Context, id int64, tail int) (string, error)
}
```

- A Runtime reports only whether something is running. The domain decides `stopped` vs `failed`, because it knows whether the User asked for the stop.
- Every container gets the label `oblak.deployment=<id>`; compose projects are named `oblak-<id>`.
- Image Deployments get CPU/memory limits from their Plan; Compose Deployments don't (display only).
- DockerRuntime uses the official SDK (`github.com/moby/moby/client`). It **pulls an image only if it's missing** (offline demos, no rate limits; `:latest` doesn't auto-update), sets **no restart policy** (a dead container stays dead so the status sync reports `failed`), and publishes the host port on **127.0.0.1 only** (ADR-0004).
- The backend selects the Runtime with `OBLAK_RUNTIME=fake|docker` (default `docker`; if Docker can't be reached, log a warning and use `fake`).
- FakeRuntime demo trick: an image whose name contains `fail` fails to deploy.

## Behaviour

- **Create** stores the Deployment as `pending` and returns 201. A background job runs `Runtime.Deploy`, then sets the status to `running` or `failed` (with `error`).
- **Actions**: Stop works on `running`. Start works on `stopped`; on `failed` it **redeploys** from scratch in the background (back to `pending`). Restart = stop + start. Anything else is a no-op.
- **Per-Deployment lock**: a background deploy holds it; actions `TryLock` it and answer **409 busy** if it's taken (e.g. stopping while still deploying); the status sync skips locked Deployments. This prevents a user action and the sync from overwriting each other.
- **Status sync**: every 10 s, for `running`/`stopped` Deployments, compare with `Runtime.State`: expected running but not running → `failed`; missing → `failed`; stopped but running → `running`.
- **Restarts of Oblak**: shutdown cancels in-flight deploys; at startup, anything still `pending` becomes `failed` ("interrupted").
- **Host port**: the lowest free port in 20000–20999 that no Deployment in the database uses. If the bind fails at runtime, the status becomes `failed`.
- **Delete Project**: `projects.Service` calls its `Teardown` hook (implemented by `deployments.Service`) to remove every Deployment's containers, then deletes the rows. 409 if a Deployment is mid-deploy. The UI confirms with a list of what will be removed.
- **Ownership**: every query is scoped to the current User; an Admin bypasses the scope.
- **Monthly cost**: the sum of the Plan prices of the User's `running` Deployments. Shown on the profile page.
- **Delete User**: `auth.Service` checks the password, calls its `UserTeardown` hook (`projects.Service`), which deletes each Project through the same teardown as a normal Project delete. The Admin can't be deleted.
- **UI routes**: public `/` (landing), `/pricing`, `/docs` (viewable logged in or out); `/login`, `/register`; logged in: `/projects`, `/projects/:id`, `/projects/:id/deployments/new`, `/deployments/:id`, `/profile`.

## API (JSON, all under `/api`)

| Method | Path | Notes |
|---|---|---|
| POST | `/auth/register` | `{email, password}` |
| POST | `/auth/login` | sets session cookie |
| POST | `/auth/logout` | |
| GET  | `/auth/me` | `{id, email, isAdmin, createdAt}` |
| GET  | `/users/me` | the User + `usage: {projects, deployments, running, monthlyCostEurCents}` |
| DELETE | `/users/me` | `{password}`; deletes the User, their Projects and Deployments (containers too). 403 wrong password / Admin |
| GET  | `/plans` | hardcoded list; **public** (the pricing page shows it to visitors) |
| GET  | `/projects` | own projects (+ monthly cost) |
| POST | `/projects` | `{name}` |
| GET  | `/projects/{id}` | project + its deployments |
| DELETE | `/projects/{id}` | cascades |
| POST | `/projects/{id}/deployments` | `{name, source: {type:"image", image, containerPort, env} \| {type:"compose", composeYaml}}` plus where it runs: `hostId` (existing Docker host) or `newHost: {name, planId}`; with neither, `planId` makes a local Deployment (ADR-0008) |
| GET  | `/deployments/{id}` | includes status, error, url |
| POST | `/deployments/{id}/start` \| `/stop` \| `/restart` | |
| DELETE | `/deployments/{id}` | |
| GET  | `/deployments/{id}/logs?tail=200` | plain text |
| GET  | `/admin/overview` | all users, all deployments, total "revenue" |
| GET  | `/host-plans` | hardcoded host Plans (VM sizes); **public** |
| GET  | `/hosts` | own Docker hosts (ADR-0006) |
| POST | `/hosts` | `{name, planId}`; 201, `provisioning`; the VM is created in the background |
| GET  | `/hosts/{id}` | status, error, ip; never the Proxmox VM id or the agent token |
| GET  | `/hosts/{id}/deployments` | Deployments on that Docker host (ADR-0008) |
| POST | `/hosts/{id}/start` \| `/stop` \| `/reboot` | start on `failed` provisions again from scratch; 502 if Proxmox doesn't carry the action out |
| DELETE | `/hosts/{id}` | 202, `deleting`; 404 once the VM is gone; 409 while Deployments run on it |

Errors: `{ "error": "message" }` with an appropriate status code.

## Config (env vars)

`OBLAK_ADDR` (`127.0.0.1:8080`), `OBLAK_DB` (`oblak.db`), `OBLAK_RUNTIME` (`docker`), `OBLAK_ADMIN_EMAIL` / `OBLAK_ADMIN_PASSWORD` (default `admin@oblak.local` / `admin`, logged as a warning).

## Build order (milestones)

Each milestone ends in something runnable.

1. **Skeleton**: repo layout, Go module, Vite app, Makefile (`make dev`, `make build`, `make test`), Go embeds `frontend/dist`, `/api/health`.
2. **Auth**: schema, store, register/login/logout/me, Admin seeding, Login/Register pages, protected routes.
3. **Projects**: CRUD API + Projects list/detail pages.
4. **Deployments on FakeRuntime**, in two parts:
   - **4a. Backend**: Plans, Runtime interface, FakeRuntime, domain service (create/actions/logs/status sync/teardown), store, API.
   - **4b. UI**: Deployment list on the Project page, New Deployment form (Image tab), Deployment detail with polling, logs and actions. *The whole product is now demoable end to end.*
5. **DockerRuntime (Image)**: Docker SDK, labels, port mapping, Plan limits, status sync loop, opt-in integration test (`go test -tags docker`).
6. **Compose Sources**: `docker compose -p oblak-<id>` up/stop/down/ps/logs, Compose tab in the form (textarea). Reject keys that escape the container (`privileged`, host network/pid/ipc, `cap_add`, `devices`, `security_opt`, host-path volumes) and force published ports onto `127.0.0.1` (ADR-0004).
7. **Admin + cost**: monthly cost on dashboard, Admin overview page.
8. **Polish & docs**: Slovenian copy pass, empty/error states, README with run instructions + architecture diagram, "coming soon" cards for VMs/Kubernetes.

## Testing

- `deployments` service: unit tests with `FakeRuntime` + a SQLite database in a temp directory.
- `api`: a few `httptest` tests for auth and ownership (a user can't see someone else's Project).
- `runtime/docker`: integration test behind the `docker` build tag.
- No frontend tests in the MVP.

## How to extend (for teammates)

- **New kind of workload** (e.g. VM): add a `source_type`, a Runtime implementation, and a form tab. The domain and API stay the same.
- **New Plan**: edit `internal/plans`.
- **New term**: add it to `GLOSSARY.md` before naming things in code.
