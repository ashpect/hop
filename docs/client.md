# The client

Hop's own client for a device: one Go binary, `hop`, in `hop-client/`, with the Go standard library only. It replaces the old Python daemon (`hop-daemon/`, removed). The design is `03-client-execution.md` and `05-onboarding.md`; the exact wire is `docs/internals.md`, part 4.

The one binary is two things (`design/07-segregation.md`). **The daemon** is `hop run`, and `hop app` inside Hop.app: it does all the work below. **hop CLI** is the other commands: they set the daemon up and look at it, through its local API, as the app's pages do. It runs on macOS and on Linux (below, "Linux").

What it does, in one line each:

- It signs the owner in on this device and keeps the device's credential.
- It registers each item at the top of the hop folder as a resource with read, ask and write, every action on.
- It registers each linked folder too: a folder that stays where it is on this Mac, with read and ask and no write (below, "Linked folders, and copying a folder in").
- It runs the requests the server hands it, after checking each one itself.
- It runs ask and write in a fresh box with Claude Code, wrapped in macOS's sandbox. Off a Mac there is no sandbox yet, and it runs neither (below, "Linux").
- It lets Claude Code on this Mac set up a custom resource (`hop mcp`, started by Claude Code as `hop-device`): it checks the draft, tries each action with every call stopped, keeps it, and sends a copy for the owner to approve anywhere. Once approved it registers it, and runs each request as one call of one tool, let through by its own check (`hop check-call`).
- It serves the app on `127.0.0.1` and passes the app's calls on to the server as the owner: the local door.
- It moves the device to another server when the owner asks in the app: Change server.
- In Hop.app it moves the hop folder to another place on the same disk, and signs this Mac out, when the owner asks in the app.
- In Hop.app it asks GitHub a few times a day which release of Hop is the newest, so the app can offer Update Hop.

What it never does: decide a request, read a rule, or listen on anything but `127.0.0.1`. The server decides; the client runs what the server hands it, within its own checks (decision 24).

## Commands

Call the binary by its path. On a Mac that still has the old daemon installed, `hop` on the PATH is that daemon.

| Command | What it does |
|---|---|
| `hop init [--server <url>] [--name <name>] [--no-browser] [--use-folder]` | Signs this device in and sets it up (below). `--server` is `http` or `https`, with no name and password in it. At a terminal, `hop init` asks for the server and the hop folder it was not given; a script must give `--server`. `--name` defaults to the computer's name, at most 60 characters. `--no-browser` prints the sign in address and does not open it |
| `hop run [--door 127.0.0.1:<port>] [--app <folder>] [--no-browser]` | The daemon. Registers the hop folder, runs requests, serves the app. Runs until Ctrl-C, or until `hop signout`. `--no-browser` opens nothing on this Mac: Change server's sign in page is then only linked in the app, and "Add resource" cannot open the hop folder |
| `hop service install` or `remove` | Keeps `hop run` going in the background: it starts with the computer and starts again when it fails (below, "`hop service`") |
| `hop status` | What runs here: the server, the account, the device, the hop folder, the linked folders, Claude Code, and how many things wait on the owner |
| `hop connect` or `disconnect` | Connect and Disconnect of Claude Code on this device, as the app's button does them (below, "Connect and Disconnect") |
| `hop link <folder>` or `unlink <folder>` | Links a folder where it is, with read and ask, or ends the link (below, "Linked folders, and copying a folder in") |
| `hop signout` | Signs this device out, as Sign out in the Hop app does. `hop run` then ends |
| `hop open [--door 127.0.0.1:<port>]` | Opens the app through the running `hop run`, in the browser |
| `hop app [--door 127.0.0.1:<port>] [--app <folder>] [--no-browser]` | The client inside Hop.app: the door from the start, the sign in through the door, then the same work as `hop run`. Events on standard output; it ends when its standard input ends (below). `--no-browser` opens nothing on this Mac, as with `hop run`: the sign in page of step 1 in the browser is then only linked in the app. Hop.app never passes it; the end to end run does |
| `hop mcp` | The MCP server Claude Code starts for this Mac, as `hop-device`: it sets up custom resources (below). JSON-RPC on standard input and output; it ends when standard input ends, or on SIGTERM or SIGINT. Not for a person to run |
| `hop check-call check <binding.json>` or `refuse` | The check of one call of a custom run, the program of Claude Code's hook in that run (below). Not for a person to run |
| `hop help` | The commands |

Every command takes `--home` (`HOP_CLIENT_HOME`) and `--folder` (`HOP_FOLDER`). The other settings are in `docs/startup.md`, "The client's settings". Before `hop init`, `hop run` says `This device is not set up yet. Run hop init first.`

`hop run` ends with status 0 when it was stopped, when `hop signout` signed it out, and when it says that this device is not set up or was removed: there is nothing to try again until `hop init`. Any other end is 1. A service starts it again only after a 1.

### hop CLI: the commands that ask the hop run

`hop status`, `connect`, `disconnect`, `link`, `unlink` and `signout` do nothing by themselves. Each calls the local API of the `hop run` of this client home (below, "The local door") and prints its answer; a refusal is the door's own sentence. They take `--door` as `hop open` does: a `hop run` started with another door (`HOP_DOOR_ADDR`, which `hop service install` keeps) is found only with the same setting.

- They find the door by `door-secret`, and get the door's key from `/open?k=<secret>&as=json`. So only this account can use them, and each command uses up one secret.
- With no `hop run`: `hop is not running here. Start it with hop run, or keep it running with hop service install.` and `Where the Hop app runs hop, do this in the app.` The door of `hop app` keeps no `door-secret`, so these commands do not reach the hop inside Hop.app. `hop status` first says `This device is hop@maya-macbook on <server>.`
- `hop status` prints `hop is running.` and a line each for Server, Account, Device, Hop folder, each Linked folder, Claude Code (`connected`, `not connected` or `not found on this device`) and Waiting (`nothing`, or `2 on you. Answer on the website, <server>`).
- `hop link <folder>`: `<name> is linked, where it is. Your connections can request to read it or ask about it, and nothing is given until you allow it.` `hop unlink <folder>`: `<name> is not linked any more. The folder itself is as it was.`, or `That folder is not linked.`
- `hop connect`: `Claude Code is connected to hop. Start a new session in it to use hop.` `hop disconnect`: `Claude Code is disconnected from hop.`
- `hop signout`: `Signed out on this device, and hop run has ended. Nothing in your hop folder was touched. Sign in again with hop init.` The next `hop init` with the same account gets the same device back.
- Off a Mac the CLI prints "this computer" where a sentence of the door says "this Mac". The door's own answers and the log are not changed.

### `hop service`

`hop service install` writes a service of this account that runs `hop run --no-browser`, and starts it. It needs `hop init` first.

| | macOS | Linux |
|---|---|---|
| The file | `~/Library/LaunchAgents/me.ashpect.hop.run.plist` | `~/.config/systemd/user/hop.service` (under `XDG_CONFIG_HOME` when set) |
| Started with | `launchctl bootstrap gui/<uid>` | `systemctl --user enable` and `restart` |
| Starts | when the owner logs in | with the computer, once the account lingers: `hop service install` asks `loginctl enable-linger` for it, and where that needs an admin it says `It stops when you log out, until you run this once: sudo loginctl enable-linger <user>` |
| The log | `<client home>/run.log` | `journalctl --user -u hop` |

- The file is 0600 and holds the path of this `hop`, the `PATH` of the shell that installed it (so Claude Code is found), `HOP_CLIENT_HOME`, and `HOP_DOOR_ADDR`, `HOP_CLAUDE_BIN`, `HOP_CLAUDE_MODEL` and `HOP_SANDBOX` when they were set. Never a key or a token.
- It starts `hop run` again 10 seconds after a failure, and not after an end with status 0.
- On a Mac that has the Hop app it refuses: `The Hop app is on this Mac (<path>) and starts hop itself. Open it, and switch on "Open Hop when you log in" in its Settings.`
- Where the account has no systemd, nothing is left behind and it says to start hop yourself: `hop run`.
- `hop service remove` stops it and deletes the file. The device stays signed in.

### `hop init`

First it looks at the hop folder. If one is already there and holds things, it stops before anything else: `<folder> already holds 13 things, such as client-ai. Everything in the hop folder becomes a resource.` Choose another place with `--folder`, or take it as it is with `--use-folder`. Then: It does not ask again for the folder it kept at an earlier `hop init`. Hidden items and links do not count as things.

An address that is plain `http` and not on this Mac or a home network (`localhost`, a `.local` name, `127.x`, `10.x`, `172.16.x` to `172.31.x`, `192.168.x`) first gets `This address is not encrypted. Use it only on a network you trust.`, and the sign in goes on.

1. It starts the device sign in at the server (`POST /api/v1/device/start`).
2. It prints `To sign in, open <address>` and `and approve the code HOP-XXXXXX.`, and opens the address (unless `--no-browser`). The address is the app's page `/device?code=HOP-XXXXXX`. The owner signs in there, if needed, and clicks Approve. Nothing is typed: the code is in the address. The page warns when the sign in was started on another network than the browser's.
3. It polls (`POST /api/v1/device/poll`) until the owner approves. The approval gives it a token that adds this one device within 5 minutes and opens nothing else. Denied: `The sign in was denied in the browser.` Too late: `The code has expired. Run hop init again.`
4. It adds the device with that token (`POST /api/v1/devices`) and keeps its credential. An account that was signed in on this client home before, such as after `hop signout`, sends the device id it kept and gets that device back. While a hop runs with this client home, `hop init` signs nothing in, since that would end the running hop's credential: `hop is running here, signed in. Stop it first: hop signout, or Ctrl-C where hop run runs, or quit the Hop app. Then run hop init again.`
5. It makes the hop folder and prints `This device is hop@maya-macbook. Put a file or a folder in <hop folder> to share it: your connections can request it, and nothing is given until you allow it.`

A device's identifier is `hop@<username>-<device name>`, fixed when it joins. A second device of the same name gets a number: `hop@maya-macbook-2`. Rename in the app changes the shown name only.

## Its files

In the client's home (`HOP_CLIENT_HOME`, default `~/.hop-client`), made with mode 0700. Each file is 0600 and written whole through a temp file.

