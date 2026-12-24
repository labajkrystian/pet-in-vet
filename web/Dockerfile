# petInVet web image: the Angular app as static files, served by unprivileged nginx on port 8080.
# Build from the repo root:  docker build -t petinvet-web web
# Run:                       docker run --rm -p 8080:8080 -e API_BASE_URL=https://api.example.com petinvet-web
# The API URL is read at container start (served as /config.json), so one image works in every environment.
# Docs: docs/devops/00-containers.md

# --- Stage 1: build the Angular app with Node ---
FROM node:22-bookworm-slim AS build
WORKDIR /app
# Dependencies first so this layer is cached until package*.json changes.
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY . .
RUN npm run build

# --- Stage 2: serve dist with nginx, as a non-root user ---
FROM nginxinc/nginx-unprivileged:1.28-alpine

# Default for local use (the API from `make dev`); every real environment sets its own.
ENV API_BASE_URL=http://localhost:8080

USER root
RUN rm -rf /usr/share/nginx/html/*
COPY --chmod=0755 nginx/05-check-api-base-url.sh /docker-entrypoint.d/05-check-api-base-url.sh
COPY nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY --from=build /app/dist/petinvet/browser/ /usr/share/nginx/html/
# uid 101 is the image's nginx user; numeric so platforms can verify runAsNonRoot.
USER 101

EXPOSE 8080
