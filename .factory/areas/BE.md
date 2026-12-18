**Backend (Go) — lives in `api/`**

- Go 1.23+, one module in `api/`. Binaries: `cmd/server` (HTTP API) and `cmd/worker` (reminder jobs).
- Router chi on net/http; PostgreSQL through pgx; queries in `.sql` files compiled by sqlc; migrations with golang-migrate in `api/migrations/` (always write both up and down).
- Layers: `handler` (HTTP, DTOs, validation) → `service` (business rules, permission checks) → `repository` (sqlc). Services take interfaces so they unit-test without a database.
- Errors: RFC 9457 problem details `{type,title,status,detail,errors[]}` through the shared helper. Never leak internal errors.
- Auth: Argon2id hashes; JWT access 15 min; refresh 30 days, stored hashed, rotated on use.
- Every pet-scoped route checks the caller's role from `pet_members` in the service layer. Not a member → **404**, never 403.
- IDs are UUIDs. Money = integer minor units + ISO currency. Weight = integer grams. Timestamps UTC; date-only fields have no zone.
- Logging with `log/slog`; never log medical content, tokens or passwords.
- Tests: `testing` + testify for units; testcontainers-go with Postgres for repositories and handler integration tests. Table-driven tests for permission rules.
- Checks: `cd api && go vet ./... && golangci-lint run && go test ./...` (or `make lint test` once the Makefile exists).
