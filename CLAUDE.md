# CLAUDE.md

Guidance for Claude Code when working in this repository.

## Read this first

The product is "Version 1". The design of record is in `design/`: eight notes, and the design reference of the app:

- `00-overview.md`: the product in four lines, the scope, and the numbered decisions 1 to 41. Start here.
- `01-policy-addition.md`: how an owner creates a rule: the conversation, the checks, the card, how rules are stored.
- `02-resources.md`: resources and their actions, the hop folder, custom resources, what other people see.
- `03-client-execution.md`: how the client on a device runs an action: the checks, the box, the connectors.
- `04-grants.md`: how a request is decided, how a grant is made, and what each side sees.
- `05-onboarding.md`: how a person sets hop up: devices, the first run, connecting an agent and a person, leaving.
- `06-flow-diagram.md`: the four parts, the request flow and the connection flow as drawings.
- `07-segregation.md`: the client as a daemon with a wrapper (hop CLI, hop Mac), what the website does and what stays on the device, and other people's clients. A draft of 2026-12-29 that Ashish has not answered yet; what was built from it is in `proposed-note-edits.md`, SG1 to SG8.
- `hop-design.md`: the design reference for the owner's app: principles, words, tokens, components, every room.

Where these notes disagree with the code or with any other doc, the notes win. Ashish edits them himself, so re-read a note before changing it. Do not edit `00-overview.md` without asking first, and show the exact lines before and after for any change to a note. A change a build needs goes into `design/proposed-note-edits.md` for him to answer, not into the note.

