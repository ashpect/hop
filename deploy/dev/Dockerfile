# Hop's server with the app inside it, for compose.yaml. Build context: the
# repo root, where .dockerignore lets in only the sources of the server and
# the app.

FROM node:22 AS app
WORKDIR /src
COPY hop-frontend/package.json hop-frontend/package-lock.json ./
RUN npm ci
COPY hop-frontend/ ./
RUN npm run build

FROM golang:1.25 AS server
WORKDIR /src
COPY hop-backend/go.mod hop-backend/go.sum ./
RUN go mod download
COPY hop-backend/ ./
RUN CGO_ENABLED=0 GOFLAGS=-mod=readonly go build -trimpath -ldflags="-s -w" -o /hop-server ./cmd/server

# Alpine, not an empty image: the health check needs wget, and Alpine has the
# CA certificates for the calls to Anthropic. The time zones are in the binary.
FROM alpine:3
# The server serves the app from the folder app next to it.
COPY --from=server /hop-server /hop/hop-server
COPY --from=app /src/dist /hop/app
WORKDIR /hop
USER 65532:65532
EXPOSE 3931
ENTRYPOINT ["/hop/hop-server"]
