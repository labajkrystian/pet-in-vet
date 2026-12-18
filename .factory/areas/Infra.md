**Infra (repo, local stack, CI, deploy)**

- Monorepo layout: `api/` (Go), `web/` (Angular + Capacitor), `openapi/openapi.yaml` (contract), `deploy/`, `Makefile`, `docker-compose.yml`.
- Local stack via docker compose: PostgreSQL 16, MinIO, Mailpit. `make dev` starts it; `.env.example` lists every variable.
- Makefile targets every agent relies on: `dev`, `test`, `lint`, `gen`. Keep them working; other areas' checks call them.
- CI lives in `.github/workflows/ci.yml` (not the `factory-*` files). It must run on every PR and fail on lint, test or contract errors.
- Containers: one distroless Go image for API and worker; Angular built to static files.
- Secrets come from the platform secret store or GitHub secrets, never from the repo.
