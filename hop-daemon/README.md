# hop-daemon

The hop daemon is the receiver that runs on your own computer. When someone
you are connected with on hop holds a grant for your calendar, documents,
notes, reminders or contacts, the hop server hands their request to your
daemon, and the daemon runs it with your own agent. When they have no grant
and no rule of yours answers, the request stays on the server, and on the
pull transport your daemon shows you a card about the ask.

It does three things, and only these:

- It shows you a card when someone asks for a grant and no rule answers,
  and sends your answer to the server.
- It runs the requests the server hands it, with your agent: Claude Code (a
  headless `claude -p` run) or your own agent at a webhook.
- It sends each result back.

It checks no rule and screens no message. Who may do what is the server's
job: the connection, the grant, the rules and the screen all run there. The
server hands the daemon a request only when a grant exists, or when the
request is your own. The card runs nothing, and the daemon never answers for
you: if you do not answer the card, nothing is sent (see The approval card).
What the daemon does limit is how a request runs: a Claude Code run gets only
the tools of the request's one scope, and a scope you did not enable is not
served. One point is still open there: your own Claude Code settings still
load in each run (see Engines). If you enable no scope at all (`Custom` with
nothing picked), the daemon serves none: nothing is shared.

- It needs Python 3.10 or later, and nothing else: it uses only the standard
  library. The `claude-code` engine also needs the `claude` CLI on your PATH,
  signed in.
- The version is 1.0.0 (`hop version`).
- You need a hop account first: sign up in the web app. One account has one
  daemon.
- The server to daemon wire format is in `../docs/daemon.md`. Every HTTP route
  is in `../docs/contract.md`.

## Install

```bash
git clone https://github.com/ashpect/hop.git && cd hop/hop-daemon && python3 -m venv ~/.hop/venv && ~/.hop/venv/bin/pip install -q . && HOP_SERVER_URL=https://<your hop server> ~/.hop/venv/bin/hop init
```

The web app shows this command with your server filled in: click Connect my
AI on Home (or Reconnect on the Agent page), then It lives in a terminal. The
venv keeps hop apart from your system Python and needs only `python3`. The
command is `~/.hop/venv/bin/hop`. To type just `hop`, add an alias to your
shell profile: `alias hop=~/.hop/venv/bin/hop`.

To try it with nothing installed, run `python3 install.py` in `hop-daemon/`.
It is the same wizard. Answer no when it asks to run in the background: the
service would start `python3 -m daemon.cli run` outside the checkout, where
the code is found only if the package is installed in that Python.

## `hop init`

The wizard has five steps.

| Step | What it asks |
|---|---|
| 1. Preflight | Nothing. It checks for Python 3.10 or later and looks for `claude` on PATH. Without `claude`, setup goes on with a warning |
| 2. Execution engine | `Claude Code` (the default) or `Webhook agent`. For a webhook: your agent's URL (required) and a shared secret. A third line, OpenAI Codex, cannot be picked |
| 3. Identify to the broker | Your hop username, and the server's URL (default: `HOP_SERVER_URL`, else `http://127.0.0.1:3000`) |
| 4. What to share | A preset: `Recommended` (read only: Calendar, Documents, Notes), `Everything available` (read and write; Contacts is read only) or `Custom` (pick each, then pick which get write). With Claude Code, one folder question follows for each file scope you picked (see Shared folders) |
| 5. Review | It shows your answers, says `nothing is shared` when you picked no scope, warns when write is on, and asks `save this and connect?`. If you answer no, nothing is saved |

Then, on the default pull transport:

1. You sign in through your browser (below).
2. It registers the daemon. The server makes the daemon's secret, and
   `hop init` saves it with your answers in `~/.hop/config.json` (mode
   0600). Registering again makes a new secret, and the old one stops
   working. Nothing is saved before this step works: if sign-in or
   registering fails, your old config and its secret stay as they were.
3. It connects your agent CLIs as senders (below).
4. It asks `run in the background and start at login?`. Yes installs the
   background service and waits up to 30 seconds until the server has seen
   your daemon. The registration in step 2 clears what the server saw of an
   earlier setup, so it always waits for this daemon's first poll. No runs
   the daemon in this terminal.

