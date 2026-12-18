# api/ — Go backend

See `.factory/areas/BE.md` for the full conventions. Short version:

- handler → service → repository (sqlc). Permission checks live in the service layer.
- Non-members of a pet get 404. Errors are RFC 9457 problem details.
- Migrations: golang-migrate, always up and down. Integration tests use testcontainers-go.
- Run: `go vet ./... && golangci-lint run && go test ./...`
