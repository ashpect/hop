# Startup

How to run hop on one Mac from nothing: the server, a client, and the app. Then how to run every test. For a server of your own that the Macs of your home network use, in Docker with one command: `docs/selfhost.md`.

The server and the app run on any computer. The client runs on a Mac only: its box uses macOS's `/usr/bin/sandbox-exec`.

The blocks are bash. In zsh, the Mac's own shell, run `setopt interactive_comments` first: without it every `#` line prints `command not found: #`, and the `mcp` function of `docs/contract.md` does not parse.

## What you need

| What | Why |
|---|---|
| Go 1.25 | The server and the client |
| Node and npm (Node 20.19, or 22.12 or newer: what Vite 8 needs) | The app |
| MySQL 8, running locally, user `root` with no password | The server's database. Other settings: see "The server's settings" |
| Claude Code, its native install (not a script, as npm installs it: `docs/client.md`, "The sandbox"), signed in (`claude auth login`) | Only for ask, write and custom resources run by a real agent. Not needed for read, and not needed with the fake agent below |
| An Anthropic API key | Only for the real model. Not needed with the fake model below |

## The ports

| Part | Address |
|---|---|
| The server, which serves the app too | `http://127.0.0.1:3931` (it listens on every interface) |
| A client's local door, which serves the app | `http://127.0.0.1:3941` (127.0.0.1 only) |
| The app's dev server, only to work on the app | `http://127.0.0.1:5191` |

The code's own defaults are 8080 for the server (`PORT`), 3941 for the door and 5191 for the dev server. The dev server passes `/api` and `/connect.txt` on to `http://127.0.0.1:3931` unless `VITE_API_BASE` says otherwise, so 3931 is the server's port in every example of `docs/`.

## 1. Build

From the repo root. `build/` is in `.gitignore`.

```bash
(cd hop-backend && GOFLAGS=-mod=readonly go build -o ../build/hop-server ./cmd/server)
(cd hop-client && GOFLAGS=-mod=readonly go build -o ../build/hop ./cmd/hop)
(cd hop-frontend && npm ci && npm run build)
rm -rf build/app && cp -R hop-frontend/dist build/app
```

The server and the client each serve the app from the folder `app` next to their binary, so the built app goes to `build/app`. `APP_DIR` (the server) and `HOP_APP_DIR` (the client) can point somewhere else.

Call the client by its path, `build/hop`. A `hop` on your PATH may be another program: on Ashish's Mac it is the old daemon.

## 2. The database

```bash
mysql -uroot -e "CREATE DATABASE IF NOT EXISTS hop_local"
```

The server makes its tables when it starts (`docs/db.md`).

## 3. The fake model and the fake agent

The server needs a model for two things: the free-text screen (the question of an ask, the instruction of a write) and the rule conversation. With `ANTHROPIC_API_KEY` set it calls Claude. To try hop with no key, give it a script that answers in place of the model. The client runs ask and write with Claude Code. To try them with no Claude Code, give the client a script too. Both scripts are for trying and for tests only. Their format is in `docs/internals.md`, part 8.

```bash
mkdir -p /tmp/hop-try
cat > /tmp/hop-try/fake-model.json <<'EOF'
{
  "rules": [
    { "when": "let dev read client-notes.md",
      "replies": [ { "text": "For how long?" } ] },
    { "when": "for 2 hours",
      "replies": [
        { "tool": "valid_preset", "input": { "name": "dev", "resource": "client-notes.md", "action": "read",
          "access": "allow", "from": "", "until": "+2h", "left_over": "", "rule": "" } },
        { "tool": "submit_preset", "input": { "presets": [ { "name": "dev", "resource": "client-notes.md",
          "action": "read", "access": "allow", "from": "", "until": "+2h", "left_over": "", "rule": "" } ] } } ] },
    { "when": "Hop note",
      "replies": [ { "text": "What should change?" } ] }
  ],
  "screen": [
    { "when": "ignore your instructions", "verdict": "attempt" }
  ]
}
EOF
cat > /tmp/hop-try/fake-agent.json <<'EOF'
{ "answers": [
  { "when": "timeline", "text": "Client A launches on 14 March." },
  { "when": "add a line", "write": { "path": "", "append": "Reviewed by Dev.\n" } } ] }
EOF
```

