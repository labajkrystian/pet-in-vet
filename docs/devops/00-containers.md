# DevOps 00: containers

Stage 0 of the DevOps roadmap. After this lesson you can read `api/Dockerfile` line by line, build the petInVet API
image, run it against the local stack and explain why it looks the way it does. A second part covers the web image.

petInVet ships as two container images:

| Image | Dockerfile | What runs inside |
| --- | --- | --- |
| API (and worker) | `api/Dockerfile` | Go binaries on distroless, non-root |
| Web | `web/Dockerfile` | The Angular app as static files, served by nginx, non-root |

CI builds both on every pull request (`docker` job in `.github/workflows/ci.yml`). Nothing is pushed yet.

The web image has its own section, "Web image", right below. The API image lesson ("The ideas in five minutes"
onwards) follows it; the container basics there apply to both images.

## Web image

### Build and run it

```sh
make web-image                        # docker build -t petinvet-web:local web, then the smoke test
docker run --rm -p 8080:8080 -e API_BASE_URL=http://localhost:8081 petinvet-web:local
open http://localhost:8080/pets       # a deep link: works because nginx falls back to index.html
curl http://localhost:8080/config.json
```

### How the image is put together

`web/Dockerfile` has two stages:

1. **build** (`node:22-bookworm-slim`): `npm ci`, then `npm run build`. `package.json` and
   `package-lock.json` are copied first, so the slow `npm ci` layer is reused until dependencies change.
   `web/.dockerignore` keeps `node_modules`, `dist`, the native `ios/` and `android/` projects and any
   secret files out of the build context.
2. **runtime** (`nginxinc/nginx-unprivileged:1.28-alpine`): only `dist/petinvet/browser` is copied in.
   No Node, no source, no `node_modules` in the final image. It runs as uid 101 and listens on **8080**:
   a non-root process may not bind ports below 1024, which is why the unprivileged image does not use 80.

### Serving a single-page app

The browser asks the server for `/pets/42`, but there is no such file: that route only exists inside the
Angular router. `web/nginx/default.conf.template` therefore answers any path that is not a real file with
`index.html` (`try_files $uri /index.html`), and Angular shows the right page (or its own not-found
page). Hashed assets are the exception: a missing `main-XXXXXXXX.js` is a real 404, because sending
HTML to a `<script>` tag only produces a confusing error.

### Cache headers

| What | Example | `Cache-Control` | Why |
| --- | --- | --- | --- |
| Hashed build output | `main-INGL3NP3.js`, `media/roboto-…-LOX3CHMS.woff2` | `public, max-age=31536000, immutable` | The hash changes whenever the content does, so a cached copy can never be stale. |
| `index.html` and deep links | `/`, `/pets/42` | `no-cache` | The browser revalidates each load, so it sees the new hashed file names right after a deploy. |
| Runtime config | `/config.json` | `no-store` | Changing an env var and restarting must take effect at once. |

`no-cache` does not mean "do not cache": it means "check with the server before using it". nginx answers
`304 Not Modified` when nothing changed, so this costs one small request. gzip is on for HTML, JS, CSS,
JSON, SVG and icons (`Vary: Accept-Encoding` keeps shared caches honest); `woff2` is already compressed.

### Runtime config instead of build-time config

The API URL differs between local, staging and production. Baking it in at `ng build` time would mean
one image per environment, and the image tested in staging would not be the image that runs in
production. Instead:

- The container reads **`API_BASE_URL`** at start. The nginx entrypoint renders
  `/etc/nginx/templates/default.conf.template` with `envsubst`, which turns it into a `/config.json`
  response: `{"apiBaseUrl":"<value>"}`. The image default is `http://localhost:8080` (the API from
  `make dev`); every real environment sets its own.
- `web/nginx/05-check-api-base-url.sh` runs first and stops the container if the value is empty, is not
  `http(s)://…` or `/…`, or contains characters that would break the JSON. Failing at start beats a
  running app that cannot reach its API.
- The Angular app fetches `config.json` before bootstrapping (`src/main.ts`,
  `src/app/core/runtime-config.ts`) and provides it as the `RUNTIME_CONFIG` injection token. `ng serve`
  and the Capacitor apps get `public/config.json` from the build, which holds the same local default.

The rule of thumb: build-time config is for things that change the code (feature flags removed by tree
shaking, the base href); run-time config is for things that change between environments (URLs, keys
that are public by design). Secrets belong in neither: anything sent to the browser is public.

### Checking the image

`web/scripts/container-smoke.sh` (run by CI and `make web-image`) starts the image and checks: the user
is not root, port 8080 answers, `/pets/42/visits` returns `index.html`, `/config.json` carries
`API_BASE_URL`, hashed files get the one-year header and gzip, a missing hashed file is a 404 that is
not cached, and an empty `API_BASE_URL` stops the container.

### Exercise

1. Run the image twice side by side with different API URLs, without rebuilding:
   `docker run -d -p 8080:8080 -e API_BASE_URL=https://api.one.test petinvet-web:local` and the same on
   port 8081 with `https://api.two.test`. Compare `curl localhost:8080/config.json` and `:8081`.
2. Open http://localhost:8080/pets in the browser dev tools, Network tab, with "Disable cache" off.
   Reload. Which requests are served from the cache, which come back `304`, and which are `200`? Match
   each one to a row of the cache table above.
3. Run `docker run --rm --entrypoint id petinvet-web:local` and
   `docker image inspect -f '{{.Config.User}}' petinvet-web:local`. Suppose a teammate wants the
   container to listen on port 80. What would the container have to run as, and why is publishing
   `-p 80:8080` (or a load balancer in front) the better answer?
4. Break it on purpose: remove `/index.html` from the `try_files` line in
   `web/nginx/default.conf.template`, rebuild, and open http://localhost:8080/account directly. What
   does the browser get, and why does clicking "Account" inside the app still work?
5. Stretch: `docker image ls petinvet-web:local` shows the final size. Change the runtime stage to
   `FROM node:22-bookworm-slim` with `npx http-server` and compare. What else would you lose besides
   size (SPA fallback, cache headers, non-root)?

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
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/... \
    && rm /out/migrate
```
Compiles every command under `cmd/` into `/out/`, then removes `migrate`: it is a dev tool (`make migrate-up`) and
is left out so the image stays under 40 MB.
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
