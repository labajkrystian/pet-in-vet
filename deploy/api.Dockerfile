# One distroless image for the Go API (and the worker, once api/cmd/worker exists).
# Build from the repo root: docker build -f deploy/api.Dockerfile api
# Configuration comes from the environment at run time (see .env.example); nothing secret is baked in.

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Builds every command under cmd/ (server now, worker later) into /out.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/ /usr/local/bin/
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/server"]
