.DEFAULT_GOAL := help
.PHONY: help dev run run-postgres build test lint migrate migrate-down migrate-status docker-build docker-buildx clean

BIN_DIR ?= bin
PORT ?= 4600
APP_ENV ?= development
DATA_STORE ?= memory
GOOGLE_PLACES_API_KEY ?=
AUTH_GOOGLE_CLIENT_ID ?=
AUTH_GOOGLE_CLIENT_SECRET ?=
AUTH_GOOGLE_REDIRECT_URL ?= http://localhost:4600/api/auth/google/callback
AUTH_GOOGLE_ALLOWED_EMAILS ?=
AUTH_GOOGLE_ALLOWED_DOMAINS ?=
AUTH_SESSION_TTL ?= 2160h
export DATABASE_URL

REGISTRY ?= registry.tail209cfc.ts.net
IMAGE_REPO ?= dined
PLATFORMS ?= linux/arm64/v8
TAG ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)

-include local.mk

# renovate: datasource=github-releases depName=golangci/golangci-lint
GOLANGCI_LINT_VERSION := v2.16.0

dev: ## Run local visual preview with memory storage and no database
	APP_ENV=development DATA_STORE=memory PORT=$(PORT) GOOGLE_PLACES_API_KEY="$(GOOGLE_PLACES_API_KEY)" AUTH_GOOGLE_CLIENT_ID="$(AUTH_GOOGLE_CLIENT_ID)" AUTH_GOOGLE_CLIENT_SECRET="$(AUTH_GOOGLE_CLIENT_SECRET)" AUTH_GOOGLE_REDIRECT_URL="$(AUTH_GOOGLE_REDIRECT_URL)" AUTH_GOOGLE_ALLOWED_EMAILS="$(AUTH_GOOGLE_ALLOWED_EMAILS)" AUTH_GOOGLE_ALLOWED_DOMAINS="$(AUTH_GOOGLE_ALLOWED_DOMAINS)" AUTH_SESSION_TTL="$(AUTH_SESSION_TTL)" SECURE_COOKIES=false go run ./cmd/dined

run: dev ## Alias for local preview

run-postgres: ## Run locally against Postgres
	@test -n '$(DATABASE_URL)' || (echo "DATABASE_URL must be set in local.mk or the environment" >&2; exit 1)
	APP_ENV=$(APP_ENV) DATA_STORE=postgres PORT=$(PORT) DATABASE_URL='$(DATABASE_URL)' GOOGLE_PLACES_API_KEY="$(GOOGLE_PLACES_API_KEY)" AUTH_GOOGLE_CLIENT_ID="$(AUTH_GOOGLE_CLIENT_ID)" AUTH_GOOGLE_CLIENT_SECRET="$(AUTH_GOOGLE_CLIENT_SECRET)" AUTH_GOOGLE_REDIRECT_URL="$(AUTH_GOOGLE_REDIRECT_URL)" AUTH_GOOGLE_ALLOWED_EMAILS="$(AUTH_GOOGLE_ALLOWED_EMAILS)" AUTH_GOOGLE_ALLOWED_DOMAINS="$(AUTH_GOOGLE_ALLOWED_DOMAINS)" AUTH_SESSION_TTL="$(AUTH_SESSION_TTL)" SECURE_COOKIES=false go run ./cmd/dined

build: ## Build the app and explicit photo audit/backfill utility
	mkdir -p $(BIN_DIR)
	go build -o $(BIN_DIR)/dined ./cmd/dined
	go build -o $(BIN_DIR)/photo-storage ./cmd/photo-storage

migrate: ## Apply database migrations
	@test -n '$(DATABASE_URL)' || (echo "DATABASE_URL must be set in local.mk or the environment" >&2; exit 1)
	goose -dir migrations postgres '$(DATABASE_URL)' up

migrate-down: ## Roll back the last migration
	@test -n '$(DATABASE_URL)' || (echo "DATABASE_URL must be set in local.mk or the environment" >&2; exit 1)
	goose -dir migrations postgres '$(DATABASE_URL)' down

migrate-status: ## Show migration status
	@test -n '$(DATABASE_URL)' || (echo "DATABASE_URL must be set in local.mk or the environment" >&2; exit 1)
	goose -dir migrations postgres '$(DATABASE_URL)' status

test: ## Run Go tests with the race detector
	go test -race -v ./...

lint: ## Run golangci-lint (staticcheck, errcheck, gosec, govet, errorlint, bodyclose, ineffassign, unused, gofmt)
	GOTOOLCHAIN=$$(go env GOVERSION) go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run

docker-build: ## Build the Docker image locally
	docker build -t $(REGISTRY)/$(IMAGE_REPO):$(TAG) .

# METADATA_FILE, when set, receives buildx's build metadata; CI reads the pushed digest from it.
docker-buildx: ## Build and push multi-arch Docker image
	docker buildx build \
		--platform $(PLATFORMS) \
		--tag $(REGISTRY)/$(IMAGE_REPO):$(TAG) \
		--tag $(REGISTRY)/$(IMAGE_REPO):latest \
		$(if $(METADATA_FILE),--metadata-file "$(METADATA_FILE)") \
		--push \
		.

clean: ## Remove local build outputs
	rm -rf $(BIN_DIR)

help: ## Show this help menu
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make <target>\n\nTargets:\n"} /^[a-zA-Z0-9_.-]+:.*##/ {printf "  %-20s %s\n", $$1, $$2} END {printf "\n"}' $(MAKEFILE_LIST)