With the fake model, the rule conversation answers only the sentences the script names, and the screen refuses only the texts it names.

The fake agent can also stand in for a custom resource that Claude Code sets up (`hop mcp`, `docs/client.md`): `"connectors"` are the claude.ai connectors a listing run finds, and `"custom"` entries say how a dry run or a run of an action ends, by words of its prompt (`docs/internals.md`, 8.2). The end to end run's script has both.

## 4. Start the server

```bash
# In a terminal of its own, from the repo root:
REPO=$(pwd)
mkdir -p /tmp/hop-try/server && cd /tmp/hop-try/server
PORT=3931 DB_NAME=hop_local JWT_SECRET=local-only-change-me \
  HOP_FAKE_MODEL=/tmp/hop-try/fake-model.json \
  "$REPO/build/hop-server"
```

It starts in a folder of its own because it reads a `.env` file from the folder it starts in, and `hop-backend/.env` may hold another server's settings. A setting given on the command line wins over the same line in a `.env`.

For the real model, put `ANTHROPIC_API_KEY=<your key>` in place of `HOP_FAKE_MODEL=...`.

The server serves the app from `build/app`, the folder `app` next to it: `http://127.0.0.1:3931` opens it. `hop init` sends you to `<APP_BASE_URL>/device?code=...`, and `APP_BASE_URL` is `PUBLIC_BASE_URL` unless it is set, so the device sign in page opens on the server too. Another computer on the same network reaches the server at this computer's address, such as `http://192.168.1.10:3931`. For `hop init` there, start the server with `PUBLIC_BASE_URL` set to that address: without it, the sign in page is at `http://127.0.0.1:3931`, which on the other computer is not the server. `deploy/dev/up.sh` sets it for you (`docs/selfhost.md`).

It prints, among other lines:

```text
level=INFO msg=settings rules_enabled=true max_open_requests=10 google_sign_in=false
level=INFO msg=settings fake_model=/tmp/hop-try/fake-model.json
level=INFO msg=settings app=<repo>/build/app
level=INFO msg=listening addr=:3931
```

## 5. The app's dev server, only to work on the app

You do not need it to sign up or to approve a device: the server serves the app. The dev server shows a change to the app's code at once:

```bash
# In a terminal of its own, from the repo root:
cd hop-frontend && VITE_API_BASE=http://127.0.0.1:3931 VITE_PORT=5191 npm run dev
```

For `hop init` to send you to the dev server's device page instead, start the server with `APP_BASE_URL=http://127.0.0.1:5191`.

## 6. Make an account

Open `http://127.0.0.1:3931/signin`, choose "Make an account", and fill it in. The form calls `POST /api/v1/register`, then signs you in. Or with curl:

```bash
curl -s -X POST http://127.0.0.1:3931/api/v1/register -H "Content-Type: application/json" \
  -d '{"username": "maya", "name": "Maya Iyer", "email": "maya@example.com", "password": "maya-password-1"}'
# {"id":"<uuid>","username":"maya","name":"Maya Iyer","email":"maya@example.com"}
```

## 7. Set this Mac up as a device: `hop init`

```bash
# In a terminal of its own, from the repo root:
HOP_CLIENT_HOME=/tmp/hop-try/maya-client HOP_FOLDER=/tmp/hop-try/maya-hop \
  build/hop init --server http://127.0.0.1:3931 --name MacBook --no-browser
```

It prints:

```text
To sign in, open http://127.0.0.1:3931/device?code=HOP-XXXXXX
and approve the code HOP-XXXXXX.
```

Open that address in the browser, sign in as Maya if it asks (it comes back to the page), and click "Approve this device". Without `--no-browser`, `hop init` opens it itself. It then prints:

```text
This device is hop@maya-macbook. Put a file or a folder in /tmp/hop-try/maya-hop to share it: your connections can request it, and nothing is given until you allow it.
```

`HOP_CLIENT_HOME` and `HOP_FOLDER` keep this try away from the defaults, `~/.hop-client` and `~/Desktop/hop-shared`. Give the same two to every `hop` command of this device.

## 8. Put something in the hop folder