Running `hop init` again starts over, and registers again with a new secret.
On the push transport, steps 1 to 4 are different: see Pull and push. There
`hop init` saves your answers, with no secret, just before the daemon starts.

### Signing in

`hop init` prints a code and waits:

```
  Approve this machine in your browser
    1. open  https://<your hop server>/device?code=HOP-7F3KQZ
    2. check the code matches  HOP-7F3KQZ
    3. click Approve this device
  sign in there however you normally do — password or Google. this terminal never sees either.
```

It tries to open the page for you. In the browser, sign in to hop as you
always do (password or Google), check the code, and click Approve this
device. The terminal checks every 5 seconds and goes on by itself. The code
works once and lasts 10 minutes. An account made with Google has no
password, so this is its only way in.

The account that approves is the account the daemon serves. If it is not the
username you typed, `hop init` says so and uses the approving account.

| When | What happens |
|---|---|
| `hop init --password` | It asks for your hop password in the terminal, or reads `HOP_PASSWORD` |
| The server refuses the password | An HTTP 401, such as a wrong password, or a 400 says `sign-in failed: login rejected — check username / password`. Any other refusal shows the server's own words, such as `sign-in failed: login failed (HTTP 429): Too many wrong passwords. Try again in 15 minutes.` or `login failed (HTTP 404): User not found`. A push daemon at start says the same after `registration failed: ` |
| The server has no browser sign-in (HTTP 404) | It says so and asks for the password |
| You press Ctrl-C while it waits | It offers the password instead |
| Denied, expired, an unknown code, or no approval in time | It says which and offers the password |
| The network drops while it waits | It keeps trying until the code expires |

### Your agent CLIs as senders

So that one setup also lets you send requests, `hop init` makes one API key
(labeled `sender (hop init)`) with the same sign-in, and connects each agent
CLI it finds on PATH:

| CLI | What it runs |
|---|---|
| Claude Code (`claude`) | `claude mcp add --transport http --scope user hop <server>/mcp --header "Authorization: Bearer <key>"`. User scope: the `hop` tool works in every project |
| Codex (`codex`) | `codex mcp add hop --url <server>/mcp --bearer-token-env-var HOP_API_KEY`. The key goes in `~/.hop/sender.env` (mode 0600). Your shell profile gets a marked block that loads it: `~/.zshrc` for zsh; for bash, `~/.bash_profile` if it exists, else `~/.bashrc`. Open a new shell before you use it |

- It removes an existing `hop` entry first, so a second run replaces it.
- When it finds no CLI, or cannot make the key, it says so and prints the
  command to run yourself. It takes a key only in the server's form, `hop_`
  and 64 lowercase hex characters. Any other answer counts as no key, and
  nothing is written to `sender.env` or your shell profile. When one CLI
  fails, it says why. For a shell other than zsh or bash, it tells you the
  line to add to your profile.
- `hop init --no-sender` skips this step. `HOP_CLAUDE_BIN` and `HOP_CODEX_BIN`
  name other commands.
- Each run that finds a CLI on PATH makes a new key, even if connecting the
  CLI then fails. Revoke the ones you no longer need on the web app's Agent
  page.

## Commands

| Command | What it does |
|---|---|
| `hop init` | The wizard above. `--password` signs in with a password. `--no-sender` skips the senders |
| `hop run` | Runs the daemon in this terminal from `~/.hop/config.json`, until Ctrl-C. `hop serve` is the same |
| `hop start` | Installs and starts the background service. It needs a config with a saved secret |
| `hop stop` | Stops the background service and removes it, so it does not start at login |
| `hop status` | The service's state, your server, username, transport and engine, the folders of each scope, the log's path and its last 5 lines. Exit code 0 when the service runs, else 1 |
| `hop logs` | The last 40 lines of the service's log. `-n N` (or `--lines N`) shows N lines. `-f` (or `--follow`) keeps following |
| `hop folders` | Lists the folders of each file scope. `hop folders add <scope> <path>` shares a folder, and `hop folders remove <scope> <path>` stops sharing one. See Shared folders |
| `hop version` | Prints `hop-daemon 1.0.0`. Also `-V` and `--version` |
| `hop help` | The list of commands. Also `-h` and `--help` |
| `hop` | `hop run` when `~/.hop/config.json` exists, else `hop init` |

