# syntax=docker/dockerfile:1
# One distroless image for the petInVet Go API and, once api/cmd/worker exists, the worker.
# The server and worker binaries land in /usr/local/bin; the command is chosen at run time:
#   docker run petinvet-api            -> runs the API server (default)
#   docker run petinvet-api worker     -> runs the worker
# Build: docker build -t petinvet-api api
# Configuration comes only from environment variables at run time (see .env.example); nothing secret is baked in.
# Each line is explained in docs/devops/00-containers.md.

# ---- build stage: full Go toolchain, thrown away after the build ----
FROM golang:1.26-bookworm AS build
WORKDIR /src

# Dependencies first: this layer is cached until go.mod or go.sum change.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
# Static binaries (no libc), no paths or debug symbols, no inlining (-l, about 1.9 MB smaller, the push senders pushed the image over the limit): every command under cmd/ is built, then the migrate dev tool is dropped to keep the image under 40 MB.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -gcflags=all=-l -ldflags="-s -w" -o /out/ ./cmd/... \
    && rm /out/migrate

# ---- runtime stage: CA certificates, tzdata and our binaries, no shell, no package manager ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/ /usr/local/bin/
# 65532 is the "nonroot" user of distroless; numeric so Kubernetes runAsNonRoot can verify it.
USER 65532:65532
EXPOSE 8080
CMD ["server"]
