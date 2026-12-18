# deploy/

Deployment for petInVet: one distroless Go image for the API and worker, and the Angular app built to static files.
Production hosting and secrets are set up by later Infra tasks. Secrets come from the platform secret store or
GitHub secrets, never from this repo.

The local development stack is not here: it is `docker-compose.yml` at the repo root (`make dev`).
