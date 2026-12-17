# Oblak — common tasks. Run `make help` for a list.

.PHONY: help install dev dev-api dev-web build build-agent test test-docker clean

help: ## Show this help
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "  %-10s %s\n", $$1, $$2}'

install: ## Install frontend dependencies
	cd frontend && npm ci

dev: ## Run API (:8080) and Vite dev server (:5173) together
	$(MAKE) -j2 dev-api dev-web

dev-api: ## Run only the Go API
	cd backend && go run ./cmd/oblak

dev-web: ## Run only the Vite dev server
	cd frontend && npm run dev

build: ## Build the single ./oblak binary with the UI embedded
	cd frontend && npm run build
	cd backend && go build -tags prod -o ../oblak ./cmd/oblak

build-agent: ## Build the Docker agent for a Linux VM (./oblak-agent; GOARCH=arm64 for ARM)
	cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=$${GOARCH:-amd64} go build -trimpath \
		-ldflags "-s -w -X main.version=$$(git describe --always --dirty 2>/dev/null || echo dev)" \
		-o ../oblak-agent ./cmd/oblak-agent

test: ## Run backend tests
	cd backend && go vet ./... && go test ./...

test-docker: ## Run integration tests against the local Docker engine
	cd backend && go test -tags docker -count=1 ./internal/runtime/docker/

clean: ## Remove build output
	rm -rf oblak oblak-agent backend/internal/web/dist