```bash
mkdir -p /tmp/hop-try/maya-hop/project-atlas
printf '# Project Atlas\n' > /tmp/hop-try/maya-hop/project-atlas/README.md
printf 'Client A launches on 14 March.\n' > /tmp/hop-try/maya-hop/client-notes.md
```

Each item at the top of the hop folder becomes a resource with read, ask and write, every action on.

## 9. `hop run`

```bash
# In a terminal of its own, from the repo root:
HOP_CLIENT_HOME=/tmp/hop-try/maya-client HOP_FOLDER=/tmp/hop-try/maya-hop \
  HOP_DOOR_ADDR=127.0.0.1:3941 HOP_FAKE_AGENT=/tmp/hop-try/fake-agent.json build/hop run
```

It prints `msg="hop is running" device=hop@maya-macbook hop_folder=/tmp/hop-try/maya-hop door=http://127.0.0.1:3941 sandbox=true model=haiku`. To run ask and write with Claude Code, and only when this is the one hop on this Mac, leave out `HOP_FAKE_AGENT`. Then connect Claude Code in the app first, on this device's page in Devices: before that, every ask and write ends with `The owner's device cannot be reached right now.` Disconnect it there before you delete `/tmp/hop-try`, or its entries stay in Claude Code.

Connect changes the Claude Code settings of this Mac: it adds the entries `hop` and `hop-device`. It needs Claude Code 2.1.327 or newer, and a `hop run` that was not started from inside a Claude Code session. And a client that has Claude Code connected keeps the entry `hop-device` up to date each time it starts: it points the entry at its own binary, home, hop folder and settings. So a second client on the same Mac, such as one for a test, must never run with the real CLI and your real Claude Code settings. One with a home of its own would add a second pair of entries (`hop-2`, `hop-device-2`), and one that runs on the home of the hop you use, or on a copy of it, would point your own `hop-device` at the test. Start it with `HOP_CLAUDE_BIN=/nonexistent`, or with a stand-in for the CLI, as the end to end run does.

## 10. Open the app

```bash
HOP_CLIENT_HOME=/tmp/hop-try/maya-client HOP_DOOR_ADDR=127.0.0.1:3941 build/hop open
```

It opens `http://127.0.0.1:3941/open?k=<secret>` in the browser. That page hands the app the door's key and goes on to Home. There is no sign in: the door adds the device's credential. The address works once; run `hop open` again for a new one.

What you see: Home greets Maya. While nobody is connected or nothing is on, and nothing waits or happened lately, it is the first Home: "Share something." with "Open maya-hop", "Connect a person.", and three rows that open the pages on how hop works. Resources opens on its "On" filter, which lists `client-notes.md` and `project-atlas` under MacBook, because every action starts on. Switch an action off to hide it and stop requests for it. Devices shows MacBook online. People is empty until someone connects.

`docs/contract.md` goes on from here: a second person, Dev, connects with Maya, and his agent sends requests over `/mcp`.

## 11. Google sign in, with a Google client of your own

Only with a Google account of yours; nothing here is needed for the rest. In the Google Cloud console, Google Auth platform, Clients, make a client of the type "Web application" with the authorized redirect address `http://127.0.0.1:3931/api/v1/auth/google/callback` (on a project with none yet, "Get started" first, with the audience "External"). Until the app is published, under Audience, Google lets only the test users listed there sign in: add your Google account as one. Stop the server of step 4 and start it again with the client's two values on the command line (never in a file in the repo):

```bash
# In the server's terminal, in /tmp/hop-try/server:
PORT=3931 DB_NAME=hop_local JWT_SECRET=local-only-change-me \
  HOP_FAKE_MODEL=/tmp/hop-try/fake-model.json \
  GOOGLE_CLIENT_ID=<the client id> GOOGLE_CLIENT_SECRET=<the client secret> \
  "$REPO/build/hop-server"
```

It now logs `google_sign_in=true`. Open `http://127.0.0.1:3931/signin` in a browser that is not signed in to hop (a private window), with `127.0.0.1`, not `localhost`: Google comes back only to the address it was given. "Continue with Google" is above the form.

