# Segregation: the daemon, the wrappers and other clients

Last Modified : 2026-12-29. Drafted from the design conversation of 2026-12-29, for Ashish to read. No other note was changed for it. "Today" marks what the code does; everything else is not built. The first build from it was on the same day, and what it took as the answers is in `proposed-note-edits.md`, SG1 to SG8. Points still to decide are at the end, each with a proposed answer.

What a client must do is in `03-client-execution.md`. How a person sets hop up is in `05-onboarding.md`.

## The idea

- The client of `03-client-execution.md` has two halves. **The daemon** does the work in the background. **A wrapper** is how the owner sets the daemon up and looks at it on that device.
- The daemon is the same on every device. The wrapper differs: a terminal, a Mac app, later a Linux app.
- A person whose agent runs on a server installs the CLI and nothing else. That machine needs no app: the owner answers requests on the website.
- **What is shared is chosen on the device. Who gets it is decided anywhere.** The website is for decisions. Setting a device up happens on that device.
- Anyone can still write a client. They can put their own wrapper around hop's daemon, or talk to the server themselves.

## The names

| Name | What it is | Today |
|---|---|---|
| Server | Decides every request. Nothing changes here | `hop-backend/` |
| Daemon | The half of a client that runs in the background: keeps the device signed in, registers its resources, takes the requests the server hands it, runs them, sends the results back | `hop run`, and `hop app` inside Hop.app. Both are in `hop-client/`, for macOS and Linux |
| Wrapper | The half the owner uses on that device: sign in, choose the hop folder, connect an agent, see what waits. It holds no logic of hop's | |
| hop CLI | The wrapper for a terminal | `hop init`, `hop service`, `hop status`, `hop connect`, `hop link`, `hop signout` and `hop open`, in the same binary as the daemon |
| hop Mac | The wrapper for macOS: the window and the menu bar item | `hop-mac/` |
| hop Linux | The wrapper for a Linux desktop | Not built. Later |
| Client | Anything installed on a device that connects it to the server. The daemon with a wrapper is a client. A standalone client is one too | |
| Standalone client | A client that talks to the server itself and uses no daemon of hop's | The server takes one since Version 1 (`00-overview.md`, decision 41). None exists |
| The app | The rooms: Home, Resources, People, Rules, Activity, Devices. The same pages in hop Mac's window, in a browser through the daemon, and on the website | `hop-frontend/` |
| The website | The app as the server serves it, with a sign in | `https://hop.ashpect.me` |

The two places where the parts meet:

| Name | Between | Today |
|---|---|---|
| Local API | A wrapper and the daemon on the same device | The door: on `127.0.0.1` only, the routes `/local/v1/...`, a key on every call (`docs/internals.md`, 4.9) |
| Client API | The server, and a daemon or a standalone client | `/api/v1/device/...` to sign in, `POST /api/v1/devices`, then `/api/v1/client/...` with the device credential (`docs/contract.md`, "The client's routes") |

## The drawing

```
  one device of the owner                                      Hop Main

  +--------------------------------------------+
  |  wrapper:  hop CLI, hop Mac or hop Linux   |
  |      |                                     |
  |      |  local API, on 127.0.0.1 only       |
  |      v                                     |
  |  daemon  - - invokes - ->  owner's agent   |
  +------|-------------------------------------+
         |
         |  client API: the daemon calls the server, never the other way
         v
     [ Server ] <--- client API --- [ standalone client ] - - [ its agent ]
       ^    ^
       |    +-------- MCP -------- [ asker's agent ]
       |
     [ the website ]   decisions only, in any browser
```

## The daemon

- One program, `hop`. `hop run` is the daemon. Every other command is the CLI. They are one binary, so there is one thing to install and they are never two versions.
- It does what `03-client-execution.md` says a client does: signs in, registers, runs, answers. Nothing of that changes.
- It serves the local API and listens for nothing else. The server never calls it.
- It runs as a background service: it starts when the owner logs in, and starts again when it ends by itself. With hop Mac, hop Mac starts it (today). With the CLI alone, a service of the system does: a LaunchAgent on macOS, a systemd user unit on Linux (today, `hop service install`).
- One daemon runs for one client home. A second one waits (today: the lock in the client home).

