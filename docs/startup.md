# Startup

## Prerequisites

- Go 1.25
- MySQL running locally (default `localhost:3306`, user `root`, empty password; see Settings)
- An Anthropic API key. The server uses one key for its two model users: the request parser and the rule conversation.

## First run

1. `cp hop-backend/sample.env hop-backend/.env` and fill in `ANTHROPIC_API_KEY`. Change the `DB_*` settings if your MySQL is not on the defaults. `sample.env` also sets a `JWT_SECRET`, which the server needs, and which is fine for local use only.
2. `mysql -uroot -e "CREATE DATABASE IF NOT EXISTS netlayer"`
3. `cd hop-backend && go run cmd/server/main.go`

To run the server, the web app, a database and Phoenix in containers instead, see `deploy/docker/README.md`.

On boot:
- `db.InitDB` creates the 19 tables with `CREATE TABLE IF NOT EXISTS`: `users`, `resource_types`, `resource_permissions`, `resources`, `access_grants`, `hops`, `access_requests`, `connections`, `rules`, `rule_conversations`, `rule_messages`, `daemons`, `daemon_capabilities`, `pairing_codes`, `device_codes`, `oauth_clients`, `oauth_codes`, `oauth_refresh_tokens`, `api_keys`. A missing column, index or enum value, or a `VARCHAR` that is too narrow, is fixed with `ALTER TABLE`, after a check on `information_schema`. A `users.email` made NOT NULL by an older server takes NULL from then on, and its empty values become NULL, once. `InitDB` never drops a table or a column.
- `PopulateDefaultResources` seeds the five built-in resource types: `calendar`, `documents`, `reminder`, `notes`, `contacts`.
- `PopulateDefaultPermissions` seeds their verbs: `read` and `write` on each, except `contacts`, which has `read` only.
- `PopulateDefaultUserResources` gives every user an instance of each built-in type. Sign-up does the same for a new user at once.

All of this is safe to repeat, so a restart against an existing database is fine. An old database keeps its old tables and columns: reset it (below).

## Settings

The server reads its settings from the environment, and from a `.env` file in the folder it starts in (`hop-backend/` with the commands here). A setting already in the environment wins over the same line in `.env`. With no `.env`, the server logs a warning and uses the environment alone.

| Setting | Default | What it does |
|---|---|---|
| `PORT` | `8080` | The port the server listens on, on every network interface. `sample.env` sets `3000` |
| `ANTHROPIC_API_KEY` | none | Required: the server does not start without it. The key for the request parser and the rule conversation |
| `ANTHROPIC_MODEL` | `claude-haiku-4-5` | The request parser's model |
| `RULES_MODEL` | `claude-haiku-5-5` | The rule conversation's model |
| `RULES_ENABLED` | `true` | `false`, `0`, `off` or `no`, in any case, switch rules off: every request without a live grant prompts the owner, and the rule endpoints answer 503 "rules are off". Any other value leaves rules on |
| `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD`, `DB_NAME` | `localhost`, `3306`, `root`, empty, `netlayer` | The MySQL database. It must exist: the server creates tables, not the database |
| `JWT_SECRET` | none | Required: the server does not start without it, and says "JWT_SECRET is not set (it signs web sessions; set a long random value)". Signs web session tokens. `sample.env` has a value for local use. Set a long random value on any shared server |
| `JWT_EXPIRATION` | `2` | Web session lifetime, in whole hours |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` (see Logging) |
| `PUBLIC_BASE_URL` | `http://127.0.0.1:<PORT>` | How the outside world reaches this server: the base of the async callback URLs, the OAuth issuer and the `/mcp` sign-in challenge, the `/mcp` address a pairing code returns, the device sign-in link (`/device?code=...`), and `{{BROKER_URL}}` in the connector guides. A hosted server sets its public https address |
| `ENCRYPTION_KEY` | empty | Base64 of 32 bytes. Seals the daemon secret and the agent's inbound token in the database. Empty stores them in plain text, with a warning at boot. A value that is not 32 bytes of base64 stops the boot. Changing or removing it makes the sealed values unreadable: each owner must register their receiver again (`hop init`, or `hop_setup` for an agent), which replaces the old row. Until then `GET /api/v1/daemon` answers 500, a request let through to that owner fails, and a pull daemon's poll gets 500 and keeps trying |
| `OAUTH_SIGNING_KEY` | derived from `JWT_SECRET` | Signs the OAuth access tokens for `/mcp` |
| `OAUTH_REDIRECT_HOSTS` | `claude.ai,claude.com,chatgpt.com` | A comma list of host names, trimmed and lower-cased. `/oauth/register` takes a sign-in redirect only to https on one of these hosts, or to http or https on `localhost`, `127.0.0.1` or `[::1]`, which is always allowed. Any other redirect gets 400 `invalid_redirect_uri`. `/oauth/authorize` checks the redirect again, so a client whose host was taken off the list gets no sign-in. The redirect's host must be plain ASCII: a host with any other character is refused, even when it lowercases to a listed host. List an internationalized host in its `xn--` form, the only form that works. Empty means the default |
| `ALLOW_PRIVATE_ENDPOINTS` | `true` | `false`, `0`, `off` or `no`, in any case, refuse a daemon or agent address that is a loopback, private, link-local or unspecified IP, or the name `localhost`, `*.localhost`, `*.local` or `*.internal`. Dots at the end of the host are ignored, so `localhost.` counts as `localhost`. This check reads the URL at registration. The server also refuses such an address each time it connects to a receiver, so a name that resolves to one, or a redirect to one, does not get through. When it connects it also refuses Azure's `168.63.129.16` and the addresses on its own network interfaces. `100.64.0.0/10` (tailnets) stays allowed. A hosted server sets `false` |
| `DEV_TRUST_HEADER` | `false` | `true` lets `/mcp` take a bare `X-Hop-Sender` username when no `Authorization` header is sent. Local testing only: anyone can claim any name |
| `CLERK_ISSUER` | empty | Clerk's issuer, for "sign in with Google". Empty switches it off: `/api/v1/auth/clerk*` answer 501, with a warning at boot |
| `CLERK_JWKS_URL` | `<CLERK_ISSUER>/.well-known/jwks.json` | Where Clerk's keys are |
| `CLERK_AUTHORIZED_PARTIES` | empty | Comma-separated web app origins. When a Clerk token carries an `azp`, it must be one of them. A token with no `azp` passes this check. Empty checks nothing |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | empty | Phoenix's full trace address, such as `http://127.0.0.1:6006/v1/traces`. Each owner action in the rule conversation then sends one trace, and the log says "tracing on". Empty means tracing off. A value that is not an `http` or `https` address ending in `/v1/traces` also means off, with one warning |

