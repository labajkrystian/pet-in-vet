# petInVet monorepo tasks. Every agent and CI calls these targets: keep them working.
#
#   make dev       start the local stack (PostgreSQL 16, MinIO, Mailpit) and wait until it is healthy
#   make dev-check check that the running stack is reachable from the host
#   make dev-down  stop the local stack and the app profile (data volumes are kept; `docker compose down -v` wipes them)
#   make migrate-up   apply all database migrations to DATABASE_URL from .env
#   make migrate-down roll back all database migrations on DATABASE_URL from .env
#   make gen       generate code: openapi/openapi.yaml (Go server types, Angular client), sqlc queries
#   make lint      lint everything that exists: repo config, openapi contract, api/, web/
#   make test      test everything that exists: repo checks, api/, web/
#   make web-image build the web container image and smoke test it (needs Docker; CI runs it too)
#
# api/ and web/ steps run only once those projects exist (go.mod / package.json), so the
# targets work from the first commit and pick up new code without changes here.

SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

COMPOSE ?= docker compose
GOLANGCI_LINT ?= golangci-lint
OPENAPI ?= openapi/openapi.yaml
SPECTRAL ?= npx --yes @stoplight/spectral-cli@6.17.1

HAS_API := $(wildcard api/go.mod)
HAS_WEB := $(wildcard web/package.json)

.PHONY: help dev dev-check dev-down migrate-up migrate-down gen lint test lint-repo test-repo lint-contract lint-api test-api lint-web test-web web-image

help:
	@grep -E '^#   make' Makefile | sed 's/^#   //'

.env:
	cp .env.example .env
	@echo "Created .env from .env.example"

dev: .env
	$(COMPOSE) up -d --wait postgres minio mailpit
	$(COMPOSE) run --rm minio-init
	@set -a; . ./.env; set +a; \
	 echo; echo "Local stack is up:"; \
	 echo "  PostgreSQL     localhost:$${POSTGRES_PORT:-5432}  (DATABASE_URL in .env)"; \
	 echo "  MinIO S3 API   http://localhost:$${MINIO_API_PORT:-9000}  (bucket $${S3_BUCKET:-petinvet-documents})"; \
	 echo "  MinIO console  http://localhost:$${MINIO_CONSOLE_PORT:-9001}"; \
	 echo "  Mailpit SMTP   localhost:$${MAILPIT_SMTP_PORT:-1025}"; \
	 echo "  Mailpit UI     http://localhost:$${MAILPIT_UI_PORT:-8025}"

dev-check: .env
	@set -a; . ./.env; set +a; \
	 $(COMPOSE) exec -T postgres psql -U "$$POSTGRES_USER" -d "$$POSTGRES_DB" -tAc 'show server_version' \
	   | grep -q '^16\.' && echo "ok    PostgreSQL 16 answers queries"; \
	 node scripts/dev/check-stack.mjs

dev-down:
	$(COMPOSE) --profile app down

migrate-up: .env
	@set -a; . ./.env; set +a; cd api && go run ./cmd/migrate up

migrate-down: .env
	@set -a; . ./.env; set +a; cd api && go run ./cmd/migrate down

gen:
ifneq ($(HAS_API),)
	cd api && go generate ./...
endif
ifneq ($(HAS_WEB),)
	cd web && npm run --if-present gen
endif
	@true

lint: lint-repo lint-contract lint-api lint-web
test: test-repo test-api test-web

# Repo-level checks: the compose file must parse.
lint-repo:
	$(COMPOSE) --env-file .env.example config --quiet

# Repo-level tests: layout, local stack definition, .env.example and Makefile targets (needs Docker).
test-repo:
	node --test scripts/dev/test/*.test.mjs

# Contract lint: openapi/openapi.yaml against .spectral.yaml. Warnings fail the build.
lint-contract:
	$(SPECTRAL) lint $(OPENAPI) --ruleset .spectral.yaml --fail-severity=warn

lint-api:
ifneq ($(HAS_API),)
	cd api && go vet ./...
	@if command -v $(GOLANGCI_LINT) >/dev/null; then cd api && $(GOLANGCI_LINT) run; \
	 else echo "warning: $(GOLANGCI_LINT) not installed, skipped (CI runs it)"; fi
endif
	@true

test-api:
ifneq ($(HAS_API),)
	cd api && go test ./...
endif
	@true

lint-web:
ifneq ($(HAS_WEB),)
	cd web && npm run lint
endif
	@true

test-web:
ifneq ($(HAS_WEB),)
	cd web && npm test -- --watch=false
	cd web && npm run test:mobile
endif
	@true

# Web container image (web/Dockerfile): build it, then check it the way CI does (docs/devops/00-containers.md).
WEB_IMAGE ?= petinvet-web:local
web-image:
	docker build -t $(WEB_IMAGE) web
	bash web/scripts/container-smoke.sh $(WEB_IMAGE)
