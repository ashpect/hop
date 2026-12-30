# hop

Hop lets other people's agents use what you share, only as far as you allow.

- **You share resources.** A file or a folder in the hop folder of your Mac is a resource. Each has actions: read (hand back a copy), ask (answer a question about it), write (save a changed version next to it). Every action starts on, which only makes it requestable: nothing is given until you allow it. Switching one off hides it.
- **Your connections' agents send requests.** A request is only the asking: this resource, this action, for this long. Only a connection can send one, and it sees only what is switched on, never where it lives.
- **Only a grant lets a request through.** With no grant, your newest rule that covers the moment answers for you. With no rule, the request waits and you are asked: Allow makes a grant for the time asked, Deny refuses.
- **A rule is your answer given in advance.** You type it in plain English ("let Dev read project-atlas until 6 PM"), hop shows it on a card in fixed words, and nothing is saved until you click Accept.
- **Your device runs it.** An allowed request runs on the device that holds the resource. Ask and write run Claude Code in a fresh box: a throwaway copy, wrapped in macOS's sandbox. Ask sends back only the answer.
- **Claude Code can set up a custom resource for you**, such as your calendar's free times. It talks it over with you, tries each action on your Mac without sending anything, and the draft waits on Home for you to approve on any device or the web. Each action then runs as one exact call of one tool, the call you saw before you approved it.

## Set up hop on your Mac

For anyone who wants to use hop. Hop is one Mac app: it holds the client and the screens, and talks to the server. You install it with one line, and sign in.

### What you need