## The wrappers

A wrapper wraps the daemon only. hop Mac does not wrap the CLI. Everything a wrapper does goes through the local API, so two wrappers can never do different things to the same daemon. One may show less than another.

Today hop CLI reaches a `hop run` only. The daemon inside hop Mac keeps the secret of its local API in memory, so on a Mac with the app, the app is the wrapper.

| | hop CLI | hop Mac |
|---|---|---|
| Sign in | Prints an address and a code. The owner approves it in any browser, on any computer (today, `hop init --no-browser`) | In its window (today) |
| The hop folder | Asks in the terminal, or takes `--folder` (today) | The folder picker (today) |
| Connect an agent | `hop connect` (today) | The Connect button (today) |
| Link a folder | `hop link <folder>` (today) | "Add a file or folder" (today) |
| What waits on the owner | `hop status` says how many, and points to the website (today) | The menu bar count, with Allow and Deny (today) |
| Start at login | `hop service install` (today) | "Open Hop when you log in" (today) |
| Update | The install line again (today, on Linux) | Update Hop (today) |

hop Linux, when it comes, follows the hop Mac column.

## The website and the device

| Anywhere: the website, and every wrapper that shows the app | Only on the device, through its wrapper |
|---|---|
| Allow and Deny | Signing the device in, and signing it out |
| Rules | Choosing the hop folder, and moving it |
| Connections | Linking a folder, or copying one in |
| Switching an action on or off | Connecting or disconnecting an agent |
| "Answer requests" for a device, its name, removing it | Importing from the apps the agent uses |
| Approving a custom resource an agent proposed | Changing the server |
| Activity | |

Why the right column stays on the device:

- The server can hand a device three things today: a run, a stop, and the word that a result was taken. It cannot make a device share anything new. `03-client-execution.md` says it: "A mistake on the server cannot start something the device never registered."
- If the website could set a device up, the server would need a way to command a device. Whoever got into a web session could then share any folder of any device. Today they can only allow what the owner already put there.
- On a machine with no screen the owner is in a terminal already. That is what hop CLI is for.

Today the website already says so: "Open Hop on your Mac to import." and "Connect or disconnect them on <device> itself."

## Other people's clients

There are two ways to build one.

| | A wrapper of their own | A standalone client |
|---|---|---|
| Talks to | hop's daemon, over the local API | The server, over the client API |
| Such as | An app for another desktop. A plugin for an editor | A program beside an agent that already runs somewhere, which hands each question to that agent |
| Who runs a request | hop's daemon, with its own checks, the box and scoped runs | Their program, its own way: in a sandbox or not, with any agent |
| Who answers for what a run can reach | hop | The owner who installed it |

What holds for every client, because it is the server's: connections, grants, rules, the owner's Allow and Deny, the free-text screen, the question budget, Activity. Nothing reaches a client without a grant (`00-overview.md`, decisions 1 and 24).

What does not hold for a standalone client: the box, a scoped run, and the checks before a run. The server cannot see them.

What the server knows of a client:

- The device: its name, when it was last seen, its "Answer requests" switch.
- The agents the client reports by itself, each with a name and "connected" or "not connected" (`PUT /api/v1/client/agents`). The device's page shows them.
- Not which software the client is. So "approved" can only mean that hop lists a client. The server does not enforce it.

Where clients live: in this repo for now. A repo of clients comes when a client from someone else exists. The shapes on the wire are kept the same by hand in the server and the client, and two repos would let them drift.

## Today, and what is to build

