SHELL := /bin/bash
.DEFAULT_GOAL := help

# Load .env (created from .env.example on first run) and export it to recipes.
-include .env
export

BIN      := $(CURDIR)/bin
# Long-running services (one Docker image each). They arrive from M3/M4 on.
SERVICES :=
COMPOSE  := docker compose
svc      ?= jobradar

# Pinned dev tool versions (installed into ./bin by `make tools`).
GOLANGCI_LINT_VERSION := v2.15.0
AIR_VERSION           := v1.67.4
MIGRATE_VERSION       := v4.20.1
GOVULNCHECK_VERSION   := latest
SQLC_VERSION          := v1.31.1

##@ Setup

.env:
	cp .env.example .env

.PHONY: setup
setup: .env tools ## First-time setup: create .env and install dev tools

.PHONY: tools
tools: ## Install pinned dev tools into ./bin
	GOBIN=$(BIN) go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	GOBIN=$(BIN) go install github.com/air-verse/air@$(AIR_VERSION)
	GOBIN=$(BIN) go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@$(MIGRATE_VERSION)
	GOBIN=$(BIN) go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	GOBIN=$(BIN) go install github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION)

##@ Infrastructure (Postgres, Redis, NATS)

.PHONY: up
up: .env ## Start Postgres, Redis and NATS, wait until healthy
	$(COMPOSE) up -d --wait

.PHONY: down
down: ## Stop all containers (keeps data)
	$(COMPOSE) --profile '*' down

.PHONY: nuke
nuke: ## Stop all containers AND delete all data volumes
	$(COMPOSE) --profile '*' down -v

.PHONY: ps
ps: ## Show container status
	$(COMPOSE) --profile '*' ps

.PHONY: logs
logs: ## Follow logs (all, or one: make logs svc=nats)
	$(COMPOSE) --profile '*' logs -f --tail=100 $(if $(filter command line,$(origin svc)),$(svc))

.PHONY: ui
ui: .env ## Start pgweb :8081 and nats-box; print UI links
	$(COMPOSE) --profile tools up -d --wait
	@echo "pgweb         -> http://localhost:8081"
	@echo "NATS monitor  -> http://localhost:$(NATS_MONITOR_PORT)/jsz?streams=1"

.PHONY: psql
psql: ## Open psql inside the Postgres container
	$(COMPOSE) exec postgres psql -U $(POSTGRES_USER) -d $(POSTGRES_DB)

.PHONY: redis-cli
redis-cli: ## Open redis-cli inside the Redis container
	$(COMPOSE) exec redis redis-cli

.PHONY: nats
nats: ## Open a shell with the `nats` CLI (try: nats stream ls)
	$(COMPOSE) --profile tools up -d --wait nats-box
	$(COMPOSE) exec nats-box sh

##@ Database migrations

.PHONY: migrate-new
migrate-new: ## Create a migration: make migrate-new name=add_filters
	@test -n "$(name)" || (echo "usage: make migrate-new name=<name>" && exit 1)
	$(BIN)/migrate create -ext sql -dir migrations -seq $(name)

.PHONY: migrate-up
migrate-up: ## Apply all pending migrations
	$(BIN)/migrate -path migrations -database "$(DATABASE_URL)" up

.PHONY: migrate-down
migrate-down: ## Roll back the last migration
	$(BIN)/migrate -path migrations -database "$(DATABASE_URL)" down 1

.PHONY: migrate-version
migrate-version: ## Show current migration version
	$(BIN)/migrate -path migrations -database "$(DATABASE_URL)" version

.PHONY: migrate-force
migrate-force: ## Fix a dirty migration state: make migrate-force v=1
	@test -n "$(v)" || (echo "usage: make migrate-force v=<version>" && exit 1)
	$(BIN)/migrate -path migrations -database "$(DATABASE_URL)" force $(v)

##@ Go development

.PHONY: sqlc
sqlc: ## Generate Go from queries/*.sql into internal/store/db
	$(BIN)/sqlc generate

.PHONY: sqlc-check
sqlc-check: ## Fail if generated sqlc code is out of date
	$(BIN)/sqlc generate
	git diff --exit-code -- internal/store/db

.PHONY: run
run: ## Run a command on your machine: make run svc=jobradar args="sources import configs/companies.yaml"
	go run ./cmd/$(svc) $(args)

.PHONY: dev
dev: ## Run a service with hot reload: make dev svc=<service>
	$(BIN)/air -c .air.toml --build.cmd "go build -o ./tmp/$(svc) ./cmd/$(svc)" --build.entrypoint "./tmp/$(svc)"

.PHONY: build
build: ## Build every command in cmd/ into ./bin
	@for d in cmd/*/; do s=$$(basename $$d); echo "build $$s"; go build -o $(BIN)/$$s ./cmd/$$s || exit 1; done

.PHONY: test
test: ## Run unit tests with the race detector (no infrastructure needed)
	go test -race -count=1 ./...

.PHONY: test-integration
test-integration: ## Run unit + integration tests against the compose Postgres (make up first)
	go test -race -count=1 -tags integration ./...

.PHONY: cover
cover: ## Run tests and open an HTML coverage report
	go test -race -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out

.PHONY: lint
lint: ## Run golangci-lint
	$(BIN)/golangci-lint run ./...

.PHONY: fmt
fmt: ## Format code (gofumpt + goimports)
	$(BIN)/golangci-lint fmt ./...

.PHONY: vuln
vuln: ## Check dependencies for known vulnerabilities
	$(BIN)/govulncheck ./...

.PHONY: tidy
tidy: ## go mod tidy
	go mod tidy

.PHONY: check
check: fmt lint test ## fmt + lint + test (run before every commit)

##@ Data

.PHONY: import-sources
import-sources: ## Import configs/companies.yaml into companies + sources (idempotent)
	go run ./cmd/jobradar sources import configs/companies.yaml

.PHONY: probe
probe: ## Check a job board before adding it: make probe ats=greenhouse token=stripe
	@./scripts/probe-board.sh $(ats) $(token)

##@ Docker images (full stack in containers)

.PHONY: docker-build
docker-build: ## Build an image per service (job-radar/<svc>:dev)
	@test -n "$(SERVICES)" || (echo "no services yet (they arrive in M3/M4)" && exit 1)
	@for s in $(SERVICES); do \
		docker build -f deploy/docker/Dockerfile --build-arg SERVICE=$$s -t job-radar/$$s:dev . || exit 1; \
	done

.PHONY: app-up
app-up: .env ## Build and run infra + all Go services in containers
	$(COMPOSE) --profile app up -d --build --wait

##@ Help

.PHONY: help
help: ## Show this help
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage: make \033[36m<target>\033[0m\n"} \
		/^[a-zA-Z_-]+:.*?##/ { printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2 } \
		/^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) }' $(MAKEFILE_LIST)