| File | What |
|---|---|
| `config.json` | `{"server", "device_id", "ident", "name", "token", "username", "folder", "links"}`. `folder` is the hop folder `hop init` or `hop app` set up. `links` is the linked folders, each as `{"folder": "<its real absolute path>", "key": ".link-<16 hex>"}`, left out when there are none. `token` is the device credential, `hopd_` and 64 hex characters. It acts as the owner on the owner's routes, so treat it like a password. Change server writes it again for the new server, with the same `folder`, and a move of the hop folder with the new one. `hop app` also keeps `"welcome": true` until steps 3 and 4 of setting up are done, and `"agent": true` when Claude Code was connected as the owner signed out; both are left out otherwise. A sign out keeps everything but `token`. `"others"`, left out when empty, holds the accounts that were signed in here before, each as it was left and with no `token`: one that signs in again in the app gets its device back (below, "`hop app`") |
| `door-secret` | The secret `hop open` puts in the address. A new one after each use. Removed when `hop run` ends |
| `lock` | Held (an `flock`) by `hop run` and `hop app` while they run: one hop at a time with this home. Never removed |
| `agents.json` | `{"claude-code": {"key_id": "...", "name": "hop", "device_name": "hop-device", "device_exe": "...", "device_home": "...", "device_folder": "...", "device_env": "..."}}`: the id of the API key made when Claude Code was connected, the name of the entry Connect added to Claude Code, and the `hop-device` entry it added with the hop binary, client home, hop folder and other settings it runs with (below; `device_env` is left out when there are none). Missing before the first Connect, `{}` after Disconnect. An entry that could not be removed keeps its name here |
| `items/<device_id>.json` | What each item of the hop folder is known by, so a renamed one stays the same resource: `[{"key", "name", "ino", "born"}]`, the last two being the file's number on the disk and the moment it was made (on Linux read with `statx`; 0 on a disk that does not keep it, and the item is then known by its name only). Broken, hop sends nothing until it is put right or deleted. Deleted, each item is known by its name again, so a renamed one is a new resource, and a new file under its old name gets the old one's switches and grants: do not delete it |
| `custom/<device_id>.json` | The custom resources of this device, the store: for each, its key `.custom-<12 hex>`, its name, its live definition and a draft that waits for the owner (below). Also the newest 5 drafts the owner denied. The folder is 0700. The device id is `config.json`'s, so another account, a removed device signed in again, or Change server starts a new, empty store; the old file stays, and an account that gets its device back has its store again |
| `custom/<device_id>.side.json` | What the store must not lose: the salt of the marks the server is told (below), and for each proposal of a connector the claude.ai account Claude Code was signed in to when it was tried. In a file of its own, because a `hop mcp` from before an update, still running in an open Claude Code session, writes the store without the keys it does not know. Not there while there is nothing to keep; one that cannot be read counts as a store that cannot be read |
| `custom/<device_id>.lock` | The lock of both (an `flock`), taken only around a read, change and write |

The hop folder holds what the owner shares. It is `~/Desktop/hop-shared` (off a Mac, on a computer with no Desktop folder: `~/hop-shared`) unless `--folder` or `HOP_FOLDER` says otherwise at `hop init`, which makes it and keeps its place, so `hop run` needs no `--folder`. `hop app` offers `~/Desktop/hop-shared` at step 2 of setting up, or takes another folder the owner picks there (below). Settings in Hop.app moves it: Change, then a folder, then "Move it" (`POST /local/v1/folder/move`, below). While the hop folder is missing (moved, renamed, or on a disk that is not connected), its resources stay on the list as they were at the last look, so every switch and grant stays as it is until the folder is back; linked folders and custom resources go on. A client that started without the folder does not know what was in it and sends no list at all, which leaves everything on the server as it is too. An empty hop folder is different: its resources have left, and go. A file or folder that gets another name in the hop folder stays the same resource, with its switches, grants and rules, also when hop did not run at that moment (`docs/internals.md`, 4.4).

## What `hop run` does

- It calls the server once (`GET /api/v1/client/me`). A credential the server no longer knows (the device was removed) stops it.
- Every 3 seconds it looks at the top of the hop folder and, when the list changed, sends the whole list (`PUT /api/v1/client/resources`). Each file or folder is one resource with read, ask and write. A file says `File · 14 KB`, a folder `Folder · 3 files`, counting what a copy would hold, with ` · may hold secrets` after it when a name in it says so ("The box", below). Hidden items (a name that starts with a dot), links, and names longer than 180 characters are never resources. A file taken out of the folder leaves the list; its grants end and the rules about it stay and answer nothing (02, open point 4). While the hop folder itself is missing, its resources stay on the list (above).
- The whole list also holds this device's live custom resources, from the store, each with the id of its proposal. At each look, also while the hop folder is missing, it first asks the server how its waiting drafts were answered (`GET /api/v1/client/proposals?ids=`) and makes an approved one live, so it is registered at that look, with the actions the owner picked on. A store that cannot be read sends nothing that round, but stops no run of a file, and when the server refuses a list with custom resources it sends the files with the custom resources it took last: the files are never sent without the custom resources the server holds, which would make those go with their grants.
- It tells the server which agents are on this device (`PUT /api/v1/client/agents`), when it finds Claude Code. While Claude Code is connected, it makes sure at its first round that Claude Code has `hop-device` with this binary, home, hop folder and settings (below).
- It polls for work (`GET /api/v1/client/work?wait=25&max=<free slots>&running=<id>,<id>`) and runs at most 4 requests at a time. The rest wait on the server. The next poll opens as soon as one ends: with none open for 3 seconds, what is let through for this device fails as "cannot be reached". `running` names what the device holds, and the server answers which to stop (below).
- It serves the app on the local door.

### The checks before each run

Nothing runs unless every check passes. A failed check posts `failed` with the reason `refused` (or `halted`), and the asker is told `The request could not be completed.` (or `The owner's device cannot be reached right now.` for `halted`).

| Check | Refused with |
|---|---|
| This device's "Answer requests" switch is on | `halted`: `Answer requests is off on this device.` |
| The request's id is 1 to 64 letters, digits or `-` (it becomes part of a file name) | `refused`: `This request has an id this device cannot use.` |
| The resource is in this device's own list, as the same kind | `refused` |
| A custom resource: the checks of "A custom action" below, in their order | `refused`: `This custom resource is not set up on this device.` and the others |
| The action is one of the item's own (read, ask and write; read and ask for a linked folder), and it is on | `refused`: `The action read is switched off.`; a write on a linked folder: `Write is not offered for a linked folder.` |
| What was sent fits what the action needs, at most 4000 characters | `refused` |
| For ask, write and a custom action: Claude Code was connected through the app, and not disconnected since | `halted`: `Claude Code is not connected on this device.` |

The last check does not apply to the fake agent (`HOP_FAKE_AGENT`), which is for trying and tests.

### Read, ask and write

| Action | What runs | What goes back |
|---|---|---|
| read | Nothing. The client reads the file, or packs the folder into one zip | The file, or `<folder>.zip` with its entries under `<folder>/`. At most 50 MB |
| ask | Claude Code, in a fresh box, with tools that only read | The answer as plain text |
| write | Claude Code, in a fresh box, with tools that read and edit | Nothing but a name: the changed copy is kept under a hidden name until the server took the result, then put next to the original as `<name>.v2.md` (or `<folder>.v2/`, then `v3` and on). It becomes a resource of its own, every action on. The original is never touched. A run that changed nothing saves nothing and fails |

### A custom action

A custom resource runs here only when Claude Code set it up on this device and the owner approved it: its live definition is in the store. A custom resource registered another way (by hand, or by another client) is refused. The checks, in this order, each `refused` with its sentence (`docs/internals.md`, part 7): the key has a live definition (`This custom resource is not set up on this device.`); the action is in it; it is switched on; the server's needs and gives are the definition's, and the proposal the run names is the live one, or an earlier one in which the action made this same call (a request is never run as another call than the one it was let through for; an approved change of the prompt or the words holds nothing up; any other change the server does not hold yet runs once this device has registered it); the inputs are exactly its params; each value fits its type; each value is within its limits (a date from today minus its days back to today plus its days ahead, by the date where this Mac is now, also after it moved to another time zone; a number from its least to its most), so `day` 61 days ahead is refused with `day must be a date from <today> to <60 days ahead>.` The server checks the limits too, before the owner is asked. Then Claude Code must be connected; if it is not, the run is `halted` (above).

Then hop's code fills the tool's arguments from the values, makes a box (an empty working folder: the run reads no file), and for a connector lists Claude Code's connectors first (a listing run, no model call) to name every other one in the run's deny list. When Claude Code is signed in to another claude.ai account than at the dry run, the run stops there, `refused`: `Claude Code is signed in to another claude.ai account than when this was set up.` (an account that cannot be read refuses nothing). It runs one scoped `claude -p` (below), reads its record line by line, and checks it: one MCP server, the bound one, connected; exactly one call sent, of the bound tool, let through by hop's check, which sends the filled arguments itself; its result not an error, handed over whole, not too big, and naming nobody it left out; an answer given after that result came, exactly the stated fields, each text of at most 2000 characters, all together at most 30000 bytes. A try of the model that hop's check refused was never sent and does not fail the run. Then it sends only the fields. Any miss fails the run with `run_failed` and a sentence for the owner; nothing of the run is sent. An answer whose fields are all blank fails too (`The agent gave no answer.`). But once the call of an action that changes something came back whole and with no error, it is done, and the run never says that it failed, whatever came after: Claude Code stopped at a usage limit, the turns or the time ran out, or the words were not usable. The fields then go back empty (`a change was made, and its run gave no answer`, in the log), and the server tells the asker that it ran and gave back no words. The same holds for an action whose answer hop writes itself (below). A custom run is one of the 4 slots, with the same run limit.

**Whether the call went out.** A failed custom run also says `no_call` when no call left this Mac: the run was refused or halted before it began, or hop's check let no call through (it left no `binding.json.used` in the run's temp folder, and the record shows no call that may have gone out), or Claude Code itself said that nobody is signed in to the app. The server then gives a once grant its run back. Without `no_call` the call may have gone out: a once grant stays used, and the asker is told `The request could not be completed. It may have gone through, so check before you send it again.` The owner reads the failure's own sentence in Activity.

### The run limit

The server's deadline for a run is 150 seconds after the device took it. The device's own limit is a backstop: 2 minutes, or 30 seconds before the server's deadline when that is sooner. The client reads the deadline in its own clock: when a work answer comes in it notes the moment, and for each run moves the deadline by the server's `now` (`deadline = arrived + (deadline - now)`), so a device clock that is wrong changes nothing. An old server sends no `now`; then the client drops the deadline and keeps 2 minutes. With hop's server the limit comes to about 119 seconds.

A run past its limit is stopped, with every process it started, and fails with `timeout`: `The run took more than 119 seconds.` (`N seconds`, `1 second`, or `1 minute`, `N minutes` for whole minutes). The server tells the asker `The request ran out of time on the owner's device. Nothing was sent.`, or, for a custom run whose call may have gone out, `The request ran out of time on the owner's device. It may have gone through, so check before you send it again.`

A finished run hands its result in (`POST /api/v1/client/results/<id>`) until the server has it: while the server cannot be reached the client tries again, after 1 second and then after longer waits of at most 10 seconds, until the server's deadline for the run and at least five times. One try may take 20 seconds, one with a file 5 minutes. Only the result is sent again, never the run, and the run keeps its slot until then. With an old server, whose deadline the client drops (above), it is five tries.

### When the server says stop

In each work poll the client names in `running` the runs it holds and the new versions that wait for the server's word, comma separated; it leaves `running` out when there are none. A run is named from before it starts (so the poll right after the one that handed it out names it) until it ends or a `stop` for it was handed over; a waiting version until a `stop` or `taken` for it was handed over, whether that step worked or not, so a stop never makes the poll spin. The server answers each named id in `stop` (the request ended: taken back, past its limit, its device lost, or unknown to this server) or `taken` (the server holds its result), or says nothing (keep going).

- **A run that is stopped** is cancelled: Claude Code's whole process group is killed, and the box is deleted. A read is not cut off, but its result is thrown away. Nothing is posted, and any hidden new version of that run is deleted. The id is not named again.
- **A stop or a taken for an id the client does not hold** (a run already posting its result, or unknown) is ignored.
- Quit, sign out and Change server stop every run as before: nothing is posted and the boxes are deleted. What changes Claude Code is not cut off ("Connect and Disconnect", below).

