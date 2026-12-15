# The web app, built as deploy.yml builds it, served by Caddy. Build context: the repo root.
FROM node:22 AS build
WORKDIR /app
COPY hop-frontend/package.json hop-frontend/package-lock.json ./
RUN npm ci
COPY hop-frontend/ ./
# Empty, not unset: the app then calls the address it was opened from (src/lib/config.ts).
RUN VITE_API_BASE= npm run build

FROM caddy:2.9-alpine
# Caddy runs as nobody, so nobody must own the folders Caddy writes.
RUN chown -R 65534:65534 /data /config
COPY --from=build /app/dist /srv
COPY deploy/docker/Caddyfile deploy/docker/Caddyfile.domain /etc/caddy/
USER 65534:65534