Any other command prints `unknown command` and the help, with exit code 2.

## Pull and push

| | Pull (the default) | Push |
|---|---|---|
| How a request arrives | The daemon calls the server, which holds the call open for up to 50 seconds until a request or an ask comes. Then the daemon calls again | The server calls the daemon at `POST /hop` |
| Open port | None. It works behind NAT and with a hosted server | Port 8001, on every network interface |
| Approval card | Yes | No. You answer in the web app |
| Sign-in at `hop init` | Browser, or `--password` | Password only |
| The secret | Saved in the config | Not saved: each start asks for the password, registers again and gets a new secret |
| Background service | Yes | No: `hop start` refuses. It runs in a terminal |
| Senders at `hop init` | Connected | Not connected |

`hop init` sets up pull. For push, run `hop init` with `HOP_TRANSPORT=push`.
The server then calls the address in `HOP_ADVERTISE_URL`, or
`http://<this computer's LAN address>:<port>`. `HOP_DAEMON_HOST` and
`HOP_DAEMON_PORT` change where it listens. A push daemon checks the
`X-Hop-Secret` header on every `POST /hop`, and answers `GET /health` with no
secret. A server with `ALLOW_PRIVATE_ENDPOINTS=false` refuses a private
address.

On pull, a network error, a server error (such as HTTP 500 while the
server's database is down), or a reply that is cut off or is not a JSON
object, prints one line and is retried with a growing wait, at most about
45 seconds. Only a rejected secret (HTTP 401) stops the daemon: it prints
`broker rejected this daemon's credentials (secret rotated?)` and exits
cleanly, so the background service does not restart it. That happens when
the daemon was registered again elsewhere, or when the server does not know
it. A poll that is waiting when you register again gets its 401 at once.
Run `hop init` again.

On pull, while the daemon is off or your computer sleeps, requests wait on
the server. A request nobody picks up within about 10 minutes fails. So does
one that is picked up and gets no result within about 10 minutes. A request
whose access ended while it waited (you revoked the grant, it ran out, or you
removed the connection) is never handed to the daemon: it fails with
`The access ended before this request was picked up. Send it again.` On push,
nothing waits: when the server cannot reach the daemon, or gets no answer
within 120 seconds, the request fails, and the sender reads
`<your username>'s receiver could not be reached or did not answer.`

## Engines

The engine is what runs a request. You pick it at `hop init`.

### `claude-code` (the default)

Each request is one run of your own `claude` CLI:

```
claude -p "<prompt>" --permission-mode default --output-format stream-json --verbose --allowedTools "<the scope's tools>" --disallowedTools "<the tools it may not use>"
```

It adds `--model` with your model (by default `claude-sonnet-4-6`) and an
`--add-dir` for each folder of a file scope. The run starts in a new, empty
temporary folder, so no project file reaches it. The prompt marks the
sender's words as untrusted input. With nobody there to approve, any tool
that is not on the list is refused.

Your own Claude Code settings still load in each run, and an allow rule
there adds to the scope's tools. A deny wins over any allow, so
`--disallowedTools` names what the scope does not need: the tools that run
code, reach the web, publish pages or files, or start, message or schedule
other agents (`Bash`, `WebFetch`, `WebSearch`, `Artifact`, `Agent`, `Skill`
and more), hop's own MCP tools (`mcp__hop`), the file tools the scope does
not use (a read keeps `Read`, `Glob` and `Grep`; a write also keeps `Write`
and `Edit`; calendar keeps none), and, on `calendar/read`, every calendar tool that
changes the calendar (`create_event`, `update_event`, `respond_to_event` and
`delete_event`). `calendar/write` still denies `delete_event`. Small helpers
such as `ToolSearch`, which loads the calendar tools, and `TodoWrite` are
not denied. The names were taken from the `claude` CLI 2.1.323.

What the deny list does not cover is an open point. The daemon does not
pass `--setting-sources`, so your own Claude Code settings, hooks and plugins
still load in every run, and only a check with the real CLI on a Mac can
settle how to close that. Until then:

- A file scope needs `Read`, so an allow rule of yours such as
  `Read(//Users/you/**)` can still let a `documents` read reach past that
  scope's folders.
- An MCP server other than hop that you allowed is not denied.

| Scope | Tools the run may use |
|---|---|
| `calendar/read` | `list_events`, `get_event`, `list_calendars` and `suggest_time` of the Google Calendar connector |
| `calendar/write` | The read tools, plus `create_event` and `update_event` |
| `documents`, `notes`, `reminder`: read | `Read`, `Glob` and `Grep`, only inside that scope's folders |
| `documents`, `notes`, `reminder`: write | `Read`, `Glob`, `Grep`, `Write` and `Edit`, only inside that scope's folders. New content goes in the first folder |
| `contacts/read` | `Read`, `Glob` and `Grep`, only inside the contacts folders. Contacts has no write |

Calendar needs the Google Calendar connector on the claude.ai account that
`claude` is signed in to. A run may take 100 seconds (`--claude-timeout`).

### `webhook`

The daemon POSTs each request to your agent's URL, with the header
`X-Hop-Secret: <the shared secret from hop init>`:

```json
{
  "hop_id": "uuid",
  "from": { "user_id": "uuid", "username": "dana", "nickname": null },
  "scope": { "resource_type": "calendar", "action": "read" },
  "instruction": "<the request>"
}
```

Your agent's reply is the answer: `response_text`, `text` or `result` from a
JSON reply, or else the whole body. The daemon waits 100 seconds
(`--claude-timeout`). There are no folder questions for this engine.

An agent that runs on its own, such as OpenClaw or Hermes, can also be your
receiver directly, with no daemon: see `<server>/connect/openclaw.md` and
`<server>/connect/hermes.md`.

### What `write` does

Deleting a calendar event is refused in code. For documents, notes and
reminders, the prompt tells your agent never to remove existing content or
files, even if the request asks. That is an instruction, not a check in
code: the `Write` and `Edit` tools can change any file in the shared
folders. With the `webhook` engine the daemon limits nothing, for reads or
writes: your own agent decides.

| Scope | `write` may |
|---|---|
| `calendar` | Create and change events. The delete tool is never allowed, and is also refused by name |
| `documents`, `notes` | Create and change content |
| `reminder` | Create reminders and add to them |
| `contacts` | Nothing: contacts is read only |

### Answers that are errors

| The answer starts with | Meaning |
|---|---|
| `[CALL BLOCKED]` | The run tried a tool outside the scope and it was refused. Claude's own text follows, if there is any |
| `[TIMEOUT]` | A `claude` run took longer than the timeout |
| `[ENGINE ERROR]` | `claude` was not found, failed, or gave no text. With either engine, `[ENGINE ERROR] handler failed` means the daemon's own code failed |
| `[AGENT ERROR]` | The webhook agent could not be reached, did not answer in time, answered with an HTTP error, or gave an empty reply |
| `scope not handled:` | This daemon does not serve that scope. The server does not know which scopes you enabled |

The daemon logs one line per request, with the tools the run used:
`[<UTC time>] hop_id=<id> from=<sender> scope=<scope> -> ok  tools=[...]`.
That list stays on your computer.

## Shared folders

Each file scope (`documents`, `notes`, `reminder`, `contacts`) has its own
folders, for the `claude-code` engine. A request for one scope reaches only
that scope's folders and what is inside them: a `notes` request cannot read
your documents folder, unless that folder is inside a notes folder.

`hop init` asks one folder question for each file scope you picked. Enter
keeps hop's own folder under `~/.hop/data/` (`docs`, `notes`, `reminders` or
`contacts`). You can name more than one folder for a scope. New content goes
in the first.

