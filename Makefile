# Oblak — common tasks. Run `make help` for a list.

.PHONY: help install dev dev-api dev-web build test test-docker clean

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

test: ## Run backend tests
	cd backend && go vet ./... && go test ./...

test-docker: ## Run integration tests against the local Docker engine
	cd backend && go test -tags docker -count=1 ./internal/runtime/docker/

clean: ## Remove build output
	rm -rf oblak backend/internal/web/dist
