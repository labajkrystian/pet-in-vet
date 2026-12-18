# petInVet

One place to keep every vet visit for every pet: visits, treatments, vaccines, weight, documents and reminders.
Web, iOS and Android from one Angular + Capacitor code base, backed by a Go API and PostgreSQL.

- Design doc: https://claude.ai/artifact/CrC8Rx4avr2btuAbZpryYZ
- Task board (Notion): https://app.notion.com/p/438fe0af6ea7817ea189d820d451ea85

This repo is built by Claude agents that take tasks from the Notion board. See [FACTORY.md](FACTORY.md) for how it works and how to run it.

## Repository layout

| Path | What it is |
| --- | --- |
| `api/` | Go API (`cmd/server`) and reminder worker (`cmd/worker`), one Go module |
| `web/` | Angular app; Capacitor native projects in `web/ios` and `web/android` |
| `openapi/openapi.yaml` | The API contract. Go and Angular code is generated from it (`make gen`) |
| `deploy/` | Container images and deployment config |
| `docker-compose.yml` | Local development stack: PostgreSQL 16, MinIO, Mailpit |
| `.env.example` | Every environment variable, with local defaults |
| `Makefile` | `dev`, `test`, `lint`, `gen` |
| `scripts/dev/` | Repo-level checks run by `make test` |

## Local setup

You need:

- Docker with the Compose plugin (`docker compose version`)
- GNU Make
- Node.js 22+ (repo checks, and the web app)
- Go 1.26+ (the API, and `make gen`)
- Java 11+ (`make gen` and `make lint` run openapi-generator, which is a Java tool)

Then:

```sh
make dev
```

On the first run this copies `.env.example` to `.env`. Edit `.env` if a port is taken. `make dev` then starts the stack
and waits until every service is healthy:

| Service | Address | Login (local only) |
| --- | --- | --- |
| PostgreSQL 16 | `localhost:5432`, database `petinvet` | `petinvet` / `petinvet` |
| MinIO S3 API | http://localhost:9000, bucket `petinvet-documents` (created automatically) | `petinvet` / `petinvet-secret` |
| MinIO console | http://localhost:9001 | same as above |
| Mailpit SMTP | `localhost:1025` | none |
| Mailpit web UI | http://localhost:8025, shows every mail the app sends | none |

The API and worker read `DATABASE_URL`, `S3_*`, `SMTP_*` and `MAIL_FROM` from the environment. `.env.example` lists them all.

Stop the stack with `make dev-down`. Data stays in Docker volumes. To start from scratch, run `docker compose down -v`.

The MinIO service uses the community `pgsty/minio` image because official `minio/minio` images are no longer published.

## Make targets

| Target | What it does |
| --- | --- |
| `make dev` | Start the local stack and wait until it is healthy |
| `make dev-down` | Stop the local stack (keeps data) |
| `make gen` | Generate code from `openapi/openapi.yaml`: Go server types in `api/internal/apigen`, Angular client in `web/src/app/api` |
| `make gen-check` | Regenerate, compile the generated code and fail if it differs from what is committed (CI runs this) |
| `make lint` | Check the compose file, validate the contract and lint it with Spectral (warnings fail), then lint `api/` and `web/` |
| `make test` | Repo checks (`node --test scripts/dev/test/*.test.mjs`), then `api/` and `web/` tests |
| `make dev-check` | Check that the running stack answers: a Postgres 16 query, MinIO health and bucket, Mailpit SMTP and UI |

The `api/` and `web/` steps run only when those projects exist (`api/go.mod`, `web/package.json`), so the targets work
as the code base grows.

## API contract and generated code

`openapi/openapi.yaml` is the contract. Change it first, run `make gen`, and commit the contract together with the
generated code. Never edit generated files by hand.

| Output | Generator | Pinned in |
| --- | --- | --- |
| `api/internal/apigen/api.gen.go`: Go models, chi server interface, strict handlers, embedded spec | oapi-codegen | `api/go.mod` (`tool` directive), config in `api/internal/apigen/oapi-codegen.yaml` |
| `web/src/app/api/`: Angular services and models (`provideApi`) | openapi-generator `typescript-angular` | `openapi/openapitools.json`, `openapi/package.json` |

The contract already holds the shared building blocks endpoints reuse: the `bearerAuth` JWT scheme (the default for
every operation) and the `refreshCookie` scheme, the RFC 9457 `Problem` schema with ready-made error responses
(`BadRequest`, `Unauthorized`, `NotFound`, `ValidationFailed`, ...), and cursor pagination (`Cursor` and `Limit`
parameters, `PageInfo` in list responses).

CI runs `make lint-contract` and `make gen-check`, so a pull request fails if the contract is invalid, the generated code
does not compile, or it was not regenerated.