A folder you type is resolved first (`~`, `..` and links), then checked:

- Refused: `/`; your whole home folder, and any folder that holds it (such
  as `/Users` or `/home`); `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.hop`,
  `~/.config`, `~/.gitconfig`, also where a link sends them, and any folder
  that holds where one leads; `/etc`, `/var`, `/usr`, `/bin`, `/sbin`,
  `/System`, `/Library`, `/private/etc`, `/private/var`; anything inside
  those. Case is ignored here, as a Mac's disk ignores it. Also refused: a
  path that does not exist; a file; a folder you cannot read.
- Asked about first, with no as the default answer: a folder that holds a git
  repository, or more than 500 files.

Change them later:

```bash
hop folders                         # list the folders of each scope
hop folders add notes ~/notes       # share a folder, checked as above
hop folders remove notes ~/notes    # stop sharing it
```

The scope is one of `documents`, `notes`, `reminder` or `contacts`.
`hop folders` saves the config and restarts the background service when it
runs. When you remove a scope's last folder, the scope goes back to hop's own
folder. Then `hop folders` and `hop status` do not list it, and the first
folder you add to it replaces hop's own folder. If you kept hop's own folder
at `hop init`, it is listed like any folder you named. A folder you add later
comes after it, so new content still goes in hop's own folder. To make your
folder the first, remove hop's own, such as
`hop folders remove notes ~/.hop/data/notes`. Folders given to `--dir`
(below) are not checked.