| | Today | To build |
|---|---|---|
| The daemon on macOS, with no app | `hop run`, and `hop service install` to keep it going | |
| The daemon on Linux | Builds and runs, amd64 and arm64. CI runs its tests there. A release holds it, and `install-cli.sh` fetches it | |
| hop CLI | `hop init`, which asks at a terminal, and `hop status`, `connect`, `disconnect`, `link`, `unlink`, `signout`, `service`, `open` | Reaching the daemon inside hop Mac |
| Ask, write and custom actions, on Linux | Refused: the box is wrapped in macOS's sandbox, and there is none for Linux. Read works | A sandbox on Linux (open point 4) |
| The owner's own agent, called by the daemon | Not there. Only Claude Code answers, and a custom resource this device did not set up through Claude Code is refused (`docs/client.md`) | Open point 3 |
| A standalone client | The server takes it: a custom resource whose action needs a question and gives text passes the server's check | A short guide and one small example |
| The website's "Add a device" page | Offers the Mac app only | The install line for Linux |
| hop Linux, the app | Not there | Later |

So a Linux device today serves reads, and its Claude Code can send the owner's own requests. What is left, in the proposed order: the owner's own agent, a sandbox on Linux, then hop Linux and the repo of clients.

## What this touches in the other notes

None of them was edited. If this note is accepted:

- `00-overview.md`, "Who does what": it has four parts, with "Client" and "UI for the client". The client becomes the daemon with a wrapper. The scope table has "The Mac app" in Version 1 and "Other systems" later; the CLI on Linux would move up.
- `03-client-execution.md`: "In Hop's own build the client and its UI come as one app." and the section "Hop's macOS client".
- `05-onboarding.md`, step 1: "Installs the Hop app on the Mac". With the CLI it is one install line in a terminal. Step 4, "One click each", is a command there.
- `CLAUDE.md`, `docs/internals.md` and `00-overview.md` list the notes as `00` to `06`.

## Open points

Each has a proposed answer. The build of 2026-12-29 took the proposed answers of 1, 2, 4, 7 and 8. Points 3, 5, 6 and 9 changed nothing yet.

1. **The word "client".** `03-client-execution.md` uses it for all of what runs on a device. Proposed: it keeps that meaning. "Daemon" and "wrapper" name its two halves, and "standalone client" is a client with neither.
2. **One binary or two.** Proposed: one, `hop`, as today. A second binary would be a second thing to install and to keep at the same version.
3. **The owner's own agent, called by the daemon.** A person whose agent already runs somewhere wants hop to hand it the question, with no box. This is the open run of `03-client-execution.md`, which is not decided there. Proposed: the owner names, on the device, the command that calls the agent. The daemon registers one resource for it with one action that takes a question, hands the question to the command, and sends back what it prints. To settle with it:
   - Such an action is not read only. A question can also ask the agent to do something.
   - The request card must say it. Proposed words: "Runs through your own agent. Hop does not limit what it can do."
   - No grant with no end on such an action, and `03-client-execution.md`, open point 9: only connections the owner marked as trusted may request it.
   - An agent that keeps running can carry something from one person's question into the next person's answer. The daemon cannot stop that.
   - A run does not carry who asked, and has two minutes.
4. **Ask and write on a file, on Linux, before a box exists there.** Proposed: they are refused on that device, and read works. Nothing runs without a box unless the owner set `HOP_SANDBOX=off` themselves.
5. **Setting a device up from the website, ever.** Proposed: no. If it is asked for later, the website may only ask, and the wrapper on the device confirms.
6. **Telling the server which software a client is.** Proposed: later. A client may send a name and a version when it registers the device, the device's page shows them, and the server never decides anything by them.
7. **The CLI's commands.** Proposed: `hop status`, `hop connect` and `hop disconnect` for an agent, `hop link <folder>` and `hop unlink <folder>`, `hop signout`, and `hop service install` and `hop service remove`. Each calls the local API of the daemon that runs.
8. **hop Mac and the service on one Mac.** Only one daemon runs for a client home. Proposed: hop Mac keeps starting its own. The service is for a device without hop Mac, and installing it where hop Mac is says so and stops.
9. **Approved clients.** Proposed: a list that hop keeps, in the repo and on the website. The server enforces nothing.
