# Oblak as a container image: the same single binary as `make build`.
# Usage is in compose.yaml. Build context: the repository root.

# 1. Frontend. Vite writes the build into backend/internal/web/dist (see
#    frontend/vite.config.ts), so the folder layout here mirrors the repo.
FROM node:22-alpine AS web
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

# 2. Backend, with the frontend embedded (-tags prod). SQLite is pure Go, so
#    the binary is static and needs no C toolchain.
FROM golang:1.26-alpine AS api
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=web /src/backend/internal/web/dist ./internal/web/dist
RUN CGO_ENABLED=0 go build -tags prod -trimpath -ldflags="-s -w" -o /out/oblak ./cmd/oblak

# 3. Runtime image. The docker CLI with the Compose plugin is here because
#    Compose-file Deployments call `docker compose` (milestone 6); fake mode
#    doesn't use it.
FROM alpine:3
RUN apk add --no-cache docker-cli docker-cli-compose
COPY --from=api /out/oblak /usr/local/bin/oblak

# Inside a container, Oblak must listen on all of the container's interfaces;
# compose.yaml publishes the port on the host's 127.0.0.1 only (ADR-0004).
ENV OBLAK_ADDR=0.0.0.0:8080 \
    OBLAK_DB=/data/oblak.db
VOLUME /data
EXPOSE 8080

HEALTHCHECK --interval=10s --timeout=3s --start-period=5s \
  CMD wget -qO- http://127.0.0.1:8080/api/health >/dev/null || exit 1

# Runs as root: with the Docker socket mounted (compose.docker.yaml), only
# root can use it, and access to that socket is root-equivalent anyway.
ENTRYPOINT ["oblak"]