## The approval card

When someone you are connected with asks for something, and no grant and no
rule answers, the request does not reach your daemon. The server tells the
sender's agent that you have been asked, and keeps the ask for you to answer
in the web app. On the pull transport your daemon also shows a card for it:
who asks, for what, and how long an approval lasts. The card never shows the
words of the request. The daemon does not get them: an ask carries only its
id, the sender's username and name, and the resource and action. The card
names the person as `Name (username)`, such as `Dana Lee (dana)`. It shows
the username alone when they have no name. It does the same when the server
holds the name back because it could pass for someone else, such as a name
that mixes alphabets.

| Where | The card | Buttons |
|---|---|---|
| macOS, with swiftDialog | A small card at the top right: `hop — <person> asks`, then `<resource> / <action> · 1h grant`. It shows no timer | Approve, Deny. Return and Esc do nothing, so you answer with a click |
| macOS, without swiftDialog | A system alert: who asks, what for, and the folders of that scope when this daemon runs it on your files with the `claude-code` engine | Deny (the default button, so Return denies and never approves), Approve 1 hour, Approve 24 hours |
| Linux, with `zenity` | The same text in a zenity window | Deny (the default), Approve 1 hour, Approve 24 hours |
| Anything else (Linux without `zenity`, Windows) | No card. The daemon logs that it cannot show one, and the ask waits in the web app | |

On a Mac the daemon also posts a plain notification right before each card,
such as `Dana Lee (dana) asks to read your calendar`, because a small card
in a corner is easy to miss. The notification has no buttons and a click on
it does not open hop: the card is where you answer. It comes through Apple's
own script tool, so macOS lists it under "Script Editor" in its notification
settings. On the one Mac it was tried on (macOS 26.6) it went to
Notification Center with no banner. Whether allowing Banners for Script
Editor in System Settings, Notifications changes that is not yet tried.

The daemon looks for swiftDialog at `$HOP_DIALOG_BIN`, `~/.hop/Dialog.app`,
`/usr/local/bin/dialog`, `/Library/Application Support/Dialog/Dialog.app`
(where its installer puts it), then `dialog` on PATH. A place counts only
when it leads into a `Dialog.app`: Homebrew's `dialog` is another program
with the same name. Only `$HOP_DIALOG_BIN` may point outside an app, and is
then taken as given.
The daemon uses swiftDialog 3.1.1 or newer only. On 3.1.0 the Return key
approved the card, so the daemon skips an older swiftDialog, says so in its
log, and shows the alert instead. Update with
`brew upgrade --cask swiftdialog`.
swiftDialog 3 has its own launcher, `dialogcli`, inside the app, and the
daemon starts the card through it when it is there: started by its inner
`Dialog` file, swiftDialog 3.1 ran and opened no window on macOS 26.6. If
you set `$HOP_DIALOG_BIN` yourself, point it at `dialogcli`.
Install swiftDialog with `brew install --cask swiftdialog`. When swiftDialog
cannot start, the alert is shown instead.