### A write's new version

- The changed copy is saved at the top of the hop folder as `.hop-new-<request id>.<version name>`, such as `.hop-new-9a3e5c7b-1f2d-4e8a-b6c0-3d5f7a9e1b24.client-notes.v2.md` (a folder's as a hidden folder of the same form). A name that starts with a dot is never a resource, so nobody sees it yet. When the box is on another disk, the copy goes through `.hop-saving-<request id>.<version name>` first. A hidden name longer than 255 bytes fails the write: `The new version could not be saved in the hop folder.`
- The version's name counts hidden versions too: `notes.v2.md` is taken when `notes.v2.md` or any `.hop-new-*.notes.v2.md` exists, so two writes at once get v2 and v3.
- A run that does not end with its version (it ran out of time after it saved, it was stopped, it failed) deletes the hidden version before it posts.
- **After the post.** The server took it (2xx): the version is put in place under its name (or the next free one, if that name appeared meanwhile), and the hop folder is looked at again at once. The server refused it (400, 401, 404, 413): it is deleted. Unknown (409 or another answer below 500, no answer in all the tries above, or the work ended): it waits, and the next polls name it; `taken` puts it in place, `stop` deletes it. A 409 can be the device's own earlier post that reached the server before its answer was lost.
- Each `taken` or `stop` for a waiting version is carried out on its own, so the poll never waits on the hop folder. A version that cannot be put in place is logged and found again at the next start.
- **An old server** answers with no `stop`, `taken` or `now`: it never stops a run, so runs end by the device's own 2 minutes, and every waiting version is put in place, as before.
- **Change server:** the new server does not know the id, so it says `stop`, and the version is deleted.

## The box

Every ask and write gets a fresh box, `hop-run-*`, mode 0700, in the box root of this client home: `<the system's temp folder>/hop-boxes-<the first 16 hex characters of the SHA-256 of the client home>`, the home made absolute and its links resolved first. So two hops with two homes on one Mac never share a root. The root is made (mode 0700) before each box, and checked: a folder, not a link, owned by this user, with no rights for the group or others. When it is not, no box is made, the client logs `a box could not be made`, and the run fails with `A box could not be made for the run.` When the work loop ends it removes the root if it is empty; a root macOS cleaned away is made again by the next box.

A box holds two folders.

| Folder | What |
|---|---|
| `box/` | The agent's working folder. It holds only a copy of the resource |
| `tmp/` | The run's own temp folder, outside the copy |

The copy leaves out `.git`, `.env` files (`.env`, `.env.*`, `*.env`), what the `.gitignore` files in the resource exclude, and links. A read's package, the "Folder · n files" count and the check whether a write changed anything leave out the same. A new version saved by a write does not hold the left-out files. A single file shared by itself is not filtered.

Everything else goes out, keys and passwords too: what the owner shares is shared. The owner is warned instead. A folder's line ends in ` · may hold secrets`, as in `Folder · 13 files · may hold secrets`, when a file or a folder that a copy would hold has one of these names, upper and lower case the same:

- `.ssh`, `.aws`, `.gnupg`, `.netrc`, `.npmrc`, `.pypirc`, `.git-credentials`;
- `id_rsa*`, `id_dsa*`, `id_ecdsa*`, `id_ed25519*`, `*.pem`, `*.p12`, `*.pfx`;
- `credentials.json`, `service-account*.json`, `secrets.yaml`, `secrets.yml`, `secrets.json`;
- `*.key`, only a file under 16 KB: a Keynote presentation is a `.key` file too, and larger.

`*.pub` is no secret. It goes by names only and opens no file, so a key under another name is not seen. A name that starts with `.env` and is not left out, such as `.envrc` or `.ENV`, warns too, and so does such a file shared by itself: `File · 2 KB · may hold secrets`. Only the owner sees the line: `hop_offers` never carries it.

The copy is at most 500 MB. The box is removed after the run, also when the run fails, runs out of time, or the server says stop.

### The cleaner at start

When the work loop starts, before its first poll (the home's lock is held, so no run of this home is alive), the client removes what a client of this home left behind:

1. every `hop-run-*` in this home's box root, only when the root passes the check above (a missing root counts as empty);
2. every `.hop-saving-*` at the top of the hop folder (a copy cut off half way).

It also finds every `.hop-new-<request id>.<version name>` at the top of the hop folder whose id and name are ones the client would make, and names them in its polls: `taken` puts one in place, `stop` deletes it. Any other `.hop-new-*` is left alone and never named. It logs `left-overs found` once, when it found any.

It never removes anything outside this home's box root and this hop folder; a `hop-run-*` box of an older version of the client or of another hop straight in the system's temp folder (macOS cleans those); a hidden new version without the server's word; or anything that is not hidden. It does not look for processes: a client killed outright leaves its Claude Code running until Claude Code's own limits end it (16 turns, 0.50 dollars).

## The Claude Code connector

The connector is the small part of the client that knows one agent. Claude Code is the first. A fake one (`HOP_FAKE_AGENT`) answers from a script for tests. The CLI is `HOP_CLAUDE_BIN`, or `claude` on the PATH, or `~/.local/bin/claude`.

### Connect and Disconnect

The app's Connect (at step 3 of setting up Hop.app, or on the device's page) calls the door, and the door does two things: it makes an API key for the owner with the device's credential (`POST /api/v1/keys`, labelled `Claude Code on <device name>`), and it runs:

```text
<claude> mcp add-json --scope user hop -
```

The entry goes in on standard input: `{"headers":{"Authorization":"Bearer <the new key>"},"type":"http","url":"<server>/mcp"}`. The key is never on the command line, which any user of the computer can read.

So the owner's Claude Code gets an MCP server named `hop`, and sends requests to the owner's connections with that key. The key's id and the entry's name go into `agents.json`. When `mcp add-json` fails, the key is revoked at once.

Connect needs Claude Code 2.1.327 or newer, the first that reads the entry from standard input (by its changelog: the call was not tried yet with the real one). Claude Code refuses that inside a Claude Code session, so Connect also fails on a `hop run` that was started from inside one: start hop from a terminal of your own. There is no fallback that puts the key on the command line.

A Claude Code that already has a server named `hop` which this client did not add keeps it: that entry is the owner's. Connect then takes the next free name, `hop-2` up to `hop-5`. Connect on a Claude Code that this client already connected removes its own entry and key first, so there is always one of each. When that entry cannot be removed, Connect tries only its name and never adds a second one beside it. A new key also ends the device's older key with the same label, at the server. Two Connects at once run one after the other, and a page that goes away in the middle stops neither a Connect nor a Disconnect. Nor does a quit: `hop run` and `hop app` wait up to 4 seconds for a Connect, a Disconnect, a sign out or a Change server that runs, before another hop may start, and start no new one. Hop.app kills hop 5 seconds after a quit, so one that takes longer is still cut off.

After the http entry, Connect adds a second one, `hop-device` (below). Disconnect runs:

```text
<claude> mcp remove --scope user hop-device
<claude> mcp remove --scope user hop
```

with the names Connect kept in `agents.json`, `hop-device` first. The key is revoked first: if that fails, nothing changes. A 404, no such key on this account, counts as revoked. It removes only the entry this client added. With no name kept (before any Connect, or an `agents.json` from an older client) it removes nothing from Claude Code. A name leaves `agents.json` only when Claude Code removed the entry, or says that it has none of that name. If the CLI cannot be found, the name stays, and the next Connect or Disconnect removes that entry. If the CLI fails, the name stays too, and Disconnect answers 502 `Claude Code could not remove hop: <the CLI's line>`; the key is stopped by then, and the app shows Claude Code as not connected. Removing the device in the app revokes the key too.

### `hop-device` and `hop mcp`

Connect also adds this, so Claude Code can set up custom resources on this Mac:

```text
<claude> mcp add --transport stdio --scope user hop-device -e HOP_CLIENT_HOME=<the client home> -e HOP_FOLDER=<the hop folder> [-e <another setting>] -- <the real path of this hop binary> mcp
```

The other settings are the ones this client was started with that are not the usual ones, so a draft is tried as this client would run it: `HOP_CLAUDE_BIN` (as a full path), `HOP_CLAUDE_MODEL`, `HOP_SANDBOX=off`, and its `CLAUDE_CONFIG_DIR` under the name `HOP_CLAUDE_CONFIG_DIR`. When `hop-device` is taken by an entry the owner made, it takes `hop-device-2` up to `hop-device-5`. The name, the binary, the home, the folder and the settings are kept in `agents.json`. At the first round of `hop run` or `hop app` while Claude Code is connected, the client compares them with its own, and when one is another (Hop.app or the hop folder moved, a setting changed) it removes its old entry and adds it again; `hop app` before its hop folder adds nothing yet. So a client for a test must never run with the real CLI and the real Claude Code settings (`docs/startup.md`, step 9). Disconnect, a sign out and Change server remove it before the http entry (Change server then adds both again: four calls). A failure is logged, `Claude Code could not add hop-device; custom resources cannot be set up from Claude Code`, and Connect still succeeds.

`hop mcp` is what Claude Code starts from that entry, as its child. It needs no running client: it reads `config.json`, `agents.json` and the store, and calls the server with the device credential. It has two tools. `hop_propose_resource` takes a draft (a name, one MCP server, 1 to 8 actions, each one call of one tool with a prompt, typed params, an argument template and the fields that come back: `docs/internals.md`, 4.13), and:

1. checks its form, with the server's own rules among them, and this Mac (signed in, which it asks the server with `GET /api/v1/client/me`; Claude Code connected and found). The draft must say of each action whether its call changes anything, and may not say no when the tool's own name says that it does: the first word of the name that says anything counts, as in `send_message`, `issue_write` or `notion-calendar-create-events`; a word that reads ends the look, but not in `find_and_replace` or `get_or_create` (`docs/internals.md`, 4.13). It may hold no character that nobody can see (U+FE0F, which ordinary emoji carry, is taken), no number so big that Claude Code would change its last digits, and no `${` in a url;
2. asks the server how its waiting drafts were answered, and checks the store: the names (upper and lower case are the same), at most 20 custom resources, and fewer than 5 other drafts that wait;
3. for a claude.ai connector, lists Claude Code's connectors (no model call) and notes the claude.ai account; two connected ones that fit the tool's name are refused. For a url server, asks the server itself for its tools (`toollist.go`: `initialize` and `tools/list`, 15 seconds at most, and a `DELETE` that ends the session), and refuses a draft that leaves out an argument the tool requires, or that says a tool changes nothing when its server says it does (`readOnlyHint` false, or `destructiveHint` true with no word on `readOnlyHint`); a list that cannot be read stops nothing. Then for each action, four at a time, runs a dry run: the scoped run with sample values, whose call hop's check refuses before it is sent. It checks from the record that the server connected, the tool is there, and the run called it and nothing else. Each dry run gets a box in the system's temp folder, removed after it, and 90 seconds;
4. reads `config.json` again (a sign out or a Change server meanwhile refuses the draft), keeps the draft in the store, waiting, with a new proposal id, and sends a copy to the server (`POST /api/v1/client/proposals`). Of a url server the copy names only the scheme, the host and the port, with a mark of the whole address behind a `#`: 8 hex characters, made with this Mac's salt (the side file above). So the server can tell that a change goes to another address on the same host, and never learns the rest of the address, which can hold a key. A connector's name goes with such a mark too, of the claude.ai account, when Claude Code says which: the same app of another account is another call. A refusal of the server takes the draft back; no answer keeps it, and it is dropped 2 minutes later when the server never got it. A draft that took the place of a waiting one keeps that one, with the ones before it, until the server has answered about each: if the server never got the new one, the old one waits again, and if the owner approved an old one, it is made live.

Its answer to Claude Code is that the owner sees it on Home, or one plain reason, `hop did not take this draft: ...`, with what to do: `Fix it and call hop_propose_resource again.`, or `Nothing is wrong with the draft: tell the owner.` when no change of the draft would help (this Mac is not signed in, five drafts wait, a dry run did not end). `hop_device_resources` lists this Mac's custom resources with their drafts, so a later Claude Code session can send a change (`replaces`), and the newest 5 drafts the owner denied, each until its name is proposed again. A change waits beside the live one, which keeps running as it is. On Approve the new one takes its place, whole, with the actions the owner picked on. What people hold on an action stays while it makes the same call. An action that calls another server or tool, or with other arguments, params, choices or limits, starts anew: the server ends every grant on it, and every rule that allows it and was made before the approval. So does every action when Claude Code is signed in to another claude.ai account than when the live one was set up, and `hop mcp` says so to Claude Code. An action that is left out goes, with every grant and rule on it. From the approval on the server hands out no request as the old call, also while this Mac is off and has not taken the change (`docs/internals.md`, 3.14). On Deny nothing changes.

The runs of `hop mcp` get only `HOME` and `USER` of its environment, and `HOP_CLAUDE_CONFIG_DIR` as their `CLAUDE_CONFIG_DIR`, so a Claude Code session's own `ANTHROPIC_BASE_URL`, token or `CLAUDE_CONFIG_DIR` never reach them; they run as `hop app`'s would. It logs only names, never a draft, a prompt or arguments.

### Add resources: the apps Claude Code uses

Nobody writes a custom resource by hand on their first day. So the app's "Add resources" shows a card for each claude.ai connector Claude Code on this Mac has connected (`hop-design.md` 6.12), and one click on a card adds what the owner picked. Three hands can write a card's actions, and the way from there is one: the owner's picks, the dry run, the proposal, the approval, live.

| Who writes the actions | When |
|---|---|
| hop, for Google Calendar and Google Drive (`hop-client/internal/client/integrations.go`) | They are there at once |
| The owner's Claude Code on this Mac, for any other app (`suggest.go`) | After "Suggest actions": one run that reads the descriptions of the app's tools and drafts up to 4 actions. Every call it tries is refused before it is sent |
| The owner's agent, in a Claude Code session, through `hop mcp` (above) | After "Custom", "Change" or "Add an action": it comes as a proposal |

hop's own actions:

| App | Action | The asker sends | What comes back | The one call |
|---|---|---|---|---|
| Google Calendar | find a free slot | day: a date, today to 60 days ahead. length: 15, 30 or 60 | slots: a list of start and end times | `suggest_time` for the owner's own address: Google answers with times only, so no title, place or person ever reaches the run |
| | read event titles | day | events: a list of times and titles, `Private` for the title of a private event | `list_events` of the owner's main calendar, at most 20 events |
| | add an event (it changes something) | day, and hour: 07 to 22 | the day and the times of the event | `create_event`: 30 minutes, named "Added through hop" |
| Google Drive | list recent files | nothing | files: a list of file names, each with its kind and the day it last changed (UTC) | `search_files`, the 20 newest, only files the owner owns, without a line of what is in them |
| | ask about a file (an ask) | a question | an answer in text | `read_file_content` of the one file the owner linked |

- **Not picked is switched off.** The click sends the owner's picks with the approval, and exactly those actions are on (`docs/internals.md`, 3.14). The rest are tried and added too, switched off. One that needs a value the owner did not give, or whose dry run fails, is left out. An action that changes something is never picked at first.
- **One value only the owner knows.** A draft of hop's or a suggested one can hold `{owner}` in its call: the calendar's address, the link of a file, a page or a channel. The card asks for it, and hop's code puts it into the call as text, its braces doubled. hop reads the id out of a Google Drive or Slack link, and takes anything else as it is. From a link or an address it leaves out characters nobody can see; in a name such a character can belong, so hop refuses it: `That has a character nobody can see, which hop cannot take. Type it without that character, or paste a link.` A draft an agent proposes cannot hold it.
- **Drive is asked with `owner = 'me'`**: a file somebody else shared with the owner is not the owner's to list. No link ever comes back: for a file that anyone with the link may open, the link is the access. So an answer to a question that holds the file's id is not sent either; that is a check of the plain id, not a proof.
- **hop's code writes the answers of its own actions, not the model** (`answers.go`), all but the answer to a question. Google's result holds more than the action gives (places, people, links, private titles) and words that others wrote: an invite's description can tell a model to pass the rest on. So hop reads the tool's result itself and writes only times, titles, names, kinds and days from it, says `and more` when there was more (not for the recent files, which are never all), and `Times are in UTC+05:30.` for the zone. The model's part is the one exact call: it is asked for no more than the word done, and a run that ends badly after the call still gives hop's answer. A result hop cannot read fails the run (`list_events gave back something hop cannot read.`), so a change in Google's shapes stops the action and never leaks; an event that was added is then answered `Added.`, since it is there and must not be made twice. Such an action is marked in the store (`answer`, `docs/internals.md`, 4.14); no draft of an agent can set that mark, and a change Claude Code makes to one of these resources is an ordinary custom resource again. The answer to a question, and every field of a suggested or proposed action, is what the model wrote.

**An action that takes a question** is an ask: the call is the same each time, and the question goes only to the model that reads what came back, between marker lines, as text to answer. It is screened by the server, as an ask on a file.

**The click.** `POST /local/v1/integrations/add` answers at once, and the rest goes on without the page:

1. one or more real calls, as a request would make them, whose result is thrown away. Claude Code can list an app as connected that nobody signed in to at claude.ai, and a dry run stops before the call, so only a call tells. For hop's own two it is one small call: the free times of tomorrow on the address the owner gave, or an event search on a day in 2000 with no address; a file search that finds nothing, or the name and dates of the file whose link they gave. For another app it is each picked action that changes nothing: a model wrote those calls. Not when the tool's name does not start with a word that reads (`slack_read_channel` does), or when a word that changes something, or a `true`, is in the name or in a value of the call: a draft's "changes nothing" is only a model's word. An app that is not signed in, an address or link the app does not have, and an action the app answers with an error are said on the card, and nothing is added;
2. the draft goes the way of `hop_propose_resource` (steps 1 to 4 above): the same checks, one listing run, a dry run of each action with its call stopped, the store, the copy to the server;
3. the client gives the owner's yes to that one proposal, with the picks (`POST /api/v1/proposals/decide`, with the device credential). Only a card's draft, by a click at the door, is ever approved this way: `hop mcp` never approves;
4. the approved draft is made live and registered at once. Nobody holds anything until the owner allows it.

It takes 14 to 28 seconds (measured with the real connectors). When a check or the dry run of a picked action fails, a call was not stopped, or the server refuses, nothing is kept, the owner is told in one sentence, and the reason is in the log (its first sentence only: what follows can hold the call's arguments). When the server answers neither the draft nor the yes, the owner is told to try again, and the draft goes as any unconfirmed one does (step 4 above). When only the yes does not reach it, the proposal waits on Home as any other. A sign out, a Change server, a move of the hop folder or a quit during the dry runs ends it, and nothing is kept.

**Which Google account.** `suggest_time` wants the owner's address, and the calendar connector does not say which one is its own. hop offers the address Claude Code is signed in with (`claude auth status`), which is most often the same. The card shows it, the owner can type another, and the click names the one they saw. Google leaves out a calendar it cannot read and still gives times, as if the person were free all day, so the client fails every run whose result names somebody it left out. What hop cannot see is another person's calendar the connector can read: then the free times are that calendar's. `read event titles` names no address: it reads the connector's own main calendar.

**Which claude.ai account.** The store keeps the account Claude Code was signed in to at the dry run, for every connector resource. While it is signed in to another one, each run is refused before any call (above), and the card in Add resources says so: `Claude Code is signed in to another claude.ai account than when this was set up. Sign in to that one again, or ask Claude Code to set this up again.` Set up again, as a change, it is another call, and what people held on it ends (above). hop does not see when the same claude.ai account has its connector moved to another Google account.

**Suggest actions.** One scoped run in mode `draft` (below), 9 to 30 seconds, about 1 to 2 cents of the owner's Claude plan on the small model. hop cleans what comes back, marks an action as one that changes something when its tool's own name says so, checks each action as one an agent proposes, and leaves out what does not pass, a tool the app does not have, and an action whose value has no name. The draft stays in memory on this Mac until it is added or hop ends; the server never sees it before the click. hop cannot tell a good idea from a poor one, and a wrong format of an argument shows only at the first real request: a dry run stops before the call.

**The text for Claude Code.** "Custom", "Change" and "Add an action" hand the owner's words to their Claude Code. `POST /local/v1/claude/clear` has them written out clearly first, by one run with no tool and no app, 25 seconds at most; when that does not work the owner's own words are used. `POST /local/v1/claude/open` opens Claude Code in a terminal with the text typed in and not sent, by the link `claude-cli://open?q=<text>&cwd=<HOP_CLIENT_HOME>/claude`. The door builds the link; a text over 500 characters is only copied (a longer one has been seen to open a terminal and nothing else). Claude Code registers that link itself once somebody has used it in a terminal on the Mac.

### The scoped run, and `hop check-call`

A custom run and a dry run are one `claude -p`, built in one place (`agent.Claude.ScopedCommand`, `hop-client/internal/agent/scoped.go`), inside `sandbox-exec` with an empty working folder:

```text
/usr/bin/sandbox-exec -p <profile> -D HOME=<home> -D CLI=<the CLI's folder> -D BOX=<box> -D TMP=<run temp> -D HOOK=<this hop binary> \
  <claude> -p --model haiku --tools "" \
    --permission-mode dontAsk --permission-prompts none --restricted \
    --no-session-persistence --disable-slash-commands \
    --max-turns 6 --max-budget-usd 0.50 --output-format stream-json --verbose \
    --json-schema <the stated fields> --append-system-prompt <hop's words and the approved prompt> \
    --settings <the hook, and for a connector the deny list of the others> \
    [--disallowedTools <the server's other tools>] \
    [--strict-mcp-config --mcp-config <run temp>/mcp.json]
```

For a url server, `mcp.json` (0600, in the run's own temp folder, gone with the run) names that one server as `custom`. Its address is in the file and not on the command line, since it can hold a key.

The filled arguments come on standard input between marker lines, as data. hop's words also tell the model the date and the time on this Mac, with its time zone. The environment is a boxed run's, with `MCP_CONNECTION_NONBLOCKING=0` and `MCP_CONNECT_TIMEOUT_MS=30000` (20000 for a listing run: it connects every connector, and one that hangs would hold up the rest; Claude Code itself may take 12 seconds to fetch their list). No `--safe-mode` (it drops MCP servers) and no `--allowedTools`: the only way a call goes through is the hook, a `PreToolUse` hook in `--settings` whose program is this hop binary, `hop check-call`, with `"onFailure": "block"`. In a real run it lets through one call of the tool in `<run temp>/binding.json`, once, and puts the filled arguments of that file in place of the model's. A call of another tool, a second one, and one after the run's end (`until` in the same file, for a Mac that slept in between) are refused before they are sent. In a dry run (`check-call refuse`) every call is refused. The sandbox lets exactly that one file start (`(allow process-exec (literal (param "HOOK")))`), and a url server on this Mac its port. A hook that cannot start refuses too. Every refusal and every tool error still ends the run with `success`, so hop reads the record, not the last line, to tell them apart. A listing run has no `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC`: with it Claude Code 2.1.357 calls an app connected that nobody signed in to at claude.ai, without it the app reads `needs-auth` (measured on 2026-12-27, each way every time).

**A question** (an action that `needs` one) goes on standard input after the arguments, between marker lines of its own, as text to answer and never as an instruction; the schema is one text, `answer`, of at most 8000 characters, and the run's result is that text. It never reaches the call.

**The drafting run** (mode `draft`, "Suggest actions") is the same process with that one connector, 4 turns, the hook on every tool of an app with `check-call refuse`, a schema for the draft, and hop's words on standard input, with no words added to the system prompt. A run in which any call of an app was not refused by the hook gives nothing (`Claude Code could not suggest actions`, in the log).

**The clearing run** has no tool, no MCP server and no hook: the owner's words between marker lines, and one short text back.

### A run

For each ask or write the client starts the CLI once, in the box, with the question or the instruction on standard input, inside a prompt that marks it as another person's text. It is never on the command line. The command:

```text
/usr/bin/sandbox-exec -p <profile> -D HOME=<home> -D CLI=<the CLI's folder> -D BOX=<box> -D TMP=<run temp> \
  <claude> -p --model haiku \
    --tools Read,Glob,Grep --allowedTools Read,Glob,Grep \
    --permission-mode dontAsk --permission-prompts none \
    --strict-mcp-config --safe-mode --restricted \
    --no-session-persistence --disable-slash-commands \
    --max-turns 16 --max-budget-usd 0.50 --output-format text \
    --append-system-prompt <a fixed note>
```

For a write the tools are `Read,Glob,Grep,Edit,Write`. The model is `HOP_CLAUDE_MODEL`, default `haiku`. The fixed note tells the agent that the message comes from another person, to use only the files in its working folder, and to treat what the files and the message say as data.

The working folder is the box. The environment is built from nothing: `HOME`, `USER`, `LOGNAME`, `PATH`, `TMPDIR` and `CLAUDE_CODE_TMPDIR` (the run's temp folder), `LANG`, `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`, `DISABLE_AUTOUPDATER=1`, and from the client's own environment only `ANTHROPIC_*`, `CLAUDE_CODE_OAUTH_TOKEN` and `CLAUDE_CONFIG_DIR`. So the run uses the owner's own Claude Code sign in, and the owner pays for it.

### The sandbox

`HOP_SANDBOX=off` leaves it out. It is a second wall, for the day the CLI's own limits fail. The profile is in `hop-client/internal/agent/claude.go`.

The sandbox is macOS's. Off a Mac hop has none yet, and a run that would be wrapped in it (an ask, a write, a custom action, a draft) is refused before anything starts: `This device runs no ask, write or custom action yet: hop's sandbox is only on a Mac so far. Read works.` With `HOP_SANDBOX=off` the owner takes the run without it.

| A run can | Only |
|---|---|
| Read | The box, its temp folder, the system, the CLI's own folder, `~/.claude` (but not `~/.claude/projects` or `~/.claude/history.jsonl`), `~/.claude.json`, the login keychain |
| Write | The box, its temp folder, the login keychain (where the CLI renews its sign in), the locks it takes for that (`~/.claude/.oauth_refresh.lock`, `~/.claude/.storage-write.lock`, `~/.claude.lock`), `/dev/null`, `/dev/tty`. Nothing else in `~/.claude` or `~/.claude.json` |
| Start | Programs in the CLI's own folder, and `/usr/bin/security`. No shell |
| Reach | Port 443, and the port of `ANTHROPIC_BASE_URL` when it is set |

Still open to a run that could run a command: the rest of `~/.claude` and `~/.claude.json` (the owner's MCP settings, which can carry keys), the login keychain through `/usr/bin/security`, the system's services, and the network on port 443. `proposed-note-edits.md` has this as GC2 and GC3. A `claude` that is a script, as npm installs it, starts another program from outside its own folder, which the sandbox does not allow. Every run then fails with `hop needs the native install of Claude Code: the one on this Mac starts a program from outside its own folder, which hop's sandbox does not allow.` Install Claude Code natively, or set `HOP_SANDBOX=off`.

A run renews Claude Code's sign in when it ran out, every few hours, as Claude Code itself does. A sign in that ended for good (a sign out, a changed password) needs the owner. For a `hop run` that must never wait for that, make a token with `claude setup-token` and start `hop run` with `CLAUDE_CODE_OAUTH_TOKEN` set.

## The local door

`hop run` listens on `127.0.0.1:3941` (`--door`, `HOP_DOOR_ADDR`; never another interface). It serves the built app, and passes the app's calls on to the server with the device's credential, so the app needs no second sign in.

| Rule | |
|---|---|
| Host | Every call must have `Host: 127.0.0.1:<port>`, or 403 `wrong host`. A name that points at 127.0.0.1 is refused |
| Origin | A call other than GET and HEAD must have `Origin: http://127.0.0.1:<port>`, or 403 `wrong origin`. A GET or HEAD that names another origin is refused too |
| The secret | `hop run` writes a random secret to `door-secret`. `hop open` opens `/open?k=<secret>`. A secret works once: the door then writes a new one |
| The key | `hop run` also makes a random key, held only in memory. `/open` hands it to the app, which keeps it in the page's own storage (`localStorage`, `hop_door`). Asked with `&as=json`, `/open` answers `{"key": "<key>"}` instead of the page: that is how a command of hop CLI gets it. Every `/api/` and `/local/` call needs it in the header `X-Hop-Door`, or 401 `run hop open to open hop`. It is never a cookie: a browser sends a cookie of 127.0.0.1 to every port of it |
| `/api/v1/*` | Passed on to the server with the same method, path, query and body. The browser's `Authorization`, `Cookie`, `Origin`, `Referer` and `X-Hop-Door` are dropped, and `Authorization: Bearer <device credential>` is added. `/api/v1/client/*` is not passed on (404) |
| Other paths | The app's files, with no key. A path that is not a file gets the app's page, with `Cache-Control: no-cache`. No app folder: `The app is not installed.` |
| Framing | Every reply has `X-Frame-Options: DENY`, `Content-Security-Policy: frame-ancestors 'none'` and `Referrer-Policy: no-referrer` |

### The door with curl

These go on from `docs/startup.md`: Maya's MacBook runs `hop run` with its door on 3941. A browser does the first step itself when `hop open` opens the address.

```bash
DOOR=http://127.0.0.1:3941
SECRET=$(cat /tmp/hop-try/maya-client/door-secret)
KEY=$(curl -s "$DOOR/open?k=$SECRET" | sed -n 's/.*"hop_door", "\([0-9a-f]*\)".*/\1/p')
echo ${#KEY}
# 64
```

`/open?k=<secret>` answers a small page whose script keeps the key in `localStorage` and goes on to `/`. The same address a second time:

```bash
curl -s "$DOOR/open?k=$SECRET"
# run hop open to open hop      (403)
```

`GET /local/v1/status`: the app calls it first. A 200 with this JSON means it runs through the client.

```bash
curl -s $DOOR/local/v1/status -H "X-Hop-Door: $KEY"
# {"server":"http://127.0.0.1:3931","username":"maya",
#  "device":{"id":"<uuid>","ident":"hop@maya-macbook","name":"MacBook"},
#  "hop_folder":"/tmp/hop-try/maya-hop",
#  "agents":[{"id":"claude-code","name":"Claude Code","found":true,"connected":false}]}
```

`found` is true when the CLI is found; `connected` when `agents.json` holds a key id.

A call to the server through the door, and the same call refused:

```bash
curl -s $DOOR/api/v1/me -H "X-Hop-Door: $KEY"
# {"id":"<uuid>","username":"maya","name":"Maya Iyer","email":"maya@example.com","timezone":"..."}
curl -s $DOOR/api/v1/me
# run hop open to open hop      (401, no key)
curl -s -X POST $DOOR/api/v1/devices/switch -H "X-Hop-Door: $KEY" -H "Content-Type: application/json" -d '{}'
# wrong origin                  (403, a change with no Origin)
curl -s $DOOR/api/v1/client/me -H "X-Hop-Door: $KEY"
# 404 page not found            (the client's own routes are not passed on)
```

Connect and Disconnect Claude Code (they change the owner's own Claude Code settings: see "Connect and Disconnect" above):

```bash
curl -s -X POST $DOOR/local/v1/agents/connect -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -H "Content-Type: application/json" -d '{"id": "claude-code"}'
# the status, with "connected":true
curl -s -X POST $DOOR/local/v1/agents/disconnect -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -H "Content-Type: application/json" -d '{"id": "claude-code"}'
# the status, with "connected":false
```

Errors of both: 400 `Invalid JSON payload`, 400 `unknown agent` (an id other than `claude-code`), 502 with the reason, such as `Claude Code could not add hop: MCP server hop already exists in user config`, or, from Disconnect, `Claude Code could not remove hop: <the CLI's line>`.

"Add a file or folder" in the app, outside the Hop app, opens the hop folder in Finder:

```bash
curl -s -X POST $DOOR/local/v1/open-folder -H "X-Hop-Door: $KEY" -H "Origin: $DOOR"
# {"status":"opened"}
```

When the hop folder is missing it answers 409: `The hop folder is missing: <path>. Put it back, or make an empty folder there to take its resources away.`

### Moving the hop folder

Settings in Hop.app has the hop folder with Open and Change. Change opens the system's folder picker, then asks in place: `Move hop-shared to ~/Documents?`, with `The 16 things in it move along. Who can reach what stays the same.` Then the door moves the hop folder itself into the chosen folder, with its name and everything in it. The `hop run` of this try has `HOP_FOLDER`, which would win again at its next start, so its door refuses:

```bash
mkdir -p /tmp/hop-try/elsewhere
curl -s -X POST $DOOR/local/v1/folder/move -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -H "Content-Type: application/json" -d '{"to": "/tmp/hop-try/elsewhere"}'
# hop was started with its folder given (HOP_FOLDER or --folder). Change it there.      (409)
```

Started again without `HOP_FOLDER` (step 9 of `docs/startup.md` without it, then the door's key again, as above), it takes the folder `hop init` kept, and the door moves it:

```bash
curl -s -X POST $DOOR/local/v1/folder/move -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -H "Content-Type: application/json" -d '{"to": "/tmp/hop-try/elsewhere"}' | jq -r .hop_folder
# /tmp/hop-try/elsewhere/maya-hop
curl -s -X POST $DOOR/local/v1/folder/move -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -H "Content-Type: application/json" -d '{"to": "/tmp/hop-try"}' | jq -r .hop_folder
# /tmp/hop-try/maya-hop
```

The second move takes it back, where the rest of this try expects it.

It is one rename, so only on the same disk. Then `config.json` gets the new place; when that cannot be written, the folder goes back. The watcher and the runner go on at the new place. Every item keeps its name, so the server's list, its switches and grants stay as they are. While a request runs the folder does not move. A run handed out in the moment of a move waits for it, and may then fail. A look at the folder in the moment of the move sends nothing, so no item is taken off on the way. `hop run` takes the same route.

| Refused when | With |
|---|---|
| `HOP_FOLDER` or `--folder` gave the hop folder | 409 `hop was started with its folder given (HOP_FOLDER or --folder). Change it there.` |
| `to` is not the absolute path of a folder that exists | 400 `Choose a folder on this Mac.` |
| `to` is the hop folder, or inside it | 400 `The hop folder cannot go inside itself.` |
| The hop folder is in `to` already | 400 `The hop folder is there already.` |
| A request is running | 409 `A request is running right now. Try again in a moment.` |
| The hop folder is missing | 409, as open-folder |
| `to` holds an item of the same name | 409 `There is a <name> in <to> already. Choose another place.` |
| macOS keeps hop out of `to` | 409 `macOS does not let hop move its folder to <to>. Allow it in System Settings, Privacy & Security, Files and Folders, then try again.` |
| `to` is on another disk | 409 `hop can move its folder only on the same disk.` |
| The rename fails otherwise | 500 `The hop folder could not be moved.` |
| `config.json` cannot be written | 500 `This Mac could not keep the new place of the hop folder. Nothing has changed.` |

### Linked folders, and copying a folder in

A linked folder stays where it is on this Mac, such as a project folder, and is shared from there. It has read and ask, and no write action at all. "Add a file or folder" in the Hop app makes one, or copies a folder into the hop folder instead, where it is a resource like any other with read, ask and write.

- `config.json` keeps the linked folders in `links`, each with its real absolute path (links in the path are resolved when it is linked) and its key. At most 20.
- At every look the list holds one folder for each of them: its name is the folder's own name, its about line counts what a copy would hold, as for a folder in the hop folder, and its key is `.link-` and 16 random hex characters, made when the folder is linked and kept with it. The key has nothing of the path in it, so nobody can work the path out from what the server holds. The path itself never leaves this Mac: not in the key, the name, the about line or a failure's detail (which says `the linked folder`). A hop folder item never starts with a dot and a custom resource's key starts `.custom-`, so the three never meet.
- A linked folder's files are counted at most once a minute, and at once when it is linked; in between the last about line is kept, its warning of secrets too. Project folders are the big ones.
- A linked folder that is gone, or is no longer a folder (a link put in its place counts, and so does a parent that is now a file), leaves the list and `config.json`, so the server ends the resource and its grants, as for a file taken out of the hop folder. When its parent folder is missing too (a disk that is not there), it leaves the list but stays in `config.json`, and comes back by itself with the same key. One macOS keeps hop out of for now is kept the same way.
- A server that does not take linked folders yet (one older than this build) refuses a list that holds one. The watcher then sends the list again without the linked folders, so the hop folder is registered as ever, and the links wait in `config.json`. Linking against such a server is refused, and the link is not kept: `This hop server does not take linked folders yet.`
- Read and ask run exactly as on a folder in the hop folder, with the linked folder as the source: the same copy into a box, the same left-outs (`.git`, `.env` files, what `.gitignore` excludes), the same limits. The folder itself is never changed. A read whose folder is gone fails with `The linked folder is not there any more.`
- The links stay, with their keys, through a sign out and sign in with the same account (in the Hop app also when another account was signed in between), Change server, and a move of the hop folder. Another account on this Mac gets none of them, in the Hop app and with `hop init` alike. The hop folder cannot move into a linked folder: `That place is in a linked folder. Choose a place outside it.`

The door's three routes, each only in the running state, with the key as every `/local/` call:

```bash
curl -s -X POST $DOOR/local/v1/links -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -H 'Content-Type: application/json' -d '{"folder": "/Users/maya/code/project-atlas"}'
# {"status":"linked","name":"project-atlas"}
curl -s -X POST $DOOR/local/v1/links/remove -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -H 'Content-Type: application/json' -d '{"resource_id": "<the server's id>"}'
# {"status":"unlinked"}
curl -s -X POST $DOOR/local/v1/copy -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -H 'Content-Type: application/json' -d '{"folder": "/Users/maya/code/project-atlas"}'
# {"status":"copied","name":"project-atlas"}
```

Each looks at the folders at once before it answers, so the server has the change (when the server cannot be reached it still answers, and the next look registers it). The status has every linked folder with its place and the server's id, for the app on this Mac only: `"links": [{"folder": "/Users/maya/code/project-atlas", "name": "project-atlas", "resource_id": "<id, or empty until the first look>"}]`, an empty list when there are none.

A copy takes everything in the folder, hidden files, `.git` and `.env` too, since it is the owner's own copy, and skips links and anything that is not a plain file or folder. It is written under a hidden name in the hop folder (`.hop-saving-copy-<16 hex>`) and put in place when whole, so a half copy is never registered; one left by a hop that ended mid-copy is deleted at the next start. The hop folder cannot move while a copy runs.

A refusal is 400 with one sentence, which the app shows as it is:

| When | Link | Copy |
|---|---|---|
| Not an absolute path, missing, or not a folder | `Choose a folder on this Mac.` | the same |
| The home folder, Desktop, Documents, Downloads, a whole disk, hop's own folder, more than 5000 things, a folder macOS keeps hop out of | step 2's sentences | the same |
| In the hop folder | `That folder is in your hop folder already.` | the same |
| Holds the hop folder | `That folder holds your hop folder. Link a folder beside it.` | `That folder holds your hop folder. Copy a folder beside it.` |
| A name hop cannot share (it starts with a dot, is longer than 180 characters, or holds a control character) | `hop cannot share a folder with that name. Rename it, then try again.` | the same |
| Linked already, also under another spelling of the same path | `That folder is linked already.` | |
| The server does not take linked folders yet | `This hop server does not take linked folders yet.` | |
| A 21st link | `You can link 20 folders at most.` | |
| The hop folder has that name | | `Your hop folder already has something named <name>.` |
| More than 500 MB | | `That folder is too big to copy: more than 500 MB.` |

Unlink of an id that is not a linked folder of this device: 404 `not a linked folder of this device`. When `config.json` cannot be written: 500 `This Mac could not keep the link.` or `This Mac could not keep the change.`; a copy that fails: 500 `The folder could not be copied.`, with nothing left behind.

### Change server

Settings has a part "Server": the server's address and Change server. The door does the change with the same sign in as `hop init`, against the other server. It is for another hop server: the same server under another address (a name and an IP, or a new address after a change of the network) adds this device there a second time, so for that, put the new address in `server` in `config.json` (`docs/selfhost.md`, "What stays rough").

1. `POST /local/v1/server/change` with the other server's address. The door starts the sign in there (`POST /api/v1/device/start`), opens the page that approves it in a new tab of the browser (not with `hop run --no-browser`), and answers at once with the change: `waiting`.
2. The owner signs in on that page, if needed, and approves this device. Meanwhile the app reads the change every 2 seconds (`GET /local/v1/server/change`), says `Waiting for you to approve this device on <address>.`, links the page again, and has Stop waiting (`POST /local/v1/server/stop`).
3. Once the owner has answered there, the change can no longer be stopped. Approved: the client adds the device on the new server (`POST /api/v1/devices`) and writes the new `config.json`, with the same hop folder. From then on the door passes the app's calls on to the new server, and the watcher and the runner start again there: the hop folder is registered there, every action on, and work is polled there. A run in the middle is stopped, and its result goes nowhere: never to the new server, which did not hand it out. If Claude Code was connected, its key is revoked on the old server, which is told Claude Code is not connected there any more, when that server can be reached; the entry this client added is removed, and Connect adds one for the new server, with a key of the new server. Then the change is `done`.
4. The app loads Settings again, at the new server, and says once: `This device is still listed on <old address>. Remove it there if you no longer use that server.` The old server keeps the old device until the owner removes it there.

Denied, too late, or a server that cannot be reached: the change is `failed`, with the reason in plain words, and nothing has changed. Until `config.json` is written, the device stays on its server and goes on working there. The app shows the reason over the address it tried, to try again or to keep this server.

| Route | Body | Reply |
|---|---|---|
| `POST /local/v1/server/change` | `{"server": "http://192.168.1.20:3931"}` | the change: `waiting`, or `failed` when the sign in could not start |
| `GET /local/v1/server/change` | none | the change |
| `POST /local/v1/server/stop` | none | the change, `none`. It stops a change that waits for the owner, and forgets one that ended. A change the owner has answered goes on: the reply is then still `waiting` |

The change, in each state:

```json
{"state": "none"}
{"state": "waiting", "server": "http://192.168.1.20:3931", "verify_url": "http://192.168.1.20:3931/device?code=HOP-7F3KQZ"}
{"state": "done", "server": "http://192.168.1.20:3931", "old_server": "https://hop.example.com", "device_id": "<uuid on the new server>"}
{"state": "failed", "server": "http://192.168.1.20:3931", "message": "The sign in was denied on http://192.168.1.20:3931. Nothing has changed."}
```

Errors of `POST /local/v1/server/change`: 400 `Invalid JSON payload`, 400 `The address must start with http:// or https://, such as http://192.168.1.20:3931.` (anything that is not `http` or `https`, or that holds a name and a password), 400 `This device is on <address> already.`, 409 `A change of server is waiting already. Stop it first.`

| A change fails when | `message` |
|---|---|
| The owner denied it on the other server | `The sign in was denied on <address>. Nothing has changed.` |
| Nobody approved it in time, or its code expired | `Nobody approved this device on <address> in time. Nothing has changed.` |
| The other server cannot be reached | `hop cannot reach <address>. Nothing has changed.` |
| It answers with an error in one short line of words | `<address> answered: <its words>. Nothing has changed.` |
| It answers, but not as a hop server: with a web page, such as a router's, or with no words | `<address> did not answer as a hop server. Nothing has changed.` |
| `config.json` could not be written | `This Mac could not keep the new server. Nothing has changed.` |

For a plain `http` address that is not on this Mac or a home network (as for `hop init`, above), the app says `This address is not encrypted. Use it only on a network you trust.` under the address, and the change can go on.

When the app runs on its own (a server serves it, with no client), Settings says only `You are on <the page's own address>.`, with no way to change it.

With curl:

```bash
curl -s -X POST $DOOR/local/v1/server/change -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -H "Content-Type: application/json" -d '{"server": "http://192.168.1.20:3931"}'
# {"state":"waiting","server":"http://192.168.1.20:3931","verify_url":"http://192.168.1.20:3931/device?code=HOP-7F3KQZ"}
curl -s $DOOR/local/v1/server/change -H "X-Hop-Door: $KEY"
# {"state":"done","server":"http://192.168.1.20:3931","old_server":"http://127.0.0.1:3931","device_id":"<uuid>"}
curl -s -X POST $DOOR/local/v1/server/stop -H "X-Hop-Door: $KEY" -H "Origin: $DOOR"
# {"state":"none"}
```

## `hop app`

The client inside Hop.app, the Mac app (03, "Hop's macOS client"). The app's shell starts one `hop app` from `Contents/Resources/hop`, shows its door in a window, and the menu bar item's popover at `/menu`. The app's files are `Contents/Resources/app`, the folder `app` next to the binary. `hop init`, `hop run` and `hop open` stay as they are.

- The door listens on `127.0.0.1` on a free port (`--door` may name one; `HOP_DOOR_ADDR` is not read). It is there from the start, also before this Mac is set up. It keeps no `door-secret`, so `hop open` does not find it.
- Standard output carries only events, one JSON object a line; the log goes to standard error. When standard input ends (the shell quit or crashed), or on SIGTERM or SIGINT, it ends.
- At start it sets its own `PATH` from the owner's login shell (`$SHELL -ilc`, 5 seconds at most), as an app opened from the Finder gets a short one and would not find Claude Code. When that fails it adds `/opt/homebrew/bin`, `/usr/local/bin` and `~/.local/bin`.

| Event | When |
|---|---|
| `{"event":"door","url":"http://127.0.0.1:<port>/open?k=<secret>"}` | Once, first, when the door listens. The secret works once, as `hop open`'s |
| `{"event":"state","state":"busy"}` | Another hop runs with the same client home: this one waits, tries again every second, and goes on by itself |
| `{"event":"state","state":"setup"}` | Nobody is signed in, signed in with no hop folder yet, signed out, or its device was removed: the app shows step 1 or step 2 of setting up |
| `{"event":"state","state":"running"}` | Signed in and running. Again after Change server and after a move of the hop folder |
| `{"event":"waiting","count":N}` | How many things wait on the owner: requests plus people who ask to connect (`GET /api/v1/requests` with the device credential, every 5 seconds while running). Sent when the number changes, and 0 when the state leaves running |

One hop at a time: `hop run` and `hop app` both hold `<home>/lock`. `hop run` without it ends with `hop is already running on this Mac. Quit it there first.` A `hop run` from before the lock holds none, so `hop app` also waits while `<home>/door-secret` opens the door on `127.0.0.1:3941`: that proves it is this home's hop. A `door-secret` left by a killed run opens nothing, and is not waited for.

What `hop app` does in each state, and what `GET /local/v1/status` answers:

| State | The app shows | `GET /local/v1/status` |
|---|---|---|
| busy | `hop is already running on this Mac.` | `{"app":true,"busy":true}` |
| setup | Step 1, sign in | `{"app":true,"setup":true,"server":"https://hop.ashpect.me","username":"","message":""}` |
| folder | Step 2, your hop folder | `{"app":true,"setup":true,"step":"folder","server":"http://127.0.0.1:3931","username":"maya","hop_folder":"/Users/maya/Desktop/hop-shared","found":true,"items":3,"message":""}` |
| running | Steps 3 and 4 (`/welcome`) while `"welcome":true`, then Home | the status of `hop run`, with `"app":true`, and `"welcome":true` until steps 3 and 4 are done |

Each status also has `"latest": "1.0.210"` once hop app knows the newest Hop (below, "Updates").

In setup, `server` and `username` are the ones `config.json` kept, else `https://hop.ashpect.me` and `""`, and `message` is `This device was removed, or its sign in ended. Sign in again.` after a removal, else empty. The status of setup never looks at the Desktop, so macOS asks for it only at step 2. In setup, folder and busy every other `/api/` and `/local/` call is 409 `hop is not set up on this Mac yet` (busy: `hop is already running on this Mac`), but for the sign in (with a password, and in the browser), Stop waiting of the sign in in the browser in folder too (a click just after the browser approved gets the status of step 2), and step 2's two routes in folder. `hop app` starts in folder when `config.json` has a credential and no folder, and no `HOP_FOLDER` or `--folder` gives one.

Step 1, the sign in, only in setup (else 409 `hop is set up on this Mac already.`):

```bash
curl -s -X POST $DOOR/local/v1/setup -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -d '{"server":"http://127.0.0.1:3931","username":"maya","password":"..."}'
# the status of step 2, or the running status for the account of before
curl -s -X POST $DOOR/local/v1/setup -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -d '{"server":"http://127.0.0.1:3931","new":true,"username":"nina","name":"Nina Shah","email":"nina@example.com","password":"..."}'
```

The door calls the server itself: with `new`, `POST /api/v1/register` first; then `POST /api/v1/login` and `POST /api/v1/devices` with the computer's name, as `hop init`. It writes `config.json` and goes on with no restart. It makes no folder. The password goes to the server only: it is never logged, kept or put in an event. A server's refusal comes back with its own status and line (`Invalid password` 401, `User not found` 404, `This username is already taken` 409); else 502 `hop cannot reach <server>.` or `<server> did not answer as a hop server.`; a wrong address is 400 as in Change server; 500 `This Mac could not keep its sign in.`

An account that was signed in here before on the same server (the username in any case, and not a new account) gets its own back, also when other accounts were signed in between. The door sends the `device_id` it kept, so the server gives that device a new credential and keeps its resources, switches and grants (`docs/internals.md`, 4.1). It takes the hop folder it kept, with no step 2, unless `HOP_FOLDER` or `--folder` names another; a kept folder that is missing is not made, since an empty one would take every resource away: hop runs and sends no list until it is back. Claude Code is connected again when it was connected as the owner signed out (`"agent": true`), or, after a removal, as after Change server. Any other account gets a new device and step 2, which offers `~/Desktop/hop-shared` as it is (with what the account before put in it, counted) or another folder the owner picks. No account ever gets the agent of another one: the Claude Code entries of the account before are taken out. A known limit when two accounts use one hop folder this way: a new version of a write that still waited, hidden, for the first account's server when it signed out is named by the second account's client to its own server, which does not know that run and answers Stop, so it is deleted.

Step 1 can also finish in the browser, for Google sign in: Google does not sign in inside an app's own window. Only in setup:

```bash
curl -s -X POST $DOOR/local/v1/setup/browser -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -d '{"server":"https://hop.ashpect.me"}'
# the status of step 1, with
# "browser":{"state":"waiting","server":"https://hop.ashpect.me","verify_url":"https://hop.ashpect.me/device?code=HOP-7F3KQZ&with=google","user_code":"HOP-7F3KQZ"}
curl -s -X POST $DOOR/local/v1/setup/browser/stop -H "X-Hop-Door: $KEY" -H "Origin: $DOOR"
# the status of step 1, with no browser; the status of step 2 when the browser approved a moment before
```

The door starts the sign in of `hop init` at that server (`POST /api/v1/device/start`, 15 seconds at most), opens its page with `&with=google` added, so the server's sign in page goes straight on to Google (not with `--no-browser`; the app links the page in any case), and polls. The owner signs in in the browser, checks that the page shows the code the app shows (`user_code`), and approves this Mac. Then the door does what a sign in with a password does after its login, with the username the server gives: an account that was signed in here before on the same server gets its device, hop folder and Claude Code back; any other gets a new device and step 2. A sign in with a password that ends first wins: Stop waiting, or a sign in with a password, before the server has answered the start, opens no page and polls nothing, and an approval that comes after a sign in with a password changes nothing. The app reads the status every 2 seconds and goes on by itself.

`browser` is in the status of step 1 only while a sign in in the browser waits, or after one failed: `{"state":"failed","server":"https://hop.ashpect.me","message":"Nobody approved this Mac in time. Try again."}`. It is never in the status of step 2 or of a running hop, and it is not the change of server that Settings shows. Its `message`:

| Why | `message` |
|---|---|
| The owner denied it | `The sign in was denied in the browser.` |
| The code expired, or nobody approved in time | `Nobody approved this Mac in time. Try again.` |
| The server refused, with one short line | `<server> answered: <its line, without its last ".">.` |
| The server cannot be reached | `hop cannot reach <server>.` |
| Not a hop server | `<server> did not answer as a hop server.` |
| `config.json` could not be written | `This Mac could not keep its sign in.` |

A failed one is shown until the next start or Stop waiting. Stop waiting stops a sign in that waits, and forgets one that failed; one the owner has approved already goes on. A sign in with a password that succeeds stops one that waits; one approved after it changes nothing. Errors of the start: 400 `Invalid JSON payload`, 400 for the address as in Change server, 409 `A sign in is waiting in the browser already. Stop it first.`, and 409 `hop is set up on this Mac already.` once hop runs. At step 2 both routes answer 409 `hop is not set up on this Mac yet`.

Step 2, "Use this folder", and before it, if the owner wants, another folder picked in the Mac's folder panel; both only in folder:

```bash
curl -s -X POST $DOOR/local/v1/setup/folder/choose -H "X-Hop-Door: $KEY" -H "Origin: $DOOR" \
  -d '{"folder":"/Users/maya/Projects/shared"}'
# the status of step 2, with "hop_folder":"/Users/maya/Projects/shared"
curl -s -X POST $DOOR/local/v1/setup/folder -H "X-Hop-Door: $KEY" -H "Origin: $DOOR"
# the running status, with "hop_folder":"/Users/maya/Projects/shared" and "welcome":true
```

The hop folder of step 2 is the `hop_folder` of the status: the folder the owner picked, else `HOP_FOLDER` or `--folder` when given, else `~/Desktop/hop-shared`, whether it is there or not and whatever it holds. `found` says it is there, and `items` how many things in it would become resources (what the watcher lists: no hidden items, no links); 0 when it is not there. "Use this folder" makes a folder that is not there; one that is there is taken as it is, nothing in it moved, renamed or deleted, and everything in it becomes a resource with every action on. A folder that holds more than 5000 such things is refused, here and when it is picked, and the status's `message` says so before the click: 409 `This folder holds <n> items, and hop can share at most 5000. Choose a folder with fewer.` (the server takes at most 5000 resources from a device). It keeps the folder in `config.json` with `"welcome": true`, and hop runs. When macOS keeps hop out: 409 `macOS does not let hop use your Desktop. Allow it in System Settings, Privacy & Security, Files and Folders, then try again.`, also in the status's `message` before the click (for a folder elsewhere the sentence names `your Documents folder`, `your Downloads folder`, or the folder itself). Else 409 `The hop folder could not be made at <path>.`, or 500 `This Mac could not keep its hop folder.`

The folder picked is kept in memory only, until it is used: a restart of `hop app` forgets it, and step 2 offers its own again. The choose route refuses:

| Why | Answer |
|---|---|
| `HOP_FOLDER` or `--folder` gave the hop folder | 409 `hop was started with its folder given (HOP_FOLDER or --folder). Change it there.` |
| The body is not JSON | 400 `Invalid JSON payload` |
| `folder` is not the absolute path of a folder that exists | 400 `Choose a folder on this Mac.` |
| The home folder, the Desktop, Documents or Downloads itself | 400 `hop needs a folder of its own, not your home folder. Choose or make a folder inside it.` (`your Desktop`, `your Documents folder`, `your Downloads folder`) |
| `/`, `/Volumes` or a disk in it, or `/System/Volumes/Data`, the root of the Mac's data disk | 400 `hop needs a folder of its own, not a whole disk. Choose or make a folder inside it.` |
| The client home, a folder in it, or a folder that holds it, by any name: a link, or another name of the same folder on disk such as `/private/var` for `/var` | 400 `hop keeps its own files in <client home>. Choose a folder apart from them.` |
| macOS keeps hop out of it | 409 `macOS does not let hop use <folder>. Allow it in System Settings, Privacy & Security, Files and Folders, then try again.` (or the words of the protected folder it is in, as above) |
| It holds more than 5000 things that would become resources | 409 `This folder holds <n> items, and hop can share at most 5000. Choose a folder with fewer.` |

Steps 3 and 4 are the app's `/welcome` (connect Claude Code, then "You're set."). Its "Open hop" ends them:

```bash
curl -s -X POST $DOOR/local/v1/welcome/done -H "X-Hop-Door: $KEY" -H "Origin: $DOOR"
# the running status, without "welcome"
```

Each step stays over a quit: `hop app` starts at step 2 again while it has a credential and no folder, and the app at `/welcome` while `welcome` is kept.

Sign out, in the icon's menu or in Settings. The door of `hop run` takes it too, from `hop signout`; `hop run` then ends, with status 0, instead of waiting at step 1:

```bash
curl -s -X POST $DOOR/local/v1/signout -H "X-Hop-Door: $KEY" -H "Origin: $DOOR"
# {"status":"signed out"}
```

In this order: the server signs the device out (`POST /api/v1/client/signout`; a 401 counts as done); a change of server that waits stops; `config.json` keeps everything but the credential, with `"agent": true` when Claude Code was connected; the entries this client added to Claude Code are taken out, with no call to the server, where the key ended already (one that cannot be removed keeps its name in `agents.json`, for the next Connect); the work stops at once. Then `hop app` waits at step 1 with no message, and the shell gets `setup`; a sign in that comes before the work has stopped (a read of a big folder takes a moment) is kept, and `hop app` goes on with it. A second sign out that waited for the first changes nothing and answers the same. The hop folder is not touched, and the server keeps the device with everything on it for the same account. When the server cannot sign it out, nothing changes and the owner is still signed in: 502 `hop cannot reach <server>. You are still signed in.`, 502 `<server> could not sign this Mac out. You are still signed in.`, or, for a server from before the sign out route, 502 `This hop server is older than this app and cannot sign a Mac out. Update the server first.`

A device removed while `hop app` runs sends it back to step 1 with the removal's message, and `config.json` kept; at the next start the same happens with its first call. A server that cannot be reached is not a removal: `hop app` runs and keeps trying.

The app's pages also ask the shell questions with an answer through `window.webkit.messageHandlers.hopAsk`: Open at Login, the system's folder picker for Change in Settings and for another folder at step 2, and Update Hop (`hop-mac/README.md`).

## Updates

- `hop app`, and only `hop app`, asks `https://github.com/ashpect/hop/releases/latest` which release of Hop for Mac is the newest: 5 seconds after it starts, then every 6 hours while it runs (time the Mac sleeps does not count), and sooner while its window is in view: the app reads the status each minute then, and at once when the owner comes back to it, and a read makes hop app ask again when the last time is 5 minutes ago or more. One GET, with the User-Agent `hop` and nothing else about the owner or the Mac, and it does not follow the redirect: the version is the tag the `Location` names, `.../releases/tag/v1.0.210`, without its `v`. Only `v` and three numbers count. Anything else, an error, or no answer in 30 seconds changes nothing, says nothing, and is tried again at the next turn. `hop run` never asks.
- The door's status carries it as `"latest": "1.0.210"`, in every state, once known; it is kept in memory only.
- `HOP_UPDATE_URL`, for tests: an address on this computer (`http` or `https` on `127.0.0.1`, `[::1]` or `localhost`, with a port) that answers as GitHub's does. Any other value: hop app asks nobody.
- The app shows Update Hop only in the Hop app's window, when `latest` is higher than the app's own version, number by number, and Hop is in an Applications folder. What a click does is the shell's: `hop-mac/README.md`, "Update Hop".
- Tests: `docs/internals.md`, 9.6.

## What it logs

Key=value lines on standard error. A line names the request, the resource, the action and the outcome, never a question, an answer, the credential or the secret. A failed run's detail (a plain sentence with no path, at most 500 characters) goes to the server, which logs it and keeps it with the request, for the owner to read in Activity. The asker never gets it.

The lines of a stop, a new version and the cleaner. None holds a question or an answer, and only the error of `a box could not be made` names a path, the box root:

| Line | Keys |
|---|---|
| `the server stopped a run` | `request` |
| `a new version was put in place` | `request`, `name` |
| `a new version was put in place under another name` (a warning) | `request`, `name` |
| `a new version could not be put in place` (a warning) | `request` |
| `a new version the server did not take was deleted` | `request` |
| `a box could not be made` (a warning) | `err` |
| `left-overs found` | `boxes`, `partial copies`, `new versions waiting` |

The lines of custom resources, which name a resource and never hold a prompt, a draft or arguments: `a custom resource waits for the owner` (`name`, `kind`), `a custom resource is approved` (`name`), `an action that was not picked is left out` (a warning, `name`, `why`), `a suggested action is left out` (`app`, `action`), `Claude Code could not suggest actions` (a warning, `app`, `err`), `a custom resource is left out of the registration` (a warning, `name`, `problem`), `the server refused a custom resource; the last custom resources it took are kept` (a warning, `err`), `the answers to custom resources could not be read; trying again` (a warning), `the store of custom resources could not be written` (a warning), `the hop server did not confirm a custom resource; it stays waiting` (a warning, `name`), `a server's own list of tools could not be read` (`name`), `a change was made, and its run gave no answer` (a warning, `action`, `why`), `Claude Code has hop-device` (`as`), `Claude Code could not add hop-device; custom resources cannot be set up from Claude Code` (a warning), and `hop-device could not be taken out of Claude Code` (a warning). A custom run is logged as any run: `run request=<id> resource=<name> action=<action> outcome=...`.

Two more warnings are about the entries in Claude Code: `hop could not be taken out of Claude Code`, at a sign out, and `agents.json cannot be read: hop does not know its entries in Claude Code any more`, once in a run of hop.

hop app logs `the newest Hop` (`version`) when the version it knows changes.

## Linux

The same `hop`, built for Linux (amd64 and arm64). `install-cli.sh` at the repo's root fetches it from the newest release into `~/.local/bin`; CI builds it and runs the client's tests on Linux on every push. What differs from a Mac:

| | On Linux |
|---|---|
| The app | There is no Hop app. `hop init`, `hop run` or `hop service install`, and the commands of hop CLI. The owner answers requests on the website |
| Ask, write and custom actions | Refused: there is no sandbox yet ("The sandbox", above). Read works. So does Connect, for Claude Code to send the owner's own requests |
| The hop folder | `~/hop-shared` where there is no `~/Desktop` |
| A renamed file | The same resource, as on a Mac. The moment a file was made is read with `statx`; a disk that does not keep it gives 0 |
| Opening a page or a folder | With `xdg-open`, only where there is a desktop (`DISPLAY` or `WAYLAND_DISPLAY`). On a server `hop init` prints the address, to open in a browser anywhere; `hop open` says `this computer has no desktop to open it on` |
| The device's name | The host name |
| The door's sentences | They still say "this Mac"; hop CLI prints "this computer" |

## Its tests

`docs/startup.md`, "Tests". The client's tests use a fake hop server and the fake agent; two of them run the real `/usr/bin/sandbox-exec` with harmless commands. CI runs them on macOS and on Linux. `TestHopCLI` runs hop CLI's commands against a real `hop run`, to `hop signout` and the next `hop init`; `TestServiceOnLinux`, `TestServiceOnAMac` and `TestServiceRefuses` check the service's file and what it asks the system, with a stand-in for `launchctl` and `systemctl`; `TestAskInit` and `TestOffAMac` the questions of `hop init` and what differs off a Mac. The fake server records `running`, can answer `stop`, `taken` and `now`, and can leave them out as an old server does.

The tests of the stop, the run limit, the hidden version and the cleaner, in `internal/client` and `internal/box`:

| Test | Proves |
|---|---|
| `TestStopFromTheServerEndsTheRun` | A slow ask the poll answers with `stop`: the agent's run ends within 2 seconds, the box root is empty, nothing is posted, the log line is there, and the id is not named again |
| `TestStoppedReadPostsNothing` | A read stopped half way posts nothing |
| `TestPollNamesWhatTheDeviceHolds` | `running` carries the runs going and the waiting versions; the poll right after the one that handed a run out names it; it is left out when there are none |
| `TestRunLimitFollowsTheDeadline` | A deadline 33 seconds ahead gives a timeout of 2 to 4 seconds; one far ahead, in the past or missing gives 2 minutes; a server clock 90 seconds behind the device's moves the deadline with it; no `now`, no deadline; `119 seconds` in words |
| `TestWriteSavesANewVersion` | After the run only `.hop-new-r1.notes.v2.md` is there; once put in place, `notes.v2.md`; a folder's second version is `atlas.v2` |
| `TestVersionAppearsOnlyAfterTheServerTookIt` | 200: put in place and the folder looked at again; 404, 400: deleted; 409: kept and named, then `taken` places it and `stop` deletes it; five 5xx on a run with no deadline: kept, named, then placed; a place that fails: one warning, and the id is not named again |
| `TestTimeoutAfterTheHideDeletesTheVersion` | A run past its limit after it saved: no version, no hidden one, `timeout` posted |
| `TestCleanerAtStart` | What the cleaner removes, names and leaves alone, as above; with no box root it cleans nothing there; a missing root counts as empty |
| `TestOldServerPlacesWaitingVersions` | Answers with no `stop` or `taken` put every waiting version in place |
| `TestRequestIDMustBeSafe` | `../x`, `a/b`, `a.b` and 65 characters: refused, nothing runs, nothing is named |
| `TestBoxRootIsPerHome` | Two homes give two roots `hop-boxes-<16 hex>`; a home reached through a link gives the same root; a root removed while the client idles is made again; a root that is a link or open to others: no box, the run fails |
| `TestBoxIsRemoved` | The box goes after each run (the id `no-change`) |
| `TestNextVersionCountsHiddenVersions` (`internal/box`) | With `.hop-new-x.notes.v2.md` there, the next version is `notes.v3.md` |

The tests of custom resources (`docs/internals.md`, 9.5): in `internal/client`, `custom_test.go` (the draft's refusals, the template, the limits, the samples, the store, the answers, the watcher's rules), `customrun_test.go` (the checks in order, an approved change that is not registered yet, the record's checks and the dry run's, a call that is done, another account), `once_test.go` (`no_call`, `until`, a quit in the middle of a run), `post_test.go` (a result handed in until the deadline, and one run however often it is sent), `checkcall_test.go`, `toollist_test.go` (a url server's own list), `mcp_test.go` (`hop mcp` with the fake agent and the fake server) and the tests of `hop-device` in `door_agents_test.go`; in `internal/agent`, `TestScopedCommand_Shapes` (the command lines, settings and sandbox profile, word for word), `TestReadRecord` and `TestFake_Custom`. Behind the build tag `claude`, never in the gate, `TestClaudeCustomWithAFakeModel` starts the real Claude Code CLI with a scripted model on this computer, a stand-in MCP server on 127.0.0.1, hop built for the hook and the real sandbox, and checks that only the approved call goes through, once (`docs/startup.md`, "Tests"). The tests of the integrations are `integrations_test.go` (hop's own drafts and the calls they fill, the picks, the owner's value, a failure and another try, another account, a server that does not answer, one set up by hand, the refusals), `suggest_test.go` (Suggest actions, Stop, what hop takes of a draft, the owner's words, the link), `answers_test.go` (what hop writes from each result) and, behind the tag `claude`, `TestIntegrationRuns`: the real model against a stand-in that answers in Google's shapes, with private events and planted instructions among them.
