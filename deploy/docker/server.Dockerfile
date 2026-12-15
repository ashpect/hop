# Hop's Go server, built as deploy.yml builds it. Build context: the repo root.
FROM golang:1.25 AS build
WORKDIR /src
COPY hop-backend/go.mod hop-backend/go.sum ./
RUN go mod download
COPY hop-backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /hop-server ./cmd/server

FROM scratch
# CA certificates for HTTPS to Anthropic. The time zones are inside the binary (time/tzdata).
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /hop-server /hop-server
USER 65532:65532
ENTRYPOINT ["/hop-server"]
