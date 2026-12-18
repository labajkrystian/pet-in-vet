# 00 · Containers

petInVet ships as two container images:

| Image | Dockerfile | What runs inside |
| --- | --- | --- |
| API (and worker) | `deploy/api.Dockerfile` | Go binaries on distroless, non-root |
| Web | `web/Dockerfile` | The Angular app as static files, served by nginx, non-root |

CI builds both on every pull request (`docker` job in `.github/workflows/ci.yml`). Nothing is pushed yet.

## Web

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