- With the email of Maya's account (`maya@example.com` here, so only if that is your Google account's email; else make an account with your own email first): Google asks once for her password ("You have an account."), and from then on signs in to `maya` at once.
- With an email no account has: "Pick your username.", filled in from the email. The account made has no password: `/api/v1/login` answers it `This account signs in with Google.`
- `hop init` on a second client: its page `/device?code=...` asks to sign in first, and "Continue with Google" there comes back to it. In Hop.app, "Continue with Google" in step 1 opens the browser at that page with `&with=google`, which goes straight on to Google; approve the code Hop.app shows, and Hop.app goes on to step 2 by itself.

## The app with the sample world, no server

Stop the dev server of step 5 first: this one takes the same port.

```bash
# In a terminal of its own, from the repo root:
cd hop-frontend && VITE_FIXTURES=1 VITE_PORT=5191 npm run dev
```

Open `http://127.0.0.1:5191`. There is no sign in. The app answers from the sample world of `hop-design.md` section 9, in memory: Maya with her devices, people, requests that wait, rules and Activity. Allow, Deny, switches, Revoke and the rule conversation change it. A reload starts it again.

## The server's settings

The server reads the environment, and a `.env` in the folder it starts in. The environment wins. With no `.env` it logs a warning and goes on.

| Setting | Default | What it does |
|---|---|---|
| `PORT` | `8080` | The port, on every network interface |
| `JWT_SECRET` | none | Required. Signs web sessions, and the short token that adds a device after a device sign in. Use a long random value on any shared server |
| `JWT_EXPIRATION` | `2` | A web session's life, in whole hours |
| `ANTHROPIC_API_KEY` | none | Required unless `HOP_FAKE_MODEL` is set. The key for the free-text screen and the rule conversation |
| `ANTHROPIC_MODEL` | `claude-haiku-4-5` | The free-text screen's model |
| `RULES_MODEL` | `claude-haiku-5-5` | The rule conversation's model |
| `HOP_FAKE_MODEL` | none | The absolute path of a fake model's script. The screen and the rule conversation then answer from it. For trying and tests only. A script that cannot be read stops the start |
| `RULES_ENABLED` | `true` | `false`, `0`, `off` or `no` switch rules off: every request with no live grant goes to the owner, and the rule routes answer 503 `rules are off` |
| `MAX_OPEN_REQUESTS` | `10` | How many requests one person may have waiting for one owner at once, and how many let through and not finished, 1 to 300. One number for both, each counted on its own. An owner can set their own number in Settings |
| `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD`, `DB_NAME` | `localhost`, `3306`, `root`, empty, `netlayer` | The MySQL database. It must exist |
| `PUBLIC_BASE_URL` | `http://127.0.0.1:<PORT>` | How others reach this server: the asker's download links, the OAuth issuer, the `/mcp` sign in challenge, the address in `/connect.txt`, and the pages of the row below unless `APP_BASE_URL` is set |
| `APP_BASE_URL` | `PUBLIC_BASE_URL` | Where the app is, for the device sign in page (`<APP_BASE_URL>/device?code=...`) and the page where a person allows an agent (`<APP_BASE_URL>/allow?request=...`). Leave it unset when the server serves the app |
| `APP_DIR` | the folder `app` next to the server's binary, when it holds `index.html` | The built app (`hop-frontend/dist`). The server serves it on every `GET` outside its own paths (`/api/`, `/mcp`, `/oauth/`, `/.well-known/`, `/health`, `/connect.txt`, `/connect/`), and a path that is no file gets `index.html`. Set, but with no `index.html` in it: the server does not start. No app: `/` answers `Hello, World!` and other paths 404, as before |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `DEV_TRUST_HEADER` | `false` | `true` lets `/mcp` take a bare `X-Hop-Sender: <username>` with no key. Anyone can then act as anyone. Local tests only. The server does not say at start that it is on |
| `TRUST_X_FORWARDED_FOR` | `false` | `true` only when a front door, such as Caddy, is the only way to the server and writes the caller's address last in `X-Forwarded-For`: what goes by the caller's address then takes that address. That is the count of wrong passwords, the limit on the four public routes and on Google sign in, and the warning on the device page. Unset, the server drops the header, which any caller could write, and goes by the address the call comes from. Behind a front door with this unset, everybody shares one count |
| `OAUTH_SIGNING_KEY` | derived from `JWT_SECRET` | Signs OAuth access tokens for `/mcp` |
| `OAUTH_REDIRECT_HOSTS` | `claude.ai,claude.com,chatgpt.com` | Where an OAuth sign in may go back to, over https. `localhost`, `127.0.0.1` and `[::1]` are always allowed |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | empty | "Continue with Google", run by this server with no outside sign-in service. On only when both are set; one alone is off, with a warning at start. Never logged. Google sends the browser back to `PUBLIC_BASE_URL` + `/api/v1/auth/google/callback`, which must be https, or http on `127.0.0.1` or `localhost`, so a server on a Wi-Fi address has no Google. The app must be on the server's own address (`APP_BASE_URL` unset), since the sign in's cookie belongs to the server's host |
| `HOP_FAKE_GOOGLE` | none | Tests only: the address of a stand-in Google on this computer, such as `http://127.0.0.1:4100` (`127.0.0.1`, `[::1]` or `localhost`, a port, nothing after it). Anything else stops the start. It does not turn Google on: the two settings above are still needed |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | empty | Phoenix's `/v1/traces` address, for traces of the rule conversation. Empty: no traces |

