# hop-client

Hop's own client for a device (`03-client-execution.md`, `docs/internals.md` part 4). One Go binary, `hop`, standard library only. It replaces `hop-daemon/`.

```bash
cd hop-client
go build -o bin/hop ./cmd/hop
bin/hop init --server http://127.0.0.1:3931     # sign in in the browser, set this device up, make the hop folder
bin/hop run                                     # the daemon: register the hop folder, run requests, serve the app on 127.0.0.1:3941
bin/hop status                                  # hop CLI: ask the hop run what runs here; also connect, link, unlink, signout
bin/hop open                                    # open the app through the running hop run
bin/hop service install                         # keep hop run going in the background
```

The one binary is the daemon (`hop run`, and `hop app` inside Hop.app) and hop CLI, the commands that set the daemon up through its local API (`design/07-segregation.md`). It builds for macOS and Linux; `install-cli.sh` at the repo's root installs it on Linux from a release. `docs/client.md` has every command, the service, and what differs on Linux.

Call the binary by its full path. The command name `hop` on this Mac's PATH belongs to the old daemon.

## What it does

- **`hop init`** starts the device sign in (`/api/v1/device/start`), prints the code and opens the approval page (not with `--no-browser`), polls until the owner approves, registers the device (`POST /api/v1/devices`), and keeps the server address, the device and its credential in `<home>/config.json` (mode 0600). It makes the hop folder. A plain `http` address that is not on this Mac or a home network first gets `This address is not encrypted. Use it only on a network you trust.`, and it goes on.
- **`hop run`** registers each item at the top of the hop folder as a resource with read, ask and write, every action on, keeps it the same resource when it is renamed, and takes it off when it leaves (it looks every 3 seconds). Hidden items and links are never resources. A folder is one resource with everything inside it. It polls `GET /api/v1/client/work` and runs four requests at a time; the rest wait on the server.
- **Before each run** it checks by itself: this device's "Answer requests" switch is on, the resource is in its own list and is a file or folder (a custom resource is refused), the action exists and is on, and what was sent fits what the action needs. For an ask or a write, Claude Code must be connected through the app (Connect): before Connect, and after Disconnect, the client never starts it (05, "Leaving"). A failed check runs nothing and reports `refused` or `halted`.
- **read** hands back the file, or the folder as one zip package (`<folder>.zip`), at most 50 MB. Nothing runs.
- **ask and write** run in a fresh box: a temp folder holding a copy of the resource only, removed after the run, also when it fails, runs out of time or the server stops it. Boxes live in a folder of this client home's own, `hop-boxes-<16 hex>` in the system's temp folder, made on demand and closed to other users; at start the client removes what a hop of this home left there. A copy leaves out `.git`, `.env` files, what the `.gitignore` files exclude, and links. A run has two minutes, or less: it ends 30 seconds before the server's deadline. Ask sends back only the answer. Write keeps the changed copy hidden in the hop folder (`.hop-new-<request id>.name.v2.md`) until the server took the result, then puts it next to the original as `name.v2.md` (or `name.v2/`), which then shows up as its own resource with every action on; the owner's version is never touched.
- **The work poll** names the runs the device holds, and the new versions waiting for the server's word (`running=<id>,<id>`). The server answers which to stop (the run is killed, its box deleted, nothing posted, a waiting version deleted) and which results it took (the waiting version is put in place). An older server answers neither, and every waiting version is put in place.
- **The local door** (`hop run`, `127.0.0.1:3941`) serves the built app from `HOP_APP_DIR` and passes `/api/v1/*` on to the server with the device credential, so the app needs no second sign in. Every call must have `Host: 127.0.0.1:<port>`; a call other than GET and HEAD must come from `Origin: http://127.0.0.1:<port>`, and a GET that names another origin is refused too; every `/api/` and `/local/` call needs the door's key in the `X-Hop-Door` header. Only the page of `hop open`'s address hands the key to the app, which keeps it in its origin's storage, where no page on another port can read it; the address works once. The key is never a cookie, since a browser sends a cookie of 127.0.0.1 to every port of it. `/api/v1/client/*` is not passed on. The door also has `GET /local/v1/status`, `POST /local/v1/agents/connect` and `/disconnect` (adds hop to Claude Code with a key of its own), `POST /local/v1/open-folder`, `POST /local/v1/folder/move` (moves the hop folder itself into another folder on the same disk, with its name; the server's list stays the same; refused when `HOP_FOLDER` or `--folder` gave the folder), `POST /local/v1/welcome/done`, and for Change server `POST` and `GET /local/v1/server/change` and `POST /local/v1/server/stop` (`docs/client.md`).
- **`hop app`** (inside Hop.app) serves the same door, and signs this Mac in through it: `POST /local/v1/setup` signs in and adds the device, with no folder yet (`GET /local/v1/status` then has `"step":"folder"`); `POST /local/v1/setup/folder` takes the hop folder, `~/Desktop/hop-shared` as it is (made when it is not there), or a folder the owner picked first with `POST /local/v1/setup/folder/choose`, and hop runs. The same account on the same server gets its device back (the kept `device_id`), its hop folder and Claude Code, with no folder step. `POST /local/v1/signout` (only `hop app`) signs the device out at the server (`POST /api/v1/client/signout`), keeps all of `config.json` but the credential, takes hop's entry out of Claude Code and waits for a sign in; the device stays on the server with its resources, switches and grants, and the hop folder is not touched. It also asks GitHub for the newest Hop, 30 seconds after it starts and every 6 hours, and `GET /local/v1/status` gives it as `latest` (`docs/client.md`, "Updates").
- **Change server** (Settings in the app) runs the sign in of `hop init` against another server, and opens its approval page (not with `hop run --no-browser`, which opens nothing on this Mac: the app links the page). Until the owner approves it there, the device stays on its server. Then the client adds the device there, writes the new `config.json` (same hop folder), re-makes Claude Code's entry if it was connected, and the door, the watcher and the runner go on there without a restart.

