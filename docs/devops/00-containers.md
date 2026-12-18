# DevOps 00: containers

Stage 0 of the DevOps roadmap. After this lesson you can read `api/Dockerfile` line by line, build the petInVet API
image, run it against the local stack and explain why it looks the way it does.

## The ideas in five minutes

- **Image**: a read-only stack of filesystem **layers** plus metadata (user, command, exposed ports). Each
  `FROM`, `COPY` and `RUN` instruction adds a layer. Layers are cached: if an instruction and its inputs did not
  change, Docker reuses the old layer instead of running it again.
- **Container**: a running process started from an image, with its own writable layer on top.
- **Multi-stage build**: one Dockerfile with several `FROM` lines. Early stages hold the heavy tools (the Go
  compiler, about 800 MB). The final stage copies only the result, so the tools never reach production.
- **Distroless**: a base image with no shell, no package manager and no libc, only CA certificates, time zone
  data and `/etc/passwd`. Less software means fewer CVEs to patch, a smaller download, and nothing for an attacker
  to run if they break in.
- **Non-root**: by default a container process runs as root (uid 0). If the app is compromised, root inside the
  container is one kernel bug away from root on the host. Our image runs as uid 65532 (`nonroot`).
- **12-factor config**: the same image runs on a laptop, in CI and in production. Everything that differs between
  those places (database URL, ports, secrets) comes from **environment variables** at run time and is never baked
  into the image. `.env.example` lists every variable.

## `api/Dockerfile`, line by line

```dockerfile
# syntax=docker/dockerfile:1
```
Tells BuildKit which Dockerfile frontend to use. Version 1 is needed for the `--mount=type=cache` flags below.

```dockerfile
FROM golang:1.25-bookworm AS build
```
Starts the **build stage** from the official Go image (Go 1.25 on Debian bookworm, matching `go 1.25` in `go.mod`).
`AS build` names the stage so the runtime stage can copy from it. Nothing from this stage ships unless it is copied.

```dockerfile
WORKDIR /src
```
Creates `/src` and makes it the current directory for the following instructions.

```dockerfile
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
```
Copies only the dependency list first, then downloads the modules. This is the **layer caching** trick: these two
layers are reused until `go.mod` or `go.sum` change, so editing a `.go` file does not re-download dependencies.
The cache mount keeps the module cache between builds on the same machine without putting it in the image.

```dockerfile
COPY . .
```
Copies the rest of the source (the build context is `api/`). `api/.dockerignore` keeps tests, lint config and any
`.env` file out of the context, so they can neither leak into the image nor bust the cache.

```dockerfile
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...
```
Compiles every command under `cmd/` into `/out/` (today `server`; `worker` appears automatically once
`api/cmd/worker` exists).
- `CGO_ENABLED=0` makes a **static** binary that does not need libc, which is what lets it run on
  `distroless/static`.
- `GOOS=linux` builds for Linux whatever machine runs the build.
- `-trimpath` removes your local file paths from the binary.
- `-ldflags="-s -w"` strips the symbol table and debug info, which roughly halves the binary size.
- The second cache mount keeps Go's compile cache, so rebuilds only recompile changed packages.

```dockerfile
FROM gcr.io/distroless/static-debian12:nonroot
```
Starts the **runtime stage**, a fresh image of about 2 MB. Everything from the build stage is gone. The `:nonroot`
tag ships a `nonroot` user (uid 65532) and sets `PATH`.

```dockerfile
COPY --from=build /out/ /usr/local/bin/
```
The only thing that crosses between stages: the compiled binaries, into a directory on `PATH`.

```dockerfile
USER 65532:65532
```
Runs the process as uid/gid 65532 instead of root. The number (not the name) lets Kubernetes' `runAsNonRoot`
check verify it without reading `/etc/passwd`.

```dockerfile
EXPOSE 8080
```
Documents that the server listens on 8080 (the default `HTTP_ADDR`). It publishes nothing by itself; `-p` or
compose `ports:` does that.

```dockerfile
CMD ["server"]
```
The default command. There is deliberately **no `ENTRYPOINT`**, so the command is chosen at run time:
`docker run petinvet-api` runs the API and `docker run petinvet-api worker` will run the worker. The exec form
(a JSON array) runs the binary directly as PID 1 with no shell, which distroless does not have anyway, so
`SIGTERM` reaches the server and it shuts down gracefully.

## Commands to try

Build the image and look at it:

```sh
docker build -t petinvet-api:local api
docker image ls petinvet-api                 # about 19 MB on disk (4 MB compressed); the limit is 40 MB
docker history petinvet-api:local            # one line per layer; build-stage layers are not there
docker image inspect petinvet-api:local --format '{{.Config.User}} {{.Config.Cmd}}'
node scripts/dev/check-image.mjs             # the size (unpacked, on disk), non-root and command checks CI runs
```

Run it. Without config it refuses to start and says what is missing (12-factor: config from the environment):

```sh
docker run --rm petinvet-api:local
```

Run the API in the compose `app` profile, wired to the local PostgreSQL, MinIO and Mailpit:

```sh
docker compose --profile app up -d --build --wait
curl -i http://localhost:8080/healthz        # HTTP/1.1 200 OK  {"status":"ok"}
node scripts/dev/check-app.mjs               # the same check CI runs
docker compose --profile app logs -f api
docker compose --profile app down
```

See that there is no shell and no root:

```sh
docker compose --profile app up -d --wait
docker compose exec api sh                   # fails: there is no shell in a distroless image
docker compose top api                       # the process runs as uid 65532
```

Watch the layer cache work: change a comment in `api/cmd/server/main.go`, rebuild, and note that the
`go mod download` step says `CACHED`. Then add a dependency to `go.mod` and see it run again.

## Exercise

Build the same API on a full base image and compare:

1. Copy `api/Dockerfile` to `/tmp/Dockerfile.fat` and change the runtime stage to `FROM golang:1.25-bookworm`, and
   remove the `USER` line.
2. Build it: `docker build -f /tmp/Dockerfile.fat -t petinvet-api:fat api`.
3. Compare `docker image ls petinvet-api` for both tags and run `node scripts/dev/check-image.mjs petinvet-api:fat`.
   Which checks fail and why?
4. Run `docker run --rm --entrypoint id petinvet-api:fat` and the same against `:local`. Why does the second one fail?
5. Write down in two sentences what an attacker who gets code execution in each container could do with the tools
   available there.