The alert waits the full 8 minutes for a click. macOS stops waiting for an
alert's answer after 2 minutes by default, so the daemon gives it 9 minutes,
and stops the alert itself only after 9 minutes and 30 seconds.

The three outcomes:

| Outcome | How | What the daemon sends |
|---|---|---|
| Approve | Approve (a 1 hour grant), Approve 1 hour or Approve 24 hours | `{"decision": "approve", "ttl_hours": 1}`, with 24 for Approve 24 hours. The server makes the grant |
| Reject | Deny | `{"decision": "reject"}`. The server rejects the ask, and the sender hears "Denied by the owner." |
| No answer | See the last list of this section | Nothing. The ask still waits in the web app |

- Approve makes a grant: the sender can use that scope for that time, not
  only this once. You can revoke it in the web app.
- Nothing runs when you tap. The sender sends the request again, and it
  runs on the grant, as any request with a grant does.
- After each answer the daemon logs one line: what it sent, and whether the
  server took it, for example
  `ask <id>: sent {"decision": "reject"}, the server took it`. The server
  does not take an answer to an ask that was already answered, for example
  in the web app, or whose connection was removed.
- An answer that cannot be sent is not sent again. The ask still waits in
  the web app.
- One card is on screen at a time. Another copy of the same ask, while its
  card is up, gets no second card.
- While a card is up, the daemon takes requests from the server but no
  other ask. Those polls are short, so the next ask comes within about 5
  seconds of the card closing, and an ask never waits unseen behind a card.

What counts as no answer, on each card:

- The small card: no click within 8 minutes (the daemon then closes it),
  Cmd-Q, or any other way swiftDialog ends.
- The alert: no click within 8 minutes (it gives up), an alert that fails
  or is closed, or a button the daemon does not know.
- The zenity window: no click within 8 minutes, Esc or the close button, a
  zenity that cannot open a window, or any other way it ends.
- No card at all.

## What it sends to the server

| Call | When |
|---|---|
| `POST /api/v1/device/start`, `POST /api/v1/device/poll` | `hop init`: the browser sign-in |
| `POST /api/v1/login` | The password sign-in |
| `POST /api/v1/daemon` | Registering: at `hop init`, and at each start that has no saved secret |
| `POST /api/v1/keys` | `hop init`: the sender key |
| `GET /api/v1/daemon` | `hop init`: waiting for the first poll |
| `GET /api/v1/daemon/jobs?wait=50&asks=1` | Pull: waiting for a request or an ask. While a card is up it sends `wait=5&asks=0`: requests only, in short polls, so the next card comes within about 5 seconds of this one closing |
| `POST /api/v1/daemon/jobs/{hop_id}/result` | Pull: the result of a run |
| `POST /api/v1/daemon/requests/{request_id}/decide` | Pull: your answer on the card |

