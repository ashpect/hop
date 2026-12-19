# Hop for Mac

Hop.app is hop's own macOS client: one app to install, open and sign in to. It holds the client
(`hop`, from `hop-client/`) and the owner's app (`hop-frontend/`, built), and puts them in one
window with the rooms and an item in the menu bar (`03-client-execution.md`, "Hop's macOS client").
The commands `hop init`, `hop run` and `hop open` still work for anyone who wants a terminal.

```
  Claude Code           Hop.app on this Mac                          the server
  (the agent)    --->   the client and its UI                 <--->  (hop-backend)
                        +--------------------------------+
                        | Hop (Swift): window, menu bar  |
                        |   | starts, reads events       |
                        |   v                            |
                        | hop app (Go): the client, and  |
                        |   the local door on 127.0.0.1  |
                        |   that serves the React app    |
                        +--------------------------------+
```

The shell (`*.swift` here) is small on purpose. It starts one child, `Contents/Resources/hop app`,
shows the child's local door in a web view, and shows the door's `/menu` page in the menu bar's
popover. Everything hop does is in the child and the pages; the shell only frames them.

## Build

```sh
git clone https://github.com/ashpect/hop.git && cd hop
hop-mac/build.sh            # build/Hop.app and build/Hop.dmg at the repo root
hop-mac/build.sh --no-dmg   # only build/Hop.app
```

It needs Go 1.25 or newer, Node 22.12 or newer (`npm ci` runs when `hop-frontend/node_modules` is missing) and the Xcode
command line tools. It builds the client and the shell for arm64 and x86_64, the React app, the
icon (`icon.swift` draws it), signs ad hoc, and makes the DMG with a link to Applications. It
assembles in a temporary folder, so a failed build leaves the last good `build/Hop.app`.

`build/Hop.app/Contents/MacOS/Hop --check` tests the shell's own logic with no window: the events,
the paths a page may open, the door's origin, the menu bar title, the questions `hopAsk` takes, and
`hopAsk` itself answering a page of the door and refusing a page of another origin. With a script after it
(`--check hop-mac/check-child.sh`) it also runs that stand-in as the child: its events arrive,
its stderr reaches the log, it is started again when it ends, and quitting ends it. CI runs both.

## The child's events

`hop app` writes one JSON object a line on stdout; its log goes to stderr.

| Event | Meaning | The shell |
|---|---|---|
| `{"event":"door","url":"http://127.0.0.1:<port>/open?k=<key>"}` | the door listens (once, first) | loads it in the window |
| `{"event":"state","state":"setup"}` | not set up, signed in with no hop folder yet, signed out, or the device was removed | reloads `/` and `/menu` |
| `{"event":"state","state":"busy"}` | another hop runs on this Mac | reloads `/` and `/menu` |
| `{"event":"state","state":"running"}` | signed in and running; again after Change server or a move of the hop folder | reloads `/` and `/menu` (only `/menu` when it was running already) |
| `{"event":"waiting","count":N}` | requests and people waiting on the owner | shows N in the menu bar, and fires `hop:waiting` in both pages, which read again |

The pages talk back with `window.webkit.messageHandlers.hop.postMessage(...)`:
`{open: "/requests"}` shows the window at that path, `{height: N}` sizes the popover (80 to 600).

A question with an answer goes to the second handler, `window.webkit.messageHandlers.hopAsk.postMessage(m)`,
which returns a promise:

| m | The answer |
|---|---|
| `{ask: "login"}` | `{on, can, version}`: Open at Login is on; it can be (Hop is in an Applications folder); the app's version, such as `"1.0.107"` |
| `{login: true}` or `{login: false}` | switches Open at Login (on only from an Applications folder), then the same as `{ask: "login"}` with what is true now |
| `{ask: "folder"}` | the folder picker as a sheet on the window (one folder, "Choose"): `{path: "/Users/maya/Documents"}`, or `{path: null}` when the owner cancels |

Anything else, or a question from another page, rejects the promise.
Only the door's own pages are heard, in their main frame. Any other address opens in the default browser.

Only one Hop.app runs: a second copy, such as the one in the disk image, shows the first and ends.

When the shell quits, it sends the child SIGTERM and kills it after 5 seconds. The child's stdin is
a pipe the shell holds, so if the shell crashes the child sees its end and stops too. A child that
ends by itself is started again after 2 seconds, then 4, 8 and 16; after 5 quick failures in a row
the window says hop could not start, where the log is, and offers Try again.

## Try it without touching a hop that is set up

The child reads the same settings as `hop run`, and the shell passes its environment on. Run the
binary inside the app directly, with scratch folders:

```sh
HOP_CLIENT_HOME=/tmp/hop-try/home HOP_FOLDER=/tmp/hop-try/folder HOP_LOG=/tmp/hop-try/hop.log \
  HOP_CLAUDE_BIN=/nonexistent build/Hop.app/Contents/MacOS/Hop
```

This opens the real window. Only one hop runs per client home, so a second one with the same
`HOP_CLIENT_HOME` waits ("busy") until the first quits.

## The log

`~/Library/Logs/Hop/hop.log` (Console.app shows it), or the file `HOP_LOG` names. Over 5 MB it
moves to `hop.log.1` and a new one starts. Nothing about a password is ever written to it.

## Open at Login

The first time hop runs signed in from `/Applications` or `~/Applications`, it turns on Open at
Login once, and macOS tells the owner. After that it is the owner's to switch, from the Hop menu,
the menu bar item, the app's own switch (the last step of setting up, and Settings), or System Settings.
From any other place it cannot be switched on.

## Release

A release is a tag. GitHub builds `Hop.dmg` from the tagged commit (`.github/workflows/release.yml`)
and attaches it, with `install.sh` as it is in that commit, to a release of that tag. The README's
install line and its download link, and the website's front page (`hop-frontend/src/pages/Landing.tsx`), point at the newest release, so a change to either reaches
people only with a release.
The tag must be on `main` and must be the version the build gives that commit. The build refuses
any other tag:

```sh
git push origin main && v="v1.0.$(git rev-list --count main)" && git tag "$v" main && git push origin "$v"
```

Never attach a disk image built on your own Mac: a `hop-frontend/.env` there would be built into it.

## Signing

Hop.app is signed ad hoc: there is no Apple Developer ID behind it. On the Mac that built it, it
opens. On a Mac that downloaded it, macOS refuses the first open; the owner clicks "Done", then
allows it within the hour in System Settings, Privacy & Security, "Open Anyway" (macOS 15 and later
ask for the password). Every new download needs that again, and with no stable identity macOS may
ask again for the Desktop. A Developer ID and notarization would remove all of it.

`install.sh` at the repo root avoids the refusal: it downloads the disk image with `curl`, which does
not mark a file as downloaded, so Gatekeeper does not ask about the app it copies to Applications
(macOS still scans it for known malware).