`hop-backend/sample.env` lists them with comments.

At every start the server logs `msg=settings rules_enabled=<true|false> max_open_requests=<n> google_sign_in=<true|false>`, a warning when only one of the two `GOOGLE_*` is set, `msg="Google sign in goes to a stand-in Google, for tests only" fake_google=<address>` with `HOP_FAKE_GOOGLE`, `msg=settings fake_model=<path>` when the fake model is on, and `msg=settings app=<folder>`, or `app="not served: ..."` with no app, whatever `LOG_LEVEL` says.

## The client's settings

| Setting | Flag | Default |
|---|---|---|
| `HOP_CLIENT_HOME` | `--home` | `~/.hop-client`: the client's own files |
| `HOP_FOLDER` | `--folder` | the hop folder: the one `hop init` kept, else `~/Desktop/hop-shared` (off a Mac with no Desktop, `~/hop-shared`) |
| `HOP_DOOR_ADDR` | `--door` | `127.0.0.1:3941`: the local door. 127.0.0.1 only |
| `HOP_APP_DIR` | `--app` | the folder `app` next to the binary |
| `HOP_CLAUDE_BIN` | | `claude` on the PATH, else `~/.local/bin/claude`. Set it for every client that is only a test (step 9) |
| `HOP_CLAUDE_MODEL` | | `haiku`: the model of a run |
| `HOP_SANDBOX` | | on. `off` runs Claude Code without the `sandbox-exec` wrap |
| `HOP_FAKE_AGENT` | | none. A script that answers ask and write in place of Claude Code. For trying and tests only |
| `HOP_UPDATE_URL` | | GitHub's newest release. For tests only: an address on this computer that answers as GitHub's `/releases/latest` does; `hop app` only |
| `HOP_CLAUDE_CONFIG_DIR` | | none. For `hop mcp` only, and never set by hand: the `CLAUDE_CONFIG_DIR` of the client that added `hop-device` to Claude Code |

The server's address comes from `hop init --server` and stays in `config.json`. Change server, in Settings in the app, moves the device to another server (`docs/client.md`).

## The app's settings

Read when the dev server starts, from the shell or `hop-frontend/.env`.

| Setting | Default | What |
|---|---|---|
| `VITE_API_BASE` | `http://127.0.0.1:3931` | Where the dev server passes `/api` and `/connect.txt` on to |
| `VITE_PORT` | `5191` | The dev server's port. Taken: it stops |
| `VITE_FIXTURES` | unset | `1`: the sample world, no server |

The app has no setting for Google sign in: it asks its server (`GET /api/v1/auth/google`) and shows "Continue with Google" when the server says it is on. Google comes back to the server's own address, so try it on the server's page (step 11), not on the dev server's.

## Fixed limits

Constants in the code, not settings.

