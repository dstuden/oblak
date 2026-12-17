-- Oblak database schema. Applied on every start, so every statement must be
-- idempotent (CREATE ... IF NOT EXISTS). Times are Unix seconds.

CREATE TABLE IF NOT EXISTS users (
    id            INTEGER PRIMARY KEY,
    email         TEXT    NOT NULL UNIQUE,
    password_hash TEXT    NOT NULL,
    is_admin      INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL
);

-- token_hash is the SHA-256 of the session cookie value, never the value itself.
CREATE TABLE IF NOT EXISTS sessions (
    token_hash TEXT    PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS projects (
    id         INTEGER PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE (user_id, name)
);

-- Image Deployments use image/container_port/env_json/host_port;
-- Compose Deployments use compose_yaml. Unused columns keep their defaults.
CREATE TABLE IF NOT EXISTS deployments (
    id             INTEGER PRIMARY KEY,
    project_id     INTEGER NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name           TEXT    NOT NULL,
    source_type    TEXT    NOT NULL CHECK (source_type IN ('image', 'compose')),
    image          TEXT    NOT NULL DEFAULT '',
    container_port INTEGER NOT NULL DEFAULT 0,
    env_json       TEXT    NOT NULL DEFAULT '{}',
    compose_yaml   TEXT    NOT NULL DEFAULT '',
    host_port      INTEGER UNIQUE, -- NULL for Compose Deployments; unique platform-wide (ADR-0008)
    host_id        INTEGER REFERENCES hosts (id), -- NULL for local Deployments; added later, see store.migrate
    plan_id        TEXT    NOT NULL, -- '' on a Docker host: the host's Plan applies
    status         TEXT    NOT NULL CHECK (status IN ('pending', 'running', 'stopped', 'failed')),
    error          TEXT    NOT NULL DEFAULT '',
    created_at     INTEGER NOT NULL,
    UNIQUE (project_id, name)
);

-- Docker hosts: one User's dedicated VMs (ADR-0006). vmid is NULL until
-- provisioning takes a Proxmox VM id. agent_token is plain text for now.
-- agent_cert_sha256 is the pinned Docker agent certificate (ADR-0007); it was
-- added after the table, so store.migrate adds it to older databases.
CREATE TABLE IF NOT EXISTS hosts (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name        TEXT    NOT NULL,
    plan_id     TEXT    NOT NULL,
    status      TEXT    NOT NULL CHECK (status IN ('provisioning', 'running', 'stopped', 'failed', 'deleting')),
    error       TEXT    NOT NULL DEFAULT '',
    vmid        INTEGER UNIQUE,
    ip          TEXT    NOT NULL DEFAULT '',
    agent_token TEXT    NOT NULL DEFAULT '',
    agent_cert_sha256 TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    UNIQUE (user_id, name)
);
