# deploy/

Deployment for petInVet: one distroless Go image for the API and worker, and the Angular app built to static files.
Production hosting and secrets are set up by later Infra tasks. Secrets come from the platform secret store or
GitHub secrets, never from this repo.

- The API and worker image is built from `api/Dockerfile` (`docker build -t petinvet-api api`): distroless, non-root,
  every binary under `api/cmd/`. CI builds and checks it on every pull request; publishing it is a later task.
  See `docs/devops/00-containers.md`.

The local development stack is not here: it is `docker-compose.yml` at the repo root (`make dev`).
