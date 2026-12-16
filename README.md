# hop

Hop lets other people's agents use what you share, only as far as you allow.

- **You share resources.** A file or a folder in the hop folder of your Mac is a resource. Each has actions: read (hand back a copy), ask (answer a question about it), write (save a changed version next to it). Every action starts off. Switching one on only makes it requestable.
- **Your connections' agents send requests.** A request is only the asking: this resource, this action, for this long. Only a connection can send one, and it sees only what you switched on, never where it lives.
- **Only a grant lets a request through.** With no grant, your newest rule that covers the moment answers for you. With no rule, the request waits and you are asked: Allow makes a grant for the time asked, Deny refuses.
- **A rule is your answer given in advance.** You type it in plain English ("let Dev read project-atlas until 6 PM"), hop shows it on a card in fixed words, and nothing is saved until you click Accept.
- **Your device runs it.** An allowed request runs on the device that holds the resource. Ask and write run Claude Code in a fresh box: a throwaway copy, wrapped in macOS's sandbox. Ask sends back only the answer.

## Set up hop on your Mac

For anyone who wants to use hop. Hop is one Mac app: it holds the client and the screens, and talks to the server. There is no download yet, so for now you build it from this repo, once.

### What you need

| What | Why |
|---|---|
| A Mac, macOS 14 or newer | On another computer you can still use the website to allow, deny and write rules |
| Access to this repo | It is private: ask its owner to add your GitHub account |
| Apple's command line tools (`xcode-select --install`), GitHub's `gh`, Go 1.25 or newer, and Node 22.12 or newer with npm | To get the code and build the app. With [Homebrew](https://brew.sh): `brew install gh go node` |
| [Claude Code](https://claude.com/claude-code), signed in | It sends your requests, and answers the ask and write requests of other people. Without it you can still share files to read |

### 1. Build the app

Sign in to GitHub once with `gh auth login`. Then:

```bash
gh repo clone ashpect/hop
cd hop
hop-mac/build.sh
open build/Hop.dmg
```

Drag Hop to Applications, and open it from there. The disk image works on another Mac too, but macOS refuses its first open there: allow it in System Settings, Privacy & Security, "Open Anyway".

### 2. Sign in

Hop opens on its sign in. Sign in, or choose "Make an account". The people you share with need an account on the same server. For a server of your own (`docs/selfhost.md`), click "Use another server" and type its address.

That sets this Mac up, and makes your hop folder: `~/Desktop/hop`, or `~/Desktop/hop-shared` when you have a folder named hop that holds things already. macOS may ask whether Hop may use your Desktop: allow it.

### 3. Connect Claude Code

Next to Claude Code, click "Connect". This shares nothing. Then start a new Claude Code session: one that was already open does not see hop.

### 4. Share something, and connect a person

1. Put a file or a folder in your hop folder. It shows in Resources after a few seconds, under "Off".
2. Open it in Resources and switch on what may be requested: read, ask or write.
3. In People, click "Connect a person" and type their username. They accept it in their own app.

From then on:

- **They request something of yours.** The "hop." in your menu bar shows how many wait. Click it to allow or deny, or open Requests. To answer in advance, write a rule in Rules, such as "let Dev read project-atlas until 6 PM".
- **You request something of theirs.** Say it to Claude Code, such as "what does dev offer on hop?" or "ask dev's project-atlas on hop what is left to do". If it has to wait for their answer, tell Claude Code to send the same request again later.

Closing the window keeps hop running in the menu bar, so your device stays online. Hop opens by itself when you log in; the Hop menu switches that off. Quit it, and your device is offline.

### If something goes wrong

| What you see | What to do |
|---|---|
| "hop is already running on this Mac." | Another hop runs, most likely `hop run` in a terminal. Stop it there with Ctrl+C, and the app goes on by itself |
| "macOS does not let hop use your Desktop." | Allow Hop in System Settings, Privacy & Security, Files and Folders, then try again |
| "This device was removed, or its sign in ended. Sign in again." | Sign in. The same account gets its hop folder back |
| "Hop could not start." | The log says why: `~/Library/Logs/Hop/hop.log` |
| Claude Code is "not found on this Mac" | Install Claude Code, then open Hop again |
| Claude Code does not know hop | Start a new session. `claude mcp list` should show `hop` as connected |

### Update, and remove

To update: quit Hop, run `git pull` and `hop-mac/build.sh`, and drag the new Hop to Applications. You stay signed in.

To remove hop from this Mac: on this device's page in Devices, disconnect Claude Code, then click "Remove this device". Quit Hop, and delete it from Applications, and the folder `~/.hop-client`. The files in your hop folder stay.

### In a terminal, without the app

The same client runs from a terminal, with the app's screens in your browser. Use one or the other: they share this Mac's sign in, and only one runs at a time.

```bash
(cd hop-client && GOFLAGS=-mod=readonly go build -o ../build/hop ./cmd/hop)
(cd hop-frontend && npm ci && npm run build) && rm -rf build/app && cp -R hop-frontend/dist build/app
build/hop init --server https://hop.ashpect.me
build/hop run
```

`hop init` opens a page in your browser: sign in, and click "Approve this device". Leave `hop run` open, and run `build/hop open` in a second terminal to open the app. `docs/client.md` has every command.

## The parts

| Folder | What |
|---|---|
| `hop-backend/` | The server, Go. Every decision is made here. Agents of other people reach it over MCP (`/mcp`) |
| `hop-mac/` | The Mac app, Hop.app: a small native shell with the client and the app inside it |
| `hop-client/` | The client, one Go binary named `hop`, for each of your devices. It registers your hop folder, runs requests, and serves the app |
| `hop-frontend/` | The app, React. Home, Requests, Resources, People, Rules, Activity, Devices |
| `e2e/` | The end to end run of all three |

The design is the notes at the repo root, starting with `00-overview.md`, and `hop-design.md` for the app. How it was built, tested and what is left open: `impl/22-build-report.md`. As-built references: `docs/`.

## Run all of it on one Mac

For working on hop: the server, a client and the app, all local. To only use hop, see "Set up hop on your Mac" above. You need Go 1.25, Node with npm, and MySQL running with `root` and no password. Nothing here needs an API key or Claude Code: a fake model and a fake agent answer from small scripts. `docs/startup.md` has each step in full, with what it prints, and how to use the real model and Claude Code.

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

`deploy/dev/up.sh` starts the server and its database in Docker on a computer of yours, for the Macs on your home network: `docs/selfhost.md`.

## Tests

```bash
(cd hop-backend && GOFLAGS=-mod=readonly TEST_DSN='root@tcp(127.0.0.1:3306)/hop_test?parseTime=false&time_zone=%27%2B00%3A00%27' go test ./... -count=1)
(cd hop-client && go test ./... -count=1)
(cd hop-frontend && npx vitest run)
(cd e2e && E2E=1 go test -count=1 -v -timeout 40m .)
```

The server's test database must exist and be fresh. `docs/startup.md`, "Tests", has every gate and what CI runs.

## The live site

`https://hop.ashpect.me` runs Version 1 since 2026-12-16, from `deploy/prod/` (`deploy/prod/README.md`). To try hop on your own Wi-Fi instead: `deploy/dev/up.sh` (`docs/selfhost.md`).
