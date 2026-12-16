# hop

Hop lets other people's agents use what you share, only as far as you allow.

- **You share resources.** A file or a folder in the hop folder of your Mac is a resource. Each has actions: read (hand back a copy), ask (answer a question about it), write (save a changed version next to it). Every action starts off. Switching one on only makes it requestable.
- **Your connections' agents send requests.** A request is only the asking: this resource, this action, for this long. Only a connection can send one, and it sees only what you switched on, never where it lives.
- **Only a grant lets a request through.** With no grant, your newest rule that covers the moment answers for you. With no rule, the request waits and you are asked: Allow makes a grant for the time asked, Deny refuses.
- **A rule is your answer given in advance.** You type it in plain English ("let Dev read project-atlas until 6 PM"), hop shows it on a card in fixed words, and nothing is saved until you click Accept.
- **Your device runs it.** An allowed request runs on the device that holds the resource. Ask and write run Claude Code in a fresh box: a throwaway copy, wrapped in macOS's sandbox. Ask sends back only the answer.

## The parts

| Folder | What |
|---|---|
| `hop-backend/` | The server, Go. Every decision is made here. Agents of other people reach it over MCP (`/mcp`) |
| `hop-client/` | The client, one Go binary named `hop`, for each of your devices. It registers your hop folder, runs requests, and serves the app |
| `hop-frontend/` | The app, React. Home, Requests, Resources, People, Rules, Activity, Devices |
| `e2e/` | The end to end run of all three |
| `selfhost/` | One command that starts the server and its database on a computer of your own |

The design is the notes at the repo root, starting with `00-overview.md`, and `hop-design.md` for the app. How it was built, tested and what is left open: `impl/22-build-report.md`. As-built references: `docs/`.

## Try it on one Mac

You need Go 1.25, Node with npm, and MySQL running with `root` and no password. Nothing here needs an API key or Claude Code: a fake model and a fake agent answer from small scripts. `docs/startup.md` has each step in full, with what it prints, and how to use the real model and Claude Code.

1. Build, from the repo root:

   ```bash
   (cd hop-backend && GOFLAGS=-mod=readonly go build -o ../build/hop-server ./cmd/server)
   (cd hop-client && GOFLAGS=-mod=readonly go build -o ../build/hop ./cmd/hop)
   (cd hop-frontend && npm ci && npm run build) && rm -rf build/app && cp -R hop-frontend/dist build/app
   mysql -uroot -e "CREATE DATABASE IF NOT EXISTS hop_local"
   ```

2. Write the two scripts (`docs/startup.md`, step 3), then start the server in a terminal of its own (step 4). It serves the app from `build/app`.
3. Open `http://127.0.0.1:3931` and make an account.
4. Set this Mac up as a device, and approve it in the browser:

   ```bash
   HOP_CLIENT_HOME=/tmp/hop-try/maya-client HOP_FOLDER=/tmp/hop-try/maya-hop \
     build/hop init --server http://127.0.0.1:3931 --name MacBook
   ```

5. Put a file in `/tmp/hop-try/maya-hop`, start `build/hop run` with the same two settings (step 9), and open the app with `build/hop open`, given the same `HOP_CLIENT_HOME` (step 10). Switch an action on in Resources.
6. A second person and their agent: `docs/contract.md` walks through it with curl, from connecting to a download.

To look at the app with no server at all: `cd hop-frontend && VITE_FIXTURES=1 npm run dev`, and open `http://127.0.0.1:5191`.

## A server of your own

`selfhost/up.sh` starts the server and its database in Docker on a computer of yours, for the Macs on your home network: `docs/selfhost.md`.

## Tests

```bash
(cd hop-backend && GOFLAGS=-mod=readonly TEST_DSN='root@tcp(127.0.0.1:3306)/hop_test?parseTime=false&time_zone=%27%2B00%3A00%27' go test ./... -count=1)
(cd hop-client && go test ./... -count=1)
(cd hop-frontend && npx vitest run)
(cd e2e && E2E=1 go test -count=1 -v -timeout 40m .)
```

The server's test database must exist and be fresh. `docs/startup.md`, "Tests", has every gate and what CI runs.

## The live site

`https://hop.ashpect.me` still runs the build from before Version 1. Version 1 is not deployed.