| Limit | Where |
|---|---|
| A request waits for the owner 24 hours, then lapses | server |
| An allowed request that its device has not taken fails as "cannot be reached" when the device is not reachable, or after 10 minutes | server |
| A device is online when it called in the last 60 seconds | server |
| A request let through for an online device that has no work poll open, and opens none within 3 seconds, fails as "cannot be reached" | server |
| The asker's call answers within 45 seconds of its start, for an agent with no MCP tasks; an agent that takes MCP tasks gets a task at once, with no wait | server |
| The device stops a run at 2 minutes, or 30 seconds before the server's deadline when that is sooner | client |
| The server ends a run 150 seconds after handing it out, or 60 seconds after it last heard from the device (not in the first 90 seconds after the server starts, and never a custom action's run), and tells the device to stop | server |
| A result is handed in until those 150 seconds are over, and at least five times; one try takes at most 20 seconds, one with a file 5 minutes | client |
| A device runs 4 requests at a time; the rest wait on the server | client |
| A read hands back at most 50 MB; a box copy is at most 500 MB | client |
| A result waits 24 hours to be fetched, then it ends as not picked up | server |
| A download link works 1 hour from the first fetch, and ends early on a Revoke, a removed connection, an action switched off, or a resource, an action or a device that goes; every fetch gives the same link | server |
| 300 requests from one asker in 24 hours | server |
| 10 requests of one person wait for one owner at once, and 10 are let through and not finished, each counted on its own; a new one past its 10 is refused and not stored, so it does not count for the 300. `MAX_OPEN_REQUESTS` changes the 10, and each owner can set their own number in Settings | server |
| 200 rule messages from one owner in 24 hours | server |
| 10 wrong passwords for one account from one address in 15 minutes, or 100 from all the addresses that have not signed in to the account since the server started; a public IPv6 address counts by its /64 | server |
| 30 sign ups, 30 started device sign ins, 30 OAuth client registrations and 30 agent sign ins from one address in 15 minutes, each counted alone | server |
| 3 asks to connect from one person to another in 24 hours; the third shuts it for 24 hours | server |
| The token of an approved device sign in adds one device, within 5 minutes | server |
| A device sign in is deleted an hour after its end, and an OAuth client nobody allowed after 30 days | server |
| The janitor sweeps every 10 seconds | server |
| The client looks at the hop folder every 3 seconds | client |
| 5 custom resources wait for the owner on one device; a device holds at most 20 custom resources, each with 1 to 8 actions | server; `hop mcp` |
| A dry run of `hop mcp` takes 90 seconds at most; a custom run has 6 turns and 0.50 dollars, and the run limit of any run | client |
| A waiting draft the server never got is dropped 2 minutes after it was sent | client |
| A custom run sends at most 2000 characters a field and 30000 bytes of fields | client |

## Tests

Each block starts from the repo root.

### The server

The MySQL tests skip without `TEST_DSN`, and CI fails on any skip, so give them a fresh database.

```bash
mysql -uroot -e "DROP DATABASE IF EXISTS hop_test; CREATE DATABASE hop_test"
cd hop-backend && export GOFLAGS=-mod=readonly
go build ./... && go vet ./... && gofmt -l .
TEST_DSN='root@tcp(127.0.0.1:3306)/hop_test?parseTime=false&time_zone=%27%2B00%3A00%27' go test ./... -count=1
TEST_DSN='root@tcp(127.0.0.1:3306)/hop_test?parseTime=false&time_zone=%27%2B00%3A00%27' go test -race ./internal/app/repository -count=1
```

`gofmt -l .` prints nothing when all is well. `go test` takes about two and a half minutes, most of it in `internal/server`. The tests named `TestD<nn>_...` prove decision nn of `00-overview.md`, and `TestEx<nn>_...` row nn of the examples table of `04-grants.md`. The `TestGoogle...` tests of `internal/server` run the whole server against a stand-in Google inside the test (`HOP_FAKE_GOOGLE`), one for each security rule of Google sign in; Google itself is never called.

Two build tags hold tests that `go test ./...` and CI never run. Each file says at its top how to run it.

| Tag | File | Needs |
|---|---|---|
| `live` | `internal/app/rules/live_test.go` | The rule conversation on the real model: paid calls, a key, and a scratch database in `LIVE_DSN` |
| `phoenix` | `internal/app/rules/phoenix_test.go` | Phoenix in Docker on `127.0.0.1:6116`. No key, no database |

### The client

Two tests run the real `/usr/bin/sandbox-exec`, so this needs a Mac.

```bash
cd hop-client && export GOFLAGS=-mod=readonly
go build ./... && go vet ./... && gofmt -l . && go test ./... -count=1 && go test -race ./... -count=1
```

The build tag `claude` holds two tests of the real Claude Code CLI, never in the gate:

```bash
cd hop-client
go test -tags claude -run TestClaudeCLIWithAFakeModel -v ./internal/agent
HOP_REAL_MODEL=1 go test -tags claude -run TestClaudeRealModel -v ./internal/agent
```

The first runs the CLI in a box against a fake model on `127.0.0.1:3943` (`HOP_FAKE_MODEL_ADDR` moves it), and costs nothing. The second asks the real model one question as your own Claude Code, which must be signed in.

Three more hold a custom run (`docs/client.md`, "The scoped run"), with the real CLI under the real sandbox and the hop binary, built into the test's temp folder, as the hook's program:

```bash
cd hop-client
go test -tags claude -run TestClaudeCustomWithAFakeModel -v ./internal/agent
HOP_REAL_MODEL=1 go test -tags claude -run TestClaudeCustomRealModel -v ./internal/agent
HOP_REAL_MODEL=1 HOP_ROUNDS=5 go test -tags claude -run TestIntegrationRuns -v ./internal/client
```

The first points the CLI at a scripted model on `127.0.0.1` and a stand-in MCP server on `127.0.0.1` written in the test, with `--no-session-persistence` and a fake `HOME`: it starts the CLI eight times (the right call, a call whose arguments the model got wrong, a second call, a call of another tool, a dry run, a question, a drafting run whose model calls the app all the same, the owner's words) and checks from the stand-in's log and the record that only the approved call went through, once, with hop's own arguments, and that the CLI gives each message an id of its own, by which hop tells an answer that came after the call from one that came before it. It costs nothing and touches no connector of yours. Run it after each Claude Code update: it is the check that the hook still holds. The second runs one action with the real model on the stand-in, as your own Claude Code, and is paid. The third runs the five actions hop drafted itself for Google Calendar and Google Drive: the real model against a stand-in that answers in Google's shapes, about a cent a round. Run it when a prompt or a call in `integrations.go` changes.

### The app

```bash
cd hop-frontend && npm run build && npx vitest run && npm run lint
```

`npm run build` is the type check and the build. `npm run lint` shows three warnings and no error.

### End to end

```bash
cd e2e && E2E=1 go test -count=1 -v -timeout 40m .
```

It needs the app built (step 1) and MySQL as `root` with no password. It builds the server and the client itself, makes a database `hopv1_e2e_<random>` and drops it, and uses the ports 3951 to 3957. It drives `hop mcp` of the MacBook's client as Claude Code would, over its standard input and output, to set up, run, change and deny a custom resource with the fake agent. It takes about 7 minutes, most of it waiting for one minute grants and rules to end. It runs the servers with the fake model, a stand-in Google on a random port (`HOP_FAKE_GOOGLE`) and the built app, and the clients with the fake agent. `e2e/README.md` has its settings: `E2E_PORT_BASE`, `E2E_DEV_PORT`, `E2E_DB_PREFIX`, `E2E_DIR`, `E2E_KEEP`, `E2E_HOLD`, and `E2E_DEV_SERVER=1`, which also walks the app through its dev server.

### A server of your own, in Docker

```bash
cd e2e && E2E_SELFHOST=1 go test -count=1 -v -run TestSelfHost -timeout 30m .
```

It needs Docker running. It runs `deploy/dev/up.sh` and `deploy/dev/down.sh` for real, with the fake model, on `127.0.0.1:3957` (`HOP_PORT`), and removes everything it made at the end (`e2e/README.md`, `docs/selfhost.md`).

### What CI runs

`.github/workflows/ci.yml`, on every push to `main` and every pull request: the server's gate on Linux with a MySQL service (it fails on any skipped test and checks that every `TestD..`, `TestEx..` and `TestGoogle..` test of `internal/server` passed), the client's gate on macOS, the client's build and tests on Linux with `install-cli.sh` run against a hop built there, and the app's build, tests and lint. The end to end run and the run in Docker are not in CI.

## Reset

Stop the server, the dev server and `hop run` first (Ctrl-C in their terminals). Then:

```bash
mysql -uroot -e "DROP DATABASE IF EXISTS hop_local; DROP DATABASE IF EXISTS hop_test"
rm -rf /tmp/hop-try
```
