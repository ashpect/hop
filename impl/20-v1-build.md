# The Version 1 build of 2026-12-16

Written by Jarvis for the builders, on the night Ashish asked for an end to end build from the notes. The notes `00` to `06` at the repo root are the design. This file says how they are built: what is kept, what is new, and what was assumed where a note leaves a point open.

Where this file and a note disagree, the note wins. Nobody edits a note in this build. A needed change to a note goes into `proposed-note-edits.md` at the repo root, with the line before and after.

## What gets built

| Part | Folder | Language | State |
|---|---|---|---|
| The server | `hop-backend/` | Go | Kept and reworked |
| The client | `hop-client/` | Go, one binary named `hop` | New. It replaces `hop-daemon/` |
| The app (the UI for the client) | `hop-frontend/` | React, Vite, TypeScript | Rebuilt to the canvas |
| The old daemon | `hop-daemon/` | Python | Removed once the client passes its tests |

Not in this build: deployment, the native macOS window and menu bar item, pushing a result to the asker's agent (decision 31 says to try channels in Claude Code: later), custom resources on the client, open runs, phones, other agents than Claude Code.

## The server

Keep what works: accounts and sign in, usernames, connections, API keys, OAuth for `/mcp`, the MCP server, the rule conversation (Eino, Haiku 5.5), tracing, the layout of handlers, services and repositories, `db.InitDB`.

Remove: the request parser (`internal/app/ai`), the five built-in resource types and their permissions, capability sync, `hop_setup` as a receiver, the old daemon protocol and job queue where the new contract replaces them, and anything only the removed parts use.

Build, to the notes:

1. **Devices.** A device is `hop@username-devicename`, unique. It is set up when the owner signs in on it (decision 40). The existing device login flow can serve as "signing in". A device has: online or last seen, and an "Answer requests" switch. A second device with the same name gets a number. Rename changes the shown name only.
2. **Resources.** One table of resources for all kinds: owner, device, name (unique for an owner), kind (`file`, `folder`, `custom`), what it is (such as "File · 14 KB"), and a list of actions. An action has: a name, what it needs (`nothing`, `question`, `instruction`, or typed parameters: `date`, `number`, `one_of` with a list), what it gives back (`text`, `file`, or named fields), and its switch, off at the start. The same register endpoint takes files and custom resources (decision 41). The server never holds a path or the prompt of an action.
3. **What a connection sees** (decision 30): every resource of the owner that has an action on, with only those actions, each with what it needs and gives back. Never the device, the kind of run, a path or a size.
4. **Requests** (decisions 29 to 32, and `04-grants.md`). A request names the owner, the resource, the action, what the action needs, and the period the asker wants (once, a time span, no end). The order of checks: connection, the action is on, the free-text screen, then grant, then rule, then the owner. No parser reads a request (decision 23). The screen runs only on a question or an instruction and uses the LLM.
5. **Grants** (decisions 10, 11, 33 to 36). One grant per person, resource and action. A request with a live grant goes through and makes no grant. A grant is requested only when there is none, for the period the asker names. Once is a grant that one run uses up. A rule-made grant never runs past its rule's end. A new grant ends where a deny rule starts to answer. Each grant records whether the owner or a rule made it, and which rule.
6. **Waiting, and after** (decision 31). While a request waits the asker is told "Access request not approved yet." When the owner allows, the server makes the grant and sends the kept request to the device at once. The result is stored. The asker's agent gets it the next time it sends the same request, and the action is not run a second time. Pushing is not built.
7. **Running** (decisions 24, 38). The server sends an allowed request only to the device that holds the resource. If that device is offline or its switch is off, nothing runs and the asker is told "The owner's device cannot be reached right now." A grant that was made stays. A run has two minutes.
8. **Ask** (decision 39). A grant on ask lets questions through. A budget of 10 questions a week for each person on each resource, set in configuration. Every question and its answer is kept for the owner's Activity, with its number in the week.
9. **Rules** (`01-policy-addition.md`). The preset names a resource and an action from the owner's own list. Least access as 01 says: a deny with no action blocks every action, a deny on read also blocks write and not ask, an allow with no action gives read and asks about write, and on a resource with no read Hop asks which action. An action that is off: Hop says so before the card. The card's wording as in 01. `remove_rule` with the `fetch_rule` tool and rule names in English words. Saving a deny rule revokes or cuts the grants it covers, and the card says so first. Overlap: the newest rule wins, the older rule is never changed, and the card says what changes. After Accept the reply is the line 01 gives.
10. **Revoking** (decisions 14, 25, 28). Revoke on a grant. Revoke on a rule, which ends the grants it made. "Revoke everything" for a person: all their grants and every allow rule about them, deny rules stay. Removing a connection as decision 28 says.
11. **What the owner's app needs:** Home (waiting, open now, lately, devices), Requests (from people, answered today), Resources (the list by device with the On, Off and All filter and search, a resource's page with switches, shared with, lately), People (the list, a person's page with what they hold, what the owner holds of them, hops, rules), Rules (the conversation, active, ended, lately, ends soon), Activity (hop in, hop out, one exchange), Devices (the list, one device with its switch, rename, remove). And for every client of the owner: what waits, by polling.
12. **The asker's side, over MCP.** Three things: read what a connection offers (by username, and a name that fits two connections gets both back), send a request, and get the answer. The words the asker's agent is told are in `04-grants.md`, plus the four sentences of its open point 4.
13. **The log.** When a rule refuses: "Your rule denied Sana Kapoor read on project-atlas" (decision 20). Activity keeps what was requested of the owner and what the owner's agents requested of others.

Custom resources on the server are real in this build: the register endpoint takes them, connections see them, requests for them check typed parameters, and an allowed request is sent to the device. The tests prove it with a test client that registers one and answers it.

## The client

One Go binary, `hop`, in `hop-client/`, with its own `go.mod`. It keeps everything it owns under one folder, `~/.hop-client` by default, and the hop folder is `~/Desktop/hop` by default. Both can be set, and every test sets both to a scratch place. Ashish's real daemon lives in `~/.hop` under launchd: the client never reads, writes or stops anything there, and it does not use the command name of the installed daemon in any test.

1. **`hop init`**: signs the owner in against a server address, registers the device, makes the hop folder.
2. **`hop run`**: keeps a connection to the server (polling is fine), watches the hop folder, registers each item at its top as a resource with read, ask and write, all off, and takes it off when it leaves. It runs the requests the server sends, and before each run it checks by itself: the resource is its own, the action exists and is on, what was sent fits what the action needs, and the device's switch is on.
3. **read**: hands back a copy of the file, or of the folder as one package. Nothing runs.
4. **ask and write**: a fresh box for each request: a throwaway copy of the resource in a temp folder, destroyed after. The agent runs against the box only. With Claude Code: `claude -p`, started by the client with nothing but file tools on the box (read tools for ask, read and edit tools for write), no shell, no web tools, no network tool of any kind, the owner's own Claude Code settings, hooks, plugins and memory not loaded as far as the CLI allows, a cheap model by default, and a time limit of two minutes. The whole process is wrapped in macOS `sandbox-exec` so that it can read only the box and what the CLI itself needs, and write only the box. If the wrap cannot be made to work with the CLI on this Mac, the run falls back to the CLI's own limits, and that is written down in `proposed-note-edits.md` as a gap.
5. **What leaves a box:** for ask, the answer as plain text. For write, a new version saved next to the original in the hop folder (`name.v2.md`, or `name.v2/` for a folder), which shows up as its own resource with every switch off. The asker is told a new version was saved.
6. **Left out of a copy:** `.git`, `.env` files, and what `.gitignore` excludes.
7. **A custom resource** sent to this client is refused: this client does not run them yet.
8. **The app:** `hop run` also serves the built app on `127.0.0.1` and passes its calls on to the server as the signed-in owner, so the app needs no second sign in. This local door must be safe: it answers only on the loopback address, checks the Host and Origin of every call, and needs a secret that only `hop open` hands to the browser. `hop open` opens the app.
9. **The agent connector** is a small interface, with Claude Code as the first one, and a fake one for tests that answers from a script.

## The app

`hop-frontend/`, rebuilt to the canvas in `design/app-canvas/` and the rules in `hop-design.md`: the rooms Home, Requests, Resources, People, Rules, Activity, Devices and the first run, with the same words, colours, type and spacing. Where the canvas and the notes disagree the notes win, so: no Undo, no screens where a device waits to join, the Ask switch reads "Sends back only an answer. Each person has a weekly budget of questions.", and "connections" and "requests" in place of "friends" and "asks". Custom resources show when the server has them. "From your agents" stays empty.

It works in two ways: opened through the client (no sign in), and by itself against a server with the sign in it has today. The old landing page and the old pages go.

## Tests

- **The server:** Go tests against MySQL, on a database of the builder's own (`hopv1_<name>`), dropped after. Every decision of 00 that the server carries has a test that names it.
- **The client:** Go tests with a test server and the fake agent, and one real box test with `sandbox-exec`.
- **The app:** type check, build, and tests of the pieces that hold logic.
- **End to end,** as a script kept in the repo (`e2e/`): a real server on a scratch database and port, two people who connect, a real client with a scratch home and hop folder, and the flows of the examples table in `04-grants.md`, row by row, plus a rule made through the conversation, a custom resource through a test client, a device that is off, and the question budget. The rule conversation and the screen use a fake model in this script. One short run of each against the real model, and one real `claude -p` ask in a box, are done once by hand at the end and written down.

## Assumed where a note leaves a point open

These follow the proposed answers in the notes' "Open points". Each is listed again in `proposed-note-edits.md` so Ashish can say no.

| Point | Assumed |
|---|---|
| 02, 1 | 10 questions a week for each person on each resource |
| 02, 3 | An action switched off: nothing runs, grants stay and run down, the asker is told "Denied by the owner." |
| 02, 4 | A resource that goes away: it leaves the list, its grants end, rules about it stay and answer nothing |
| 02, 5 | "Add resource" tells the owner where the hop folder is |
| 02, 6 | A copy leaves out `.git`, `.env` files and what `.gitignore` excludes |
| 02, 7 | A write saves a new version next to the original, as its own resource, all off |
| 02, 8 | A name is unique for an owner. A second one of the same name carries its device's name |
| 02, 9 | The hop folder is `hop` on the desktop |
| 02, 10 | An action holds a name, what it needs, what it gives back, and its switch |
| 03, 1 and 2 | A run has two minutes. A failed run tells the asker "The request could not be completed." |
| 03, 3 | A device runs four requests at a time, the rest wait |
| 03, 4 | The server keeps each question and answer. A file from a read passes through and is not kept. A folder goes as one package of at most 50 MB |
| 03, 7 | A device's identifier is fixed when it joins |
| 03, 8 | The asker's agent names a username. Two matches: it is told both |
| 04, 1 | With no push, the stored result is handed over with the next same request, and nothing runs twice |
| 04, 2 | A request waits 24 hours, then lapses |
| 04, 3 | A rule accepted while a request waits answers that request at once |
| 04, 4 | The four sentences as proposed |
| 04, 5 | Edit on a saved rule opens the rule screen with a sentence in the chat box, like "Set a rule". It changes nothing by itself. The card that follows replaces that rule: its Accept saves the new rule and revokes the old one in one step, as proposed (added by the fix of review finding F2) |
| 05, 3 | Everyone installs the client. An asker with an agent alone still works over MCP with an API key, as today |
| 05, 4 | A wish to connect shows in the People room with Accept and Decline |
| 05, 5 | Signing in is the device login flow the server has today |

## How the work is done

- Branch `v1-build`, cut from `main` on 2026-12-16. Nothing was pushed during the build, and `main` was not touched. It was merged into `main` and pushed afterwards, at Ashish's word.
- Each builder works in its own git worktree and branch under the scratchpad and commits there as it goes. An integrator merges them into `v1-build`.
- Never: `go mod tidy`, `go get`, `-mod=mod` in `hop-backend/` unless the build spec of that step says a dependency is needed. Never read `hop-backend/.env`, and never grep with an env glob. Never touch `~/.hop`, `launchctl`, or an installed `hop` command. Own test databases and ports. No docker prune. No push.

## As built

Written by the join of the three parts (branch `build/join`), facts only.

What exists:

| Folder | What |
|---|---|
| `hop-backend/` | The server, to `impl/21-contract.md` parts 2 to 5, 7 and 8. The old request parser, receivers, pairing, daemon protocol, built-in resource types and the tools `hop`, `hop_status`, `hop_setup`, `hop_sync_capabilities` are gone. The asker's MCP tools are `hop_offers` and `hop_request` |
| `hop-client/` | The client: one Go binary (`cmd/hop`: `hop init`, `hop run`, `hop open`), standard library only, with the local door that serves the app |
| `hop-frontend/` | The app: Home, Requests, Resources, People, Rules, Activity, Devices and the first run, through the client's door or on its own with a sign in |
| `e2e/` | The end to end run: a Go module, standard library only. Its README says how to run it |
| `hop-daemon/` | Removed |

`impl/21-contract.md` says what the code does, with the builders' differences folded in. `proposed-note-edits.md` holds every gap and proposed line of the build.

Build:

```bash
cd hop-backend && GOFLAGS=-mod=readonly go build -o <bin>/hop-server ./cmd/server
cd hop-client && GOFLAGS=-mod=readonly go build -o bin/hop ./cmd/hop
cd hop-frontend && npm ci && npm run build && rm -rf ../hop-client/bin/app && cp -R dist ../hop-client/bin/app   # or set HOP_APP_DIR
```

The gates:

```bash
# the server: a fresh database of your own
mysql -uroot -e "DROP DATABASE IF EXISTS hopv1_gate; CREATE DATABASE hopv1_gate"
cd hop-backend && export GOFLAGS=-mod=readonly
go build ./... && go vet ./... && gofmt -l .
TEST_DSN='root@tcp(127.0.0.1:3306)/hopv1_gate?parseTime=false&time_zone=%27%2B00%3A00%27' go test ./... -count=1
TEST_DSN='root@tcp(127.0.0.1:3306)/hopv1_gate?parseTime=false&time_zone=%27%2B00%3A00%27' go test -race ./internal/app/repository -count=1

# the client
cd hop-client && export GOFLAGS=-mod=readonly
go build ./... && go vet ./... && gofmt -l . && go test ./... -count=1 && go test -race ./... -count=1

# the app
cd hop-frontend && npm run build && npx vitest run

# end to end (needs the app built, and MySQL as root with no password)
cd e2e && E2E=1 go test -count=1 -v -timeout 40m .            # about 6 minutes
```

The end to end run is one test, `TestE2E`, with 38 subtests when `E2E_DEV_SERVER=1` (37 without it, which leaves out the walk through the dev server): the 17 rows of the examples table of `04-grants.md` in order, and the scenarios `impl/21-contract.md` 9.3 lists. Each subtest's name carries the decision (`D<nn>`) or row (`Ex<nn>`) it proves. It uses the fake model and the fake agent: the real model for the screen and the rule conversation, and Claude Code in a box against the real model, are not part of it.

CI (`.github/workflows/ci.yml`) runs the server's, the client's and the app's gates. The end to end run is not in CI.