| What | Why |
|---|---|
| A Mac, macOS 14 or newer | On another computer you can still use the website to allow, deny and write rules, and to connect an agent that only asks (step 4). On Linux, hop is a command with no app ("In a terminal, without the app", below) |
| [Claude Code](https://claude.com/claude-code), signed in | It sends your requests, and answers the ask and write requests of other people. Without it you can still share files to read |

### 1. Install the app

In Terminal:

```bash
curl -fsSL https://github.com/ashpect/hop/releases/latest/download/install.sh | sh
```

It downloads the newest Hop, puts it in Applications in place of any Hop already there, and opens it. macOS does not ask about a copy installed this way, so you are trusting this repo and its releases. [The script](install.sh) is short: read it first if you like.

Or download [Hop.dmg](https://github.com/ashpect/hop/releases/latest/download/Hop.dmg) in your browser, open it, and drag Hop to Applications. macOS checks an app that a browser downloaded, and Hop is not signed with an Apple Developer ID yet. So this way macOS will not open Hop the first time: click "Done", not "Move to Trash". Then, within the hour, open System Settings, Privacy & Security, scroll down to Security, and click "Open Anyway". Confirm it, and type your Mac's password if it asks.

To build it yourself instead: [hop-mac/README.md](hop-mac/README.md).

### 2. Set it up, in four steps

1. **Welcome to hop.** Sign in, or choose "Make an account". Or click "Continue with Google", when the server has it: Google finishes in your browser, where you approve the code Hop shows, and Hop goes on by itself. The people you share with need an account on the same server. For a server of your own (`docs/selfhost.md`), click "Another server" and type its address.
2. **Your hop folder.** Hop offers `~/Desktop/hop-shared`, and makes it when you click "Use this folder". When that folder is there already, Hop takes it as it is and says how many things are in it, and that the people you connect to can see what is in it and request it. To use another folder, click the folder or "Use another folder", and choose one in the Mac's folder panel, where "New Folder" makes one. macOS may ask whether Hop may use your Desktop: allow it.
3. **Connect your agent.** Next to Claude Code, click "Connect". This shares nothing. The other agents come later. "Not now" leaves it for the device's page in Devices. Then start a new Claude Code session: one that was already open does not see hop.
4. **You're set.** Check that "Open Hop when you log in" is on, so your things can be reached, and click "Open hop".

Signing in again later as the same person on the same server skips steps 2 to 4: you get your device, your hop folder and Claude Code back.

### 3. Share something, and connect a person

Home starts with two cards and three rows. "Share something." opens your hop folder. "Connect a person." opens People. The rows open pages that show, in pictures of the app, how sharing works, how a hop works, and what custom resources are.

1. Put a file or a folder in your hop folder. It shows in Resources after a few seconds, under "On": your connections can request it. Or click "Add a file or folder" in Resources: "Copy it into hop-shared" copies a folder in for you, and "Link a folder where it is" shares a folder, such as a project, from where it is, with read and ask and never write. "Add resources" beside it shares from the apps your Claude Code uses, such as Google Calendar: pick the actions and click Add.
2. Open it in Resources and switch off what should not be requested: read, ask or write.
3. In People, click "Connect a person" and type their username. They accept it in their own app.

From then on:

- **They request something of yours.** The "hop." in your menu bar shows how many wait. Click it to allow or deny, or open Home. To answer in advance, write a rule in Rules, such as "let Dev read project-atlas until 6 PM".
- **You request something of theirs.** Say it to Claude Code, such as "what does dev offer on hop?" or "ask dev's project-atlas on hop what is left to do". If it has to wait for their answer, Claude Code is told by itself when the answer comes, as long as that session stays open or is resumed. You can ask it how the request is going, or to take it back. Other agents send the same request again later.

Command and + or - make the window's page larger or smaller (View menu; "Actual Size" puts it back), and Hop remembers it. Closing the window keeps hop running in the menu bar, so your device stays online. Hop opens by itself when you log in; the Hop menu or Settings switches that off. Quit it, and your device is offline.

### 4. Add a device, or a web agent

In Devices, click "Add a device or an agent".

- **A device** is another computer with Hop on it. "Download for macOS" opens the server's download page, and "Copy the link" copies its address for that computer; or paste the install line from step 1 in Terminal there. Then sign in there as the same account: that sets it up. Windows and phones come later.
- **A web agent** is an agent connected straight to the server, with no device: Claude on the web, ChatGPT, or any other agent that takes an MCP server. It can send requests as you, and it serves nothing. Copy the prompt and give it to your agent. All it has to do is written at the server's `/connect.txt`. When hop's page opens, sign in if it asks, and click Allow. Devices then lists it under "Web agents", where Disconnect ends it at once.

This is also the way for someone who only wants to ask: they need an account and an agent, and no Mac.

### 5. Settings

Your mark, at the right of the top menu, opens a small menu: Settings, Open hop folder, How hop works, and Sign out. Settings has:

- **Hop folder**: Open, and Change, which moves the folder with everything in it to another place on the same disk. Who can reach what stays the same.
- **This Mac**: Open Hop when you log in, and a link to this Mac's page in Devices.
- **Account**: your name, username and email, and Sign out. Signing out keeps your device and everything on it, but nothing there can be reached until you sign in again. Nothing is deleted.
- **Requests at once**: how many requests one person can have waiting for you at once, and how many running. It is 10 of each until you change it, and a new one past it is refused.
- **Server**: the server you are on, and Change server.

### If something goes wrong

| What you see | What to do |
|---|---|
| "hop is already running on this Mac." | Another hop runs, most likely `hop run` in a terminal. Stop it there with Ctrl+C, and the app goes on by itself |
| "macOS does not let hop use your Desktop." | Allow Hop in System Settings, Privacy & Security, Files and Folders, then try again |
| "This device was removed, or its sign in ended. Sign in again." | Sign in. The same account gets its hop folder back |
| "This hop server is older than this app and cannot sign a Mac out." | The server needs an update first. Until then you stay signed in |
| "Hop could not start." | The log says why: `~/Library/Logs/Hop/hop.log` |
| Claude Code is "not found on this Mac" | Install Claude Code, then open Hop again |
| "hop needs the native install of Claude Code" | The `claude` on this Mac is a script, as npm installs it. Install Claude Code with its own installer, then open Hop again |
| "Claude Code could not add hop" | Update Claude Code (`claude update`), then click Connect again. If you started `hop run` from inside Claude Code, start it from a terminal of your own |
| Claude Code does not know hop | Start a new session. `claude mcp list` should show `hop` as connected |

### Update, and remove

To update: when Update Hop shows at the lower right of the Hop window, click it. Hop quits, puts the newest Hop in its place and opens it again. Or quit Hop, and run the install line again. You stay signed in. macOS may ask again whether Hop may use your Desktop: allow it. Then check in Settings that "Open Hop when you log in" is still on. With a new `Hop.dmg` from the browser instead, macOS also asks you to allow the new one again, as on the first open.

To remove hop from this Mac: on this device's page in Devices, disconnect Claude Code, then click "Remove this device". Quit Hop, and delete it from Applications, and the folder `~/.hop-client`. The files in your hop folder stay.

### In a terminal, without the app

The client is also a command, `hop`, with no app around it. On a Mac it shares this Mac's sign in with the app, and only one of the two runs at a time. On a Linux computer, such as a server, it is how hop runs: you answer requests on the website.

**On Linux,** one line installs it into `~/.local/bin`. It is in the releases newer than 1.0.381; before that, build it as below.

```bash
curl -fsSL https://github.com/ashpect/hop/releases/latest/download/install-cli.sh | sh
```

Then:

```bash
hop init                  # asks for the server and your hop folder, then prints an address: open it in any browser and approve
hop service install       # hop now runs in the background, and starts with the computer
hop status                # what runs here, and what waits on you
```

| Command | What it does |
|---|---|
| `hop init` | Signs this device in and sets it up |
| `hop run` | Runs hop in this terminal, until Ctrl-C |
| `hop service install`, `hop service remove` | Keeps `hop run` going in the background, or stops that |
| `hop status` | What runs here, and what waits on you |
| `hop connect`, `hop disconnect` | Claude Code on this device: it can send your requests through hop |
| `hop link <folder>`, `hop unlink <folder>` | Shares a folder from where it is, with read and ask |
| `hop signout` | Signs this device out. Your hop folder stays as it is |

A Linux device shares files to read today. Ask, write and custom actions do not run there yet: hop wraps them in macOS's sandbox, and has none for Linux so far.

**From this repo,** on a Mac or on Linux, with Go 1.25 or newer (with [Homebrew](https://brew.sh): `brew install go`):

```bash
git clone https://github.com/ashpect/hop.git
cd hop
(cd hop-client && GOFLAGS=-mod=readonly go build -o ../build/hop ./cmd/hop)
build/hop init --server https://hop.ashpect.me
build/hop run
```

`hop init` opens a page in your browser: sign in, and click "Approve this device". On a Mac, to have the app's screens in your browser too, build them with Node 22.12 or newer (`brew install node`), then leave `hop run` open and run `build/hop open` in a second terminal:

```bash
(cd hop-frontend && npm ci && npm run build) && rm -rf build/app && cp -R hop-frontend/dist build/app
```

`docs/client.md` has every command.

## The parts

| Folder | What |
|---|---|
| `hop-backend/` | The server, Go. Every decision is made here. Agents of other people reach it over MCP (`/mcp`) |
| `hop-mac/` | The Mac app, Hop.app: a small native shell with the client and the app inside it |
| `hop-client/` | The client, one Go binary named `hop`, for each of your devices, on macOS and Linux. `hop run` registers your hop folder, runs requests, and serves the app; the other commands set it up from a terminal |
| `hop-frontend/` | The app, React. Home, Resources, People, Rules, Activity, Devices |
| `e2e/` | The end to end run of all three |

What hop should be is in `design/`: the notes, starting with `design/00-overview.md`, and `design/hop-design.md` for the app. How it works today is in `docs/`.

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
3. Open `http://127.0.0.1:3931/signin` and make an account.
4. Set this Mac up as a device, and approve it in the browser:

   ```bash
   HOP_CLIENT_HOME=/tmp/hop-try/maya-client HOP_FOLDER=/tmp/hop-try/maya-hop \
     build/hop init --server http://127.0.0.1:3931 --name MacBook
   ```

5. Put a file in `/tmp/hop-try/maya-hop`, start `build/hop run` with the same two settings (step 9), and open the app with `build/hop open`, given the same `HOP_CLIENT_HOME` (step 10). Every action is on from the start.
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

## Licence

MIT: use it, change it and build on it. See `LICENSE`.
