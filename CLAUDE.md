# CLAUDE.md

Guidance for Claude Code when working in this repository.

## Read this first

The policy layer is "Version 1". The design of record is five notes at the repo root:

- `00-overview.md`: the product in four lines, the scope, and the numbered decisions. Start here.
- `01-policy-addition.md`: how an owner creates a rule, the flow, the checks, and how rules are stored.
- `02-onboarding.md`: the resources and permissions a rule can name.
- `03-grants.md`: how a request is decided and how a grant is made.
- `04-design.md`: design pages still to do.

Where these notes disagree with the code or with any other doc, the notes win. Ashish edits them himself, so re-read a note before changing it. Do not edit `00-overview.md` without asking first, and show the exact lines before and after for any change to a note.

How Version 1 gets built is in `impl/`. Start with `impl/10-plan.md`: what was settled, and the order of work in steps 1 to 9, 6b and 7b. The other files there cover the data, the rule conversation, requests and grants, screens and endpoints, the local test run, and the proposed changes to the notes with Ashish's answers. Where `impl/` and the notes disagree, the notes win.

## What this is

"hop" is a cross-user agent delegation broker. User A's agent calls the `hop` MCP tool on the Go server. The server refuses A unless A and user B are connected. It checks whether A holds a live grant on B's resource. With none, B's newest rule that covers the moment answers for B, and with no rule B is asked to approve: the request waits on the server and never runs, and A sends it again after B approves. An allowed request goes to B's receiver: B's hop daemon, or B's own agent connected with `hop_setup`. Every access check and decision is the server's: the daemon shows the approval card, sends the owner's answer, and runs what the server hands it, within its own run limits.

In the Version 1 design, only a grant lets a request through. A rule is the owner's answer given in advance to a grant request, so they do not have to approve each time.

## Layout

| Path | What |
|---|---|
| `hop-backend/` | The Go broker: MCP server, connections, grants, access requests, rules and the rule conversation, dispatch. Go commands run from here |
| `hop-frontend/` | The React + Vite web app |
| `hop-daemon/` | The receiver daemon, Python with the standard library only |
| `docs/` | `contract.md` (every HTTP endpoint, with curl examples), `db.md` (schema), `daemon.md` (server to daemon wire format), `startup.md` (settings, running, tests) |
| `docs/research/` | Older research notes. Background only |
| `design/hop-final.dc.html` | The visual design the frontend follows |
| `deploy/` | Deploy files. `docker/` is the container setup that runs the live server. `Caddyfile`, `hop.service` and `provision.sh` are for the old server, which is gone. Only the disabled deploy workflow still aims at it |

The four docs in `docs/` describe the code as built.

## What must not come back

The old policy layer is deleted. Do not rebuild any part of it:

- No rule check, rule sync or judge in the daemon (overview decision 24). Every access check and decision is the server's. Keep the daemon's run limits: it runs only the scopes the owner turned on at `hop init`. With the `claude-code` engine, file work stays inside the folders the owner chose, and deleting a calendar event is refused.
- No LLM judge on a request at run time. It failed its acceptance test.
- No Cedar engine and no rule compiler. A rule is a stored row that answers a grant request.

## Commands

Run the server from `hop-backend/`. It needs `ANTHROPIC_API_KEY` and `JWT_SECRET` (in the environment, or in a `.env` copied from `sample.env`, which has a `JWT_SECRET` for local use), MySQL running, and the database made once:

```bash
mysql -uroot -e "CREATE DATABASE IF NOT EXISTS netlayer"
cd hop-backend && go run cmd/server/main.go
```

To run the server, the web app, a database and Phoenix in containers, see `deploy/docker/README.md`.

Build, vet, format and test, from `hop-backend/`:

```bash
cd hop-backend
go build ./...
go vet ./...
gofmt -l .
go test ./...
```

The MySQL-backed tests skip without `TEST_DSN`. CI sets it and fails on any skip, so run them locally too. Drop and create `hoptest` first: an old one keeps the old schema. CI also runs the race test on the repository package:

```bash
mysql -uroot -e "DROP DATABASE IF EXISTS hoptest; CREATE DATABASE hoptest"
TEST_DSN='root@tcp(127.0.0.1:3306)/hoptest?parseTime=false' go test ./... -count=1
TEST_DSN='root@tcp(127.0.0.1:3306)/hoptest?parseTime=false' go test -race ./internal/app/repository -count=1
```

Two build tags hold tests that plain `go test ./...` and CI never run: `live` (the rule conversation on the real model, with paid model calls) and `phoenix` (traces read back from Phoenix in Docker). Each file says at its top how to run it.

The schema is created on boot by `db.InitDB`, which never drops a table or a column. There is no migration tool. A full reset:

```bash
mysql -uroot -e "DROP DATABASE netlayer; CREATE DATABASE netlayer"
```

`hop-backend/sample.env` sets `PORT=3000`. The code default with no `PORT` is 8080.

## Conventions

- **Go:** module path `github.com/conscience-ai/netlayer`, Go 1.25.
- **HTTP:** the standard library's `http.ServeMux`, with no router library. `internal/server/routes.go` builds every repository, service and handler and registers every route.
- **Layers:** HTTP handlers call services, services call repositories. The MCP tools in `internal/app/mcp` call the repositories directly. A repository's Get method returns `repository.ErrNotFound`, checked with `errors.Is`. These return `sql.ErrNoRows` instead: `GetUserByUsername`, `GetUserByID`, `GetUserIDByUsername`, `GetResourceByID`, `GetResourceTypeByID`, `GetBuiltinResourceTypeByName`, `GetResourcePermissionByID`.
- **Errors:** wrap with the qualified function name, as in `fmt.Errorf("repository.RuleRepository.Revoke: grants: %w", err)`.
- **Logging:** `log/slog` with key=value pairs. Do not import the old `log` package.
- **Time:** everything is UTC. The DSN does not set `parseTime`, so timestamps scan as strings. A timestamp that is compared with `NOW()` is computed in SQL, not in Go. The exception is the rules table: Go writes a rule's start and end, moments the owner chose, with `FROM_UNIXTIME(?)`, and reads every rule time with `UNIX_TIMESTAMP(...)`.
- **MySQL:** new columns on an existing table go through `db.ensureColumn`.
- **Web auth:** JWT. Protected handlers read the caller from `auth.IdentityFromContext`, never from the body or query.
- **MCP auth:** `/mcp` uses a per-user API key sent as `Authorization: Bearer`, or an OAuth access token. `X-Hop-Sender` works only with `DEV_TRUST_HEADER=true`.
- **LLM calls:** only `internal/app/llm/` imports a vendor SDK.

## Deploy

Hop runs at `https://hop.ashpect.me` since 2026-11-26, on one machine, from the container setup in `deploy/docker/` with a domain. It was started by hand and is updated by hand: `impl/10-plan.md`, section "The new server", says where it is, how it was started and how to put a new version on it. The deploy workflow (`.github/workflows/deploy.yml`) is still disabled in GitHub's settings until Ashish rewrites it for the container setup, so a push deploys nothing. CI (`.github/workflows/ci.yml`) runs on every push to `main` and on every pull request.
