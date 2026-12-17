# Oblak

Oblak is a small self-hosted cloud panel. Users deploy containerized apps through a web UI, and the apps run on the machine that hosts the panel. It is a demo of a simple, Slovenian-language alternative to large cloud providers.

## Language

### People

**User**:
A person with an account who owns Projects and their Deployments.
_Avoid_: Customer, client, account, tenant

**Admin**:
A User with a special role who can see and manage every User's Projects and Deployments.
_Avoid_: Superuser, operator

### Workloads

**Project**:
A named group of Deployments owned by one User.
_Avoid_: Workspace, app, namespace

**Deployment**:
One unit of a User's software inside a Project, created from a single Source and run on one of the User's Docker hosts (ADR-0008). Deployments from before Docker hosts run on Oblak's own machine ("local").
_Avoid_: Service, instance, container, app

**Source**:
What a Deployment is created from: either an **Image** (a Docker image reference with port and environment variables) or a **Compose file** (a pasted docker-compose definition).
_Avoid_: Template, spec, artifact

**Status**:
The lifecycle state of a Deployment: pending, running, stopped or failed.
_Avoid_: State, health

**Docker host**:
A dedicated virtual machine that belongs to one User and runs their Deployments' containers. Oblak creates it on Proxmox from a template, and its Plan sets the machine's size. The User sees that it is their own machine and chooses, for each new Deployment, whether it goes on an existing Docker host or a new one (ADR-0006).
_Avoid_: VM, server, machine, node, instance

**Docker agent**:
The small program on every Docker host that runs Deployments on that host's own Docker engine, on Oblak's behalf. Oblak reaches it over TLS and trusts only the certificate it recorded during provisioning (ADR-0007). Users never see it.
_Avoid_: Daemon, worker, node agent

**Host status**:
The lifecycle state of a Docker host: provisioning, running, stopped, failed or deleting.
_Avoid_: State, health

### Pricing

**Plan**:
A named, fixed-price size tier (e.g. "Mini, 5 €/month") chosen for each Deployment, or for each Docker host, where it sets the machine's CPU cores, memory and disk. The two are separate lists for now; once Deployments run on Docker hosts, only host Plans remain (ADR-0006). It is shown only for display; no money moves.
_Avoid_: Tier, package, SKU, subscription

**Monthly cost**:
The estimated sum of the Plan prices of a User's running Deployments and running Docker hosts. Stopped and failed ones don't count. Display only.
_Avoid_: Bill, invoice, spend

## Slovenian UI terms

The UI is in Slovenian. Always use these translations:

| Term | In the UI |
|---|---|
| User | uporabnik; a User's account is a **uporabniški račun**, never a bare "račun" (which also means invoice) |
| Admin | skrbnik |
| Project | projekt |
| Deployment | namestitev |
| Source | vir: **slika** (Image) or **Compose datoteka** (Compose file) |
| Status | stanje: **v pripravi** (pending), **deluje** (running), **ustavljena** (stopped), **napaka** (failed) |
| Docker host | **Docker strežnik** (masculine: ustvarjen, ustavljen) |
| Host status | stanje: **v pripravi** (provisioning), **deluje** (running), **ustavljen** (stopped), **napaka** (failed), **v brisanju** (deleting) |
| Plan | paket |
| Monthly cost | ocenjen mesečni strošek |
