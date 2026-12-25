# petInVet monorepo tasks. Every agent and CI calls these targets: keep them working.
#
#   make dev       start the local stack (PostgreSQL 16, MinIO, Mailpit) and wait until it is healthy
#   make dev-check check that the running stack is reachable from the host
#   make dev-down  stop the local stack and the app profile (data volumes are kept; `docker compose down -v` wipes them)
#   make migrate-up   apply all database migrations to DATABASE_URL from .env
#   make migrate-down roll back all database migrations on DATABASE_URL from .env
#   make gen       generate code: openapi/openapi.yaml (Go server types, Angular client), sqlc queries
#   make gen-check regenerate, compile the generated code and fail if it differs from what is committed (CI)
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

.PHONY: help dev dev-check dev-down migrate-up migrate-down gen gen-check lint test lint-repo test-repo lint-contract validate-contract lint-api test-api lint-web test-web web-image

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

# Every check runs and reports; the target fails if any of them failed.
dev-check: .env
	@set -a; . ./.env; set +a; failed=0; \
	 if ver=$$($(COMPOSE) exec -T postgres psql -U "$$POSTGRES_USER" -d "$$POSTGRES_DB" -tAc 'show server_version'); then \
	   ver=$$(echo "$$ver" | tr -d '[:space:]'); \
	   case "$$ver" in \
	     16.*) echo "ok    PostgreSQL 16 answers queries ($$ver)";; \
	     *) echo "FAIL  PostgreSQL 16 answers queries: server reports version '$$ver', expected 16.x"; failed=1;; \
	   esac; \
	 else \
	   echo "FAIL  PostgreSQL 16 answers queries: psql failed (is the stack up? run make dev)"; failed=1; \
	 fi; \
	 node scripts/dev/check-stack.mjs || failed=1; \
	 exit $$failed

dev-down:
	$(COMPOSE) --profile app down

# Contract tooling (openapi-generator, TypeScript, Angular typings) lives in openapi/. Needs Node.js and Java 11+.
openapi/node_modules: openapi/package.json openapi/package-lock.json
	cd openapi && npm ci --no-audit --no-fund

migrate-up: .env
	@set -a; . ./.env; set +a; cd api && go run ./cmd/migrate up

migrate-down: .env
	@set -a; . ./.env; set +a; cd api && go run ./cmd/migrate down

# Go server types: api/internal/apigen (oapi-codegen, pinned as a Go tool in api/go.mod).
# Angular client: web/src/app/api (openapi-generator typescript-angular, pinned in openapi/openapitools.json).
# Generate with the Go version pinned in api/go.mod: oapi-codegen compresses the embedded spec with
# compress/flate, whose bytes differ between Go releases, so another Go version would fail gen-check.
GO_VERSION := $(shell awk '/^go /{print $$2; exit}' api/go.mod 2>/dev/null)
GEN_GO := GOTOOLCHAIN=go$(GO_VERSION) go

gen: openapi/node_modules
	cd api && $(GEN_GO) generate ./...
	cd openapi && npm run gen
ifneq ($(HAS_WEB),)
	cd web && npm run --if-present gen
endif

# Regenerate, check that the generated code compiles, then fail if it differs from the committed files.
gen-check: gen
	cd api && $(GEN_GO) build ./...
	cd openapi && npm run typecheck
	@if [ -n "$$(git status --porcelain -- api web)" ]; then \
	   git status --short -- api web; \
	   echo "error: generated code is out of date with openapi/openapi.yaml. Run 'make gen' and commit the result."; \
	   exit 1; \
	 fi
	@echo "ok    generated code is up to date and compiles"

lint: lint-repo lint-contract validate-contract lint-api lint-web
test: test-repo test-api test-web

# Repo-level checks: the compose file must parse.
lint-repo:
	$(COMPOSE) --env-file .env.example config --quiet

# Contract lint: openapi.yaml passes Spectral (warnings fail). Needs Node.js only.
lint-contract:
	$(SPECTRAL) lint $(OPENAPI) --ruleset .spectral.yaml --fail-severity=warn

# Contract validation: openapi-generator accepts openapi.yaml and the generated Angular client type-checks.
# Needs Node.js and Java 11+ (openapi-generator runs on the JVM), so it is separate from lint-contract.
validate-contract: openapi/node_modules
	cd openapi && npm run validate -- $(abspath $(OPENAPI))
	cd openapi && npm run typecheck

# Repo-level tests: layout, local stack definition, .env.example and Makefile targets (needs Docker).
test-repo:
	node --test scripts/dev/test/*.test.mjs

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