The tracing exporter also reads OpenTelemetry's own `OTEL_EXPORTER_OTLP_*` settings, such as `OTEL_EXPORTER_OTLP_TRACES_HEADERS` for a key that Phoenix asks for. Hop checks only the address.

## Fixed limits

These are constants in the code, not settings.

| Limit | What happens |
|---|---|
| 300 `hop` calls per sender in any 24 hours | The next call is refused with "You have sent too many requests in the last 24 hours. Try again later.", before any model call, and nothing is stored. A count that fails refuses with "hop error: the request limit could not be checked. Try again later." |
| 200 rule messages per owner in any 24 hours | Each message counts, and so does an Accept or Edit click whose turn failed. Then a message, an Accept or an Edit gets 429 "you can send 200 rule messages in 24 hours, try again later" |
| 10 wrong passwords for one account from one client address in any 15 minutes | `/login` and the OAuth consent page share the count. After the 10th, both answer that address 429 "Too many wrong passwords. Try again in 15 minutes." for 15 minutes from it, even to the right password. Other addresses still sign in. A right password clears its own address's count |
| 100 wrong passwords for one account from any addresses in any 15 minutes | `/login` and the OAuth consent page share the count. After the 100th, both answer every address with the same 429 for 15 minutes from it, even to the right password. A right password clears this count too |
| 10 unknown device codes from one signed-in account in any 15 minutes | `GET /api/v1/device/info`, approve and deny answer 429 "Too many wrong codes. Try again in 15 minutes." for 15 minutes from the 10th |

The 15-minute counts live in the server's memory: a restart clears them, and each server process keeps its own.

The client address is the last address in `X-Forwarded-For` when the server's direct peer is a loopback or private address, such as the front door of `deploy/docker/`. From any other peer the header is ignored, and the peer's own address counts. So the server must sit behind the front door, reached from a loopback or private address, and no one else may reach it from such an address: a client on a private network that reaches the server directly can write its own `X-Forwarded-For`. A front door that reaches the server from a public address counts as one client, so all clients behind it share one count. The same holds when the front door sees every client as one address. Then 10 wrong passwords shut an account for every client.

## Logging