How it works today is in `docs/`; `docs/internals.md` is the exact fit between the parts, with every shape and sentence. Where `docs/` and the notes disagree, the notes win. What is open is in `TODO.md`, which is not in git (it stays on Ashish's Mac). Some of the build's plans (the old folder `impl/`) are in git history.

## What this is

Hop lets other people's agents use what a person shares, only as far as that person allows.

- **A resource** is something an owner shares: a file or a folder in the hop folder of a device, a folder linked where it is on the device (read and ask only), or a custom resource. **An action** is what may be done with it: read, ask and write for a file or folder. Every action starts switched on, which only makes it requestable; switching one off hides it.
- **A device** is one install of the client, set up when the owner signs in on it. **The client** on each device registers that device's resources, runs the requests the server hands it, and serves the app. The owner's app is the UI for the client.
- **A request** is only the asking: an agent asks for one action on one resource of one of its owner's connections. The server decides. Only a grant lets a request through. With no grant, the newest rule that covers the moment answers for the owner; with no rule the request waits and the owner is asked. Allow makes a grant, Deny refuses. A rule is the owner's answer given in advance to a grant request.
- An allowed request runs on the device that holds the resource. Read hands back a copy. Ask and write run Claude Code in a fresh box: a throwaway copy of the resource, wrapped in macOS's sandbox. Ask sends back only an answer; write saves a new version next to the original.
- A custom resource is set up by Claude Code on the Mac that will run it, through `hop mcp` (the MCP server `hop-device` that Connect adds to Claude Code): it checks and dry-runs the draft there, and the server keeps a copy as an agent's request that the owner approves on any device or the web. Each action then runs as one call of one tool of one MCP server, with arguments hop's code fills from the typed values, let through by hop's own hook (`hop check-call`). For Google Calendar and Google Drive hop carries the drafts itself (`integrations.go` in the client): when Claude Code has the connector, one click at the door sets it up and is the owner's approval.
- The asker's agent talks to the server over MCP (`/mcp`, the tools `hop_offers` and `hop_request`). An agent that takes MCP tasks (Claude Code, on the protocol of 2026-07-28) is answered with a task, is told the result by itself, and can take the request back; any other agent gets a result that had to wait the next time it sends the same request.

Every access check and decision is the server's. The client checks a run against its own list before it runs it, and runs nothing else.

## Layout

| Path | What |
|---|---|
| `hop-backend/` | The server, Go: accounts, Google sign in, connections, devices, resources, requests, grants, rules and the rule conversation, the agents' drafts of custom resources, the free-text screen, `/mcp`, OAuth. Go commands for it run from here |
| `hop-mac/` | The Mac app, `Hop.app`: a small Swift shell (the window, the menu bar item) with the client and the app's pages inside it. It starts `hop app` and shows its door. `build.sh` makes `build/Hop.app` and `build/Hop.dmg`. `hop-mac/README.md` |
| `hop-client/` | The client, Go with the standard library only: one binary, `hop`, for macOS and Linux (the daemon: `hop run`, and `hop app` inside the Mac app; hop CLI: `hop init`, `hop service`, `hop open`, and `hop status`, `connect`, `disconnect`, `link`, `unlink` and `signout`, which ask the hop run through its local door; `hop mcp`, which Claude Code starts to set up custom resources, and `hop check-call`, the hook of a custom run), the box, the Claude Code connector, the local door that serves the app |
| `hop-frontend/` | The app: React, Vite, TypeScript. Through the client's door, on its own with a sign in, or with the sample world (`VITE_FIXTURES=1`) |
| `e2e/` | The end to end run: a Go module, standard library only. A real server, real clients, every example of `04-grants.md` |
| `design/` | What hop should be: the notes `00` to `07`, `hop-design.md`, `proposed-note-edits.md` (what the build assumed, and proposed line changes, for Ashish to answer), and `app-canvas/`, the screens of the app as designed. The app is built to them |
| `docs/` | How it works today: `internals.md` (the fit between the parts: data, shapes, sentences), `contract.md` (every HTTP endpoint, with curl), `db.md` (the schema), `client.md` (the client, its files, the box, the connector, the door), `startup.md` (settings, running it all on one Mac, every test), `selfhost.md` (`deploy/dev`) |
| `docs/research/` | Papers read for hop, and experiments. Background only |
| `deploy/dev/` | Hop on your own Wi-Fi, to try it: `up.sh` starts the server, which serves the app, and MySQL in Docker, on plain http; `down.sh` stops it. `docs/selfhost.md` |
| `deploy/prod/` | Hop on a server with a domain, the way the live site runs: the server, Caddy with real certificates, MySQL and Phoenix in Docker. `up.sh` starts or updates it on the server; `ship.sh` sends the last commit there from your computer and runs it. `deploy/prod/README.md` |
| `private/` | Not in git: Ashish's own notes, and the record of the live server (`private/live-server.md`) |

## What must not come back

The old policy layer and the old request path are deleted. Do not rebuild any part of them:

- No rule check, rule sync or judge in the client (decision 24). Every access check and decision is the server's. The client keeps its own run limits: it runs only its own registered actions that are on, ask and write only in a box, and only through an agent the owner connected.
- No LLM judge on a request at run time. It failed its acceptance test. The only model on a request is the free-text screen, on the question of an ask or the instruction of a write (decisions 1 and 23).
- No Cedar engine and no rule compiler. A rule is a stored row that answers a grant request.
- No request parser. A request names its resource, action and inputs itself (decisions 23 and 29).
- No built-in resource types (calendar, documents, reminder, notes, contacts). Resources come from a device's client.
- No Python daemon (`hop-daemon/`). The client is `hop-client/`.

## Commands

`docs/startup.md` has the whole of it: building, the database, the server, a client, the app, and the sample world, on one Mac from nothing.

Build, from the repo root (`build/` is ignored by git):

```bash
(cd hop-backend && GOFLAGS=-mod=readonly go build -o ../build/hop-server ./cmd/server)
(cd hop-client && GOFLAGS=-mod=readonly go build -o ../build/hop ./cmd/hop)
(cd hop-frontend && npm ci && npm run build) && rm -rf build/app && cp -R hop-frontend/dist build/app
```

The Mac app, with the client and the app inside it: `hop-mac/build.sh`. Never open it, or run any `hop`, without scratch `HOP_CLIENT_HOME` and `HOP_FOLDER`: without them it is the owner's own.

The server reads a `.env` from the folder it starts in. It needs `JWT_SECRET`, `ANTHROPIC_API_KEY` (or `HOP_FAKE_MODEL`, the fake model of the tests), MySQL running, and the database made once. Never read `hop-backend/.env`: it holds real keys.

The gates. The server's MySQL tests skip without `TEST_DSN`, and CI fails on any skip, so give them a fresh database of your own:

```bash
mysql -uroot -e "DROP DATABASE IF EXISTS hop_test; CREATE DATABASE hop_test"
(cd hop-backend && export GOFLAGS=-mod=readonly TEST_DSN='root@tcp(127.0.0.1:3306)/hop_test?parseTime=false&time_zone=%27%2B00%3A00%27' &&
  go build ./... && go vet ./... && gofmt -l . && go test ./... -count=1 && go test -race ./internal/app/repository -count=1)
(cd hop-client && export GOFLAGS=-mod=readonly && go build ./... && go vet ./... && gofmt -l . && go test ./... -count=1 && go test -race ./... -count=1)
docker run --rm --user 1000:1000 -e HOME=/tmp/home -e GOCACHE=/tmp/gocache -e GOFLAGS=-mod=readonly -v "$PWD/hop-client":/src:ro -w /src golang:1.25 go test ./... -count=1     # the client on Linux, as CI runs it
(cd hop-frontend && npm run build && npx vitest run && npm run lint)
hop-mac/build.sh --no-dmg && build/Hop.app/Contents/MacOS/Hop --check hop-mac/check-child.sh
(cd e2e && E2E=1 go test -count=1 -v -timeout 40m .)     # about 7 minutes, ports 3951 to 3957
```

Build tags that CI never runs: `live` and `phoenix` in `hop-backend/internal/app/rules` (the real model, paid; Phoenix in Docker), and `claude` in `hop-client/internal/agent` (the real Claude Code CLI). Each file says at its top how to run it.

The schema is made at start by `db.InitDB`, which never drops anything, and which refuses a database of the old server. There is no migration tool. A full reset is `DROP DATABASE` and `CREATE DATABASE` (`docs/db.md`).

## Conventions

- **Go:** the server's module is `github.com/conscience-ai/netlayer`, Go 1.25. `hop-client/` and `e2e/` are modules of their own, standard library only. In `hop-backend/` never run `go mod tidy` or `go get`; build with `GOFLAGS=-mod=readonly`.
- **HTTP:** the standard library's `http.ServeMux`, with no router library. `internal/server/routes.go` builds every repository, service and handler and registers every route.
- **Layers:** HTTP handlers call services, services call repositories. The MCP tools in `internal/app/mcp` call the requests service and a few repositories. A repository's Get method returns `repository.ErrNotFound`, checked with `errors.Is`. The user lookups `GetUserByUsername`, `GetUserByID` and `GetUserIDByUsername` return `sql.ErrNoRows` instead.
- **Shared shapes:** the wire between server and client is `internal/app/wire` in the server and `internal/wire` in the client, kept the same by hand. The app's types are `hop-frontend/src/api/types.ts`. The fixed sentences of the contract are made by code: `internal/app/words` in the server, `src/lib/words.ts` in the app (Activity's own words are in `src/lib/activity.ts`, the client's refusals in `hop-client/internal/client`). `docs/internals.md` part 6 holds the shapes, part 7 the sentences.
- **Errors:** wrap with the qualified function name, as in `fmt.Errorf("repository.RuleRepository.Revoke: grants: %w", err)`.
- **Logging:** `log/slog` with key=value pairs. Never log a question, an answer, a credential or a secret.
- **Time:** everything is UTC, and every DSN pins the session to UTC (`time_zone=%27%2B00%3A00%27`). The DSN does not set `parseTime`, so timestamps scan as strings. A time compared with `NOW()` is computed in SQL. A moment Go computes (a rule's start and end, a grant's cut) is written with `FROM_UNIXTIME(?)` and read with `UNIX_TIMESTAMP(...)`.
- **MySQL:** new columns on an existing table go through `db.ensureColumn`, new indexes through `db.ensureIndex`.
- **Auth:** the owner's routes take a web session JWT or a device credential (`hopd_...`), and read the caller from `auth.IdentityFromContext`, never from the body or query. The client's routes `/api/v1/client/*` take a device credential only. `/mcp` takes an API key (`hop_...`) or an OAuth access token; `X-Hop-Sender` works only with `DEV_TRUST_HEADER=true`.
- **LLM calls:** only `internal/app/llm/` imports a vendor SDK. `HOP_FAKE_MODEL` replaces the model in tests and the end to end run.
- **Google sign in:** only `internal/app/google/` talks to Google, with the standard library and golang-jwt. `HOP_FAKE_GOOGLE` points it at a stand-in on this computer in tests and the end to end run.
- **Words:** plain words in every user-facing string, the words of the notes ("connection", "request", never "friend" or "ask" for a request), and no em dashes.
- **Tests:** a server test that proves decision nn is `TestD<nn>_...`; one that proves row nn of the examples of `04-grants.md` is `TestEx<nn>_...`. CI reads that list from the source and fails if one did not pass.

## Deploy

Two setups, kept apart: `deploy/dev/` is hop on your own Wi-Fi, on plain http, to try it (`docs/selfhost.md`). `deploy/prod/` is hop on a server with a domain (`deploy/prod/README.md`). Each has its own `up.sh`, its own compose file and its own `.env`.

The live site, `https://hop.ashpect.me`, runs Version 1 since 2026-12-16, from `deploy/prod/`: the server, Caddy, MySQL and Phoenix in Docker on one machine (`private/live-server.md`, not in git). The data of the old build was deleted that day at Ashish's word; nothing was carried over. The file `~/hop/COMMIT` on the machine names the commit that runs.

A push deploys nothing. To update the live site, from the repo: `deploy/prod/ship.sh -i <key> <user>@<server>`. It sends the last commit to a fresh folder there, keeps `.env`, and runs `deploy/prod/up.sh`. Update the live site only when Ashish says so, and never print its `.env`. CI (`.github/workflows/ci.yml`) runs on every push to `main` and on every pull request.

A release of the Mac app is a tag: `.github/workflows/release.yml` builds `Hop.dmg` from the tagged commit and attaches it to a GitHub release, which the README's download link points at (`hop-mac/README.md`, "Release"). Make one only when Ashish says so.

There is no migration tool. `db.InitDB` adds what is new at start, never drops anything, and refuses a database of the old server.
