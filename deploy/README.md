# deploy/

Deployment for petInVet: one distroless Go image for the API and worker, and the Angular app built to static files.
Production hosting and secrets are set up by later Infra tasks. Secrets come from the platform secret store or
GitHub secrets, never from this repo.

- `api.Dockerfile`: distroless image with every binary under `api/cmd/` (`docker build -f deploy/api.Dockerfile api`).
  CI builds it on every pull request; publishing it is a later task.

The local development stack is not here: it is `docker-compose.yml` at the repo root (`make dev`).