Standard `log/slog`, leveled with `LOG_LEVEL` (`debug`, `info`, `warn` or `error`, in any case; default `info`). slog's offsets, such as `info+2`, also work. Any other value stops the boot. The handler is set once in `main.go`, right after the settings load, so all later output is key=value text on stderr. The `.env` warning and a settings error come before it, in Go's plain log format (`2026/11/25 05:41:36 WARN ...`).

One line ignores `LOG_LEVEL`. At every start, before the database is opened, the server writes `time=... level=INFO msg=settings rules_enabled=<true|false> allow_private_endpoints=<true|false>`, so a value it did not take shows.

```bash
cd hop-backend && LOG_LEVEL=debug go run cmd/server/main.go     # or set LOG_LEVEL=debug in .env
```

`debug` logs each stage of a `hop` request, one line each: `hop received` (with the sender's message word for word), `sender resolved`, `pipeline start`, `stage 1 extracted recipient`, `recipient resolved` (a username, or one of the sender's connections), `catalog loaded`, `stage 2 classified`, `grant check`, and `dispatching` when the request goes to a push daemon or an agent. The receiver's address in `dispatching`, in `daemon registered` (at `info`) and in the error of `dispatch failed` (at `error`) shows its password and query as `xxxxx`. It also logs each model call of the parser: `msg="llm request"` with the model, the system prompt's size in bytes, `max_tokens` and the user message, and `msg="llm response"` with the model's raw reply. Disabled levels cost nothing (slog's `Enabled` check returns early).

At `info`, each step of the rule conversation writes one `msg="rule flow step"` line: the conversation id, the step, `ok`, `paused` or `error`, and the milliseconds. A model call adds the model and the token counts. The line holds no owner words. It holds no names either, with one exception: a failed step adds its error, and the error `rules: <username> is no longer a connection` names that person. When Accept's save finds that a person is no longer a connection, one more line, `msg="rule save found no connection, running Accept again"`, carries only the owner's `user_id` and the `conversation_id`. No line at `info` holds the words of a request.

## Smoke test

With `PORT=3000` from `sample.env`:

```bash
curl http://localhost:3000/health
# OK

curl -X POST http://localhost:3000/api/v1/register \
  -H "Content-Type: application/json" \
  -d '{"username":"dana","name":"Dana","email":"dana@example.com","password":"dana-test-pw"}'
# 201 {"id":"<uuid>","username":"dana","name":"Dana","email":"dana@example.com"}
```

Sign-up refuses a password under 8 characters or over 72 bytes, with 400.

## Tests

From `hop-backend/`:

```bash
go build ./...
go vet ./...
gofmt -l .     # CI fails when this prints anything
go test ./...
```

The MySQL tests (in `access`, `callback`, `clerkauth`, `daemon`, `db`, `mcp`, `repository`, `rules` and `internal/server`) skip without `TEST_DSN`. `TEST_DSN` comes from the shell: no test reads it from `.env`. CI sets it and fails on any skip, so run them locally too. Drop and create `hoptest` first: an old one keeps the old schema.

```bash
mysql -uroot -e "DROP DATABASE IF EXISTS hoptest; CREATE DATABASE hoptest"
TEST_DSN='root@tcp(127.0.0.1:3306)/hoptest?parseTime=false' go test ./... -count=1
TEST_DSN='root@tcp(127.0.0.1:3306)/hoptest?parseTime=false' go test -race ./internal/app/repository -count=1
```

Two build tags hold tests that `go test ./...` and CI never run. Each file says at its top how to run it.

| Tag | File | What it needs |
|---|---|---|
| `live` | `internal/app/rules/live_test.go` | The rule conversation on the real model: paid model calls, with the key from `hop-backend/.env`, on a fresh `hoptest` |
| `phoenix` | `internal/app/rules/phoenix_test.go` | Phoenix running in Docker on `127.0.0.1:6116`. It reads one conversation's traces back. No key, no database |

CI also runs the daemon's tests (`python3 -m unittest discover -s tests` in `hop-daemon/`) and the web app's `npm run build` and `npm run lint`.

## Web app

```bash
cd hop-frontend && npm install && npm run dev    # http://localhost:5173
```

It needs Node 20.19+ or 22.12+ (CI uses Node 22). It calls the server at `http://localhost:3000` unless `VITE_API_BASE` says otherwise. The same address is the one the app shows people: in the pairing note, in the key note on the Agent page, and as `HOP_SERVER_URL` in the daemon command. Set but empty means the page's own origin. More in `hop-frontend/README.md`.

## Resetting the DB

```bash
mysql -uroot -e "DROP DATABASE netlayer; CREATE DATABASE netlayer"
```
Then restart the server: the schema and seeds are rebuilt.
