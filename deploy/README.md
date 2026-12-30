# deploy/

Deployment for petInVet: one distroless Go image for the API and worker, and the Angular app built to static files.
Production hosting and secrets are set up by later Infra tasks. Secrets come from the platform secret store or
GitHub secrets, never from this repo.

- The API and worker image is built from `api/Dockerfile` (`docker build -t petinvet-api api`): distroless, non-root,
  the `server` and `worker` binaries. CI builds and checks it on every pull request; publishing it is a later task.
- `web/Dockerfile` (lives next to the Angular app): Node build stage, then unprivileged nginx on port 8080 with
  SPA fallback, gzip and cache headers. The API URL comes from `API_BASE_URL` at container start
  (`make web-image` builds and smoke tests it). See `docs/devops/00-containers.md`.

The local development stack is not here: it is `docker-compose.yml` at the repo root (`make dev`).