The last three send the headers `X-Hop-User` (your username) and
`X-Hop-Secret` (the daemon's secret). Every request, on pull and on push,
has `schema_version` 1. The daemon answers any other version with an error
result, and cuts a result at 64 KB. A poll can also answer with an ask,
`{"ask": {"request_id", "sender", "sender_name", "scope"}}`. An ask is never
run: the daemon shows its card and sends your answer.

## Files on disk

| Path | What |
|---|---|
| `~/.hop/config.json` | Mode 0600. Your `hop init` answers and the daemon's secret: `engine`, `agent_url`, `agent_secret`, `username`, `server_url`, `transport`, `scopes`, `data_dir`, `dirs`, `model`, `secret`. An empty `scopes` list serves no scope. A file with no `scopes` serves all |
| `~/.hop/data/` | hop's own folders: `docs`, `notes`, `reminders`, `contacts` |
| `~/.hop/logs/daemon.log` | The background service's log. `hop run` prints to the terminal instead |
| `~/.hop/sender.env` | Mode 0600. The sender key for Codex, only when `hop init` connected Codex |
| `~/.hop/venv/` | The install, if you followed Install |
| `~/.hop/Dialog.app` | swiftDialog, if you put it there |
| `~/Library/LaunchAgents/me.hop.daemon.plist` | The background service on macOS |
| `~/.config/systemd/user/hop-daemon.service` | The background service on Linux |
| A marked block in your shell profile | Loads `~/.hop/sender.env`, only when `hop init` connected Codex and your shell is zsh or bash |

`HOP_HOME` moves `~/.hop` (the config, `data`, `logs` and `sender.env`)
somewhere else. Claude Code and Codex keep their `hop` entry in their own
settings.

## The background service

`hop init` offers it on pull, `hop start` installs it, and `hop stop` removes
it.

| | macOS | Linux |
|---|---|---|
| What | A LaunchAgent, `me.hop.daemon` | A systemd user unit, `hop-daemon.service` |
| Starts | When installed, and at each login | When installed, and at each login |
| Restarts | After a crash, not after a clean exit, at most every 15 seconds | After a failure, 15 seconds later |
| Log | `~/.hop/logs/daemon.log` | `~/.hop/logs/daemon.log` |

The service runs `hop run` from your install. It gets the PATH you had when
it was installed, `PYTHONUNBUFFERED=1`, and `HOP_HOME` when set. Everything
else comes from `~/.hop/config.json`. After you install or move `claude`, run
`hop stop` and `hop start`, so the service gets the new PATH.

On Linux, `loginctl enable-linger` keeps it running while you are logged
out. Other systems have no background service: `hop init` runs the daemon in
the terminal, and `hop run` does too.

## Update

```bash
cd hop/hop-daemon               # the checkout you installed from
git pull
~/.hop/venv/bin/pip install .
~/.hop/venv/bin/hop stop && ~/.hop/venv/bin/hop start
```

Your config and secret stay. `hop stop` and `hop start` restart the service
on the new code. If you run the daemon in a terminal, stop `hop run` with
Ctrl-C and start it again.

## Uninstall

```bash
~/.hop/venv/bin/hop stop               # stop and remove the background service
claude mcp remove --scope user hop     # if hop init connected Claude Code
codex mcp remove hop                   # if hop init connected Codex
rm -rf ~/.hop                          # config, secret, hop's own folders, logs, the install
```

- Delete the block from `# >>> hop sender key >>>` to
  `# <<< hop sender key <<<` in your shell profile, if there is one.
- Revoke the `sender (hop init)` keys on the web app's Agent page.
- `rm -rf ~/.hop` also deletes hop's own folders under `~/.hop/data`, with
  anything other people's agents wrote there. Folders you shared from
  elsewhere are not touched.
- The server keeps your registration: no command removes it. Requests to you
  then fail as they do while the daemon is off (see Pull and push).

## Run it without the `hop` command

`python3 -m daemon` (or `python3 hopd.py`) in `hop-daemon/` runs the daemon
from flags and the environment, with no `~/.hop/config.json`. By default it
registers at start: it asks for your username (unless `--username` is given)
and your password (or reads `HOP_PASSWORD`), and gets a new secret. There is
no browser sign-in here. With a secret you already have:

```bash
python3 -m daemon --username dana --server-url https://<your hop server> --no-register --secret <secret>
```

| Flag | Env | Default | What |
|---|---|---|---|
| `--server-url` | `HOP_SERVER_URL` | `http://127.0.0.1:3000` | The hop server |
| `--transport` | `HOP_TRANSPORT` | `pull` | `pull` or `push` |
| `--username` | `HOP_USERNAME` | asked | Your hop username |
| `--no-register` | | off | Do not register at start: use `--secret` |
| `--secret` | `HOP_DAEMON_SECRET` | `dev-secret` | The daemon's secret, with `--no-register` |
| `--engine` | `HOP_ENGINE` | `claude-code` | `claude-code` or `webhook` |
| `--scopes` | `HOP_ENABLED_SCOPES` | all | The scopes to serve, as a comma list such as `calendar/read,notes/write`. An empty value serves none |
| `--dir` | `HOP_SCOPE_DIRS` | none | A scope's folder, as `TYPE=PATH`. Repeat it for more. The env form is JSON: `{"documents": ["~/Documents/work"]}`. The env and the flags add up: the folders from `HOP_SCOPE_DIRS`, `--docs-dir` and every `--dir` are all shared |
| `--docs-dir` | `HOP_DOCS_DIR` | none | The same as `--dir documents=PATH` |
| `--data-dir` | `HOP_DATA_DIR` | `./hop_data` | hop's own folders, for a scope with no folder of its own. `hop init` sets `~/.hop/data` |
| `--model` | `HOP_DAEMON_MODEL` | `claude-sonnet-4-6` | The model of the `claude` run |
| `--claude-bin` | `HOP_CLAUDE_BIN` | `claude` | The `claude` command |
| `--claude-timeout` | `HOP_CLAUDE_TIMEOUT` | `100` | Seconds a run may take. The webhook engine waits this long too |
| `--agent-url` | `HOP_AGENT_URL` | none | Webhook engine: your agent's URL |
| `--agent-secret` | `HOP_AGENT_SECRET` | none | Webhook engine: sent as `X-Hop-Secret` |
| `--name` | `HOP_DAEMON_NAME` | the `--username` value, else `the owner` | Your name in the run's prompt |
| `--host` | `HOP_DAEMON_HOST` | `0.0.0.0` | Push: the address to listen on |
| `--port` | `HOP_DAEMON_PORT` | `8001` | Push: the port to listen on |
| `--advertise-url` | `HOP_ADVERTISE_URL` | `http://<LAN address>:<port>` | Push: the address the server calls |

Settings with no flag: `HOP_HOME` (see Files on disk), `HOP_PASSWORD` (see
Signing in), `HOP_DIALOG_BIN` (see The approval card), `HOP_CODEX_BIN` (see
Your agent CLIs as senders), and `NO_COLOR`, which turns off the colors of
the `hop` command (they are also off when the output is not a terminal). At
`hop init`, `HOP_USERNAME`, `HOP_AGENT_URL` and `HOP_AGENT_SECRET` also fill
in default answers, and `HOP_DAEMON_MODEL` sets the model it saves.

## Still to try on a real computer

The tests fake the card and the engine, so these have not been seen working
yet:

- With the real `claude` CLI and the deny list: a `calendar/read` run still
  answers, and a run that hits a deny still says `[CALL BLOCKED]`. A
  `documents/read` run was seen answering on 2026-12-02, with the `Read`
  tool only.
- On a busy calendar, the CLI may save a big calendar answer to a file. A
  calendar run can no longer `Read` that file. See whether that happens.
- Keeping your own settings, hooks and plugins out of a run
  (`--setting-sources`): see Engines.
- The alert, without swiftDialog: wait past two minutes, then click Approve
  1 hour. The log must say the server took it.
- After `brew install --cask swiftdialog`, an ask shows the small card. The
  card itself was seen on a Mac on 2026-12-02, with swiftDialog 3.1.1 from
  its GitHub release in `~/.hop/Dialog.app`.
- On Linux, with zenity 3 and 4: Deny rejects, and Approve 24 hours is read.

## The stand-in stub, and the tests

`hop_daemon_stub.py` stands in for the daemon when you test the server's push
path. It runs nothing and needs no `claude`: it answers each scope with fixed
text. It listens on `127.0.0.1:8001`, takes `POST /hop` with `X-Hop-Secret`
and `schema_version` 1 only, and answers `GET /health`. It shows no card:
only a pull daemon gets asks.

It does not register itself. Register a push receiver at its address, then
start it with the secret the server returns:

```bash
curl -X POST http://127.0.0.1:3000/api/v1/daemon \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "transport": "push", "endpoint_url": "http://127.0.0.1:8001" }'
HOP_DAEMON_SECRET=<secret> python3 hop_daemon_stub.py --port 8001 --name dana
```

`<jwt>` is the `token` from `POST /api/v1/login`.

The daemon's tests fake the card and the engine. Run them in `hop-daemon/`:

```bash
python3 -m unittest discover -s tests
```