## Settings

| Setting | Flag | Default |
|---|---|---|
| `HOP_CLIENT_HOME` | `--home` | `~/.hop-client` |
| `HOP_FOLDER` | `--folder` | the one `hop init` kept, else `~/Desktop/hop-shared` |
| `HOP_DOOR_ADDR` | `--door` | `127.0.0.1:3941` (127.0.0.1 only) |
| `HOP_APP_DIR` | `--app` | the folder `app` next to the binary |
| `HOP_CLAUDE_BIN` | | `claude` on the PATH, else `~/.local/bin/claude` |
| `HOP_CLAUDE_MODEL` | | `haiku` |
| `HOP_SANDBOX` | | on; `off` runs Claude Code with its own limits only |
| `HOP_FAKE_AGENT` | | off. A script that answers in place of Claude Code (part 8.2 of the contract); tests only |
| `HOP_UPDATE_URL` | | GitHub's newest release. For tests only: an address on this computer that answers as GitHub's `/releases/latest` does; `hop app` only |

`hop open` uses the same `--door` as `hop run`.

## The Claude Code connector

Each ask or write starts the CLI once, in the box, with the question or instruction on standard input (never on the command line):

```
/usr/bin/sandbox-exec -p <profile> -D HOME=<home> -D CLI=<the CLI's folder> -D BOX=<box> -D TMP=<run temp> \
  <claude> -p --model haiku \
  --tools Read,Glob,Grep --allowedTools Read,Glob,Grep          (write: Read,Glob,Grep,Edit,Write) \
  --permission-mode dontAsk --permission-prompts none \
  --strict-mcp-config --safe-mode --restricted \
  --no-session-persistence --disable-slash-commands \
  --max-turns 16 --max-budget-usd 0.50 --output-format text \
  --append-system-prompt <a fixed note>
```

The working folder is the box. The environment is built from nothing: `HOME`, `USER`, `PATH`, `TMPDIR` and `CLAUDE_CODE_TMPDIR` (the run's own temp), `LANG`, `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`, `DISABLE_AUTOUPDATER=1`, and from the client's own environment only `ANTHROPIC_*`, `CLAUDE_CODE_OAUTH_TOKEN` and `CLAUDE_CONFIG_DIR`. The profile (`internal/agent/claude.go`) is a second wall, for the day the CLI's own limits fail. The run reads the box, its temp folder, the system and what the CLI needs to start and sign in (its own folder, `~/.claude`, `~/.claude.json`, the login keychain), but not `~/.claude/projects` (the owner's sessions) or `~/.claude/history.jsonl` (typed prompts). It writes only the box, its temp folder and the login keychain, where the CLI renews its sign in: nothing in `~/.claude` or `~/.claude.json`, so a run cannot change how the owner's own Claude Code starts, what it remembers or which MCP servers it runs, nor rename the closed files open. It starts only the CLI and `/usr/bin/security`: no shell, and nothing it wrote. It reaches the network on port 443 only (and the port of `ANTHROPIC_BASE_URL` when set). Still open to it: the rest of `~/.claude`, `~/.claude.json` (the owner's MCP settings, which can carry keys), the login keychain through `/usr/bin/security`, and the system's services (`proposed-note-edits.md`, GC3). The wrap fits the native install of Claude Code; an npm install starts `node` from outside the CLI's folder and needs `HOP_SANDBOX=off`.

`hop run` is unattended. A run renews Claude Code's sign in when it ran out, as Claude Code itself does; one that ended for good needs you. For a `hop run` that must never wait for that, make a long-lived token with `claude setup-token` and start `hop run` with `CLAUDE_CODE_OAUTH_TOKEN` set.

## Tests

```bash
cd hop-client
go build ./... && go vet ./... && gofmt -l . && go test ./... -count=1 && go test -race ./... -count=1
```

The tests use a fake hop server (`internal/client/fakeserver_test.go`) and the fake agent, and two tests run the real `/usr/bin/sandbox-exec` with harmless commands (the test binary itself stands in for them, since macOS kills a copy of a system tool run from another folder). Two tests run the real Claude Code CLI and are never part of the gate:

```bash
go test -tags claude -run TestClaudeCLIWithAFakeModel -v ./internal/agent             # free: the CLI against a local fake model on 127.0.0.1:3943 (HOP_FAKE_MODEL_ADDR moves it)
HOP_CLI_ACTION=write go test -tags claude -run TestClaudeCLIWithAFakeModel -v ./internal/agent
HOP_REAL_MODEL=1 go test -tags claude -run TestClaudeRealModel -v ./internal/agent    # paid: one question to the real model as your own Claude Code
```
