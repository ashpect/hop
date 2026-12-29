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
popover, which opens over another app in full screen too. Everything hop does is in the child and the pages; the shell only frames them.

## Build

```sh
git clone https://github.com/ashpect/hop.git && cd hop
hop-mac/build.sh            # build/Hop.app and build/Hop.dmg at the repo root
hop-mac/build.sh --no-dmg   # only build/Hop.app
```

It needs Go 1.25 or newer, Node 22.12 or newer (`npm ci` runs when `hop-frontend/node_modules` is missing) and the Xcode
command line tools. It builds the client and the shell for arm64 and x86_64, the React app, the
icon (`icon.swift` draws it), copies `install.sh` from the repo root into `Contents/Resources`
(Update Hop runs it), signs ad hoc, and makes the DMG with a link to Applications. It
assembles in a temporary folder, so a failed build leaves the last good `build/Hop.app`.

`build/Hop.app/Contents/MacOS/Hop --check` tests the shell's own logic with no window: the events,
the paths a page may open, the door's origin, the menu bar title, the questions `hopAsk` takes
(Update Hop's too), why Hop cannot update itself where it is, that `install.sh` is inside the app,
the update's helper with a stand-in installer, a stand-in `open` and a stand-in alert, and
`hopAsk` itself answering a page of the door and refusing a page of another origin. Its last step is the
update's quit for real: Hop's own quit with a child that runs, and `hop check: ok` is said only once that
child has stopped and Hop goes (a quit that hangs fails the check after 20 seconds). With a script after it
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
`{open: "/people"}` shows the window at that path, `{height: N}` sizes the popover (40 to 600).

A question with an answer goes to the second handler, `window.webkit.messageHandlers.hopAsk.postMessage(m)`,
which returns a promise:

| m | The answer |
|---|---|
| `{ask: "login"}` | `{on, can, version}`: Open at Login is on; it can be (Hop is in an Applications folder); the app's version, such as `"1.0.107"` |
| `{login: true}` or `{login: false}` | switches Open at Login (on only from an Applications folder), then the same as `{ask: "login"}` with what is true now |
| `{ask: "folder"}` | the folder picker as a sheet on the window (one folder, "Choose"): `{path: "/Users/maya/Documents"}`, or `{path: null}` when the owner cancels |
| `{update: true}` | `{started: true}`, and Hop quits by itself a moment later while the installer inside it updates it; or `{started: false, message}` with one of the sentences of "Update Hop" below |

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

## Zoom

The View menu has "Zoom In" (Command and +, or = with no Shift), "Zoom Out" (Command and -) and
"Actual Size" (no key: Command 0 is "Open Hop"). A step is 10%, from 50% to 300% (`zoomAfter` in
`Logic.swift`). It is the window's page only, never the menu bar's popover, and it is kept in the
app's defaults (`PageZoom`) for the next start.

## Open at Login

The first time hop runs signed in from `/Applications` or `~/Applications`, it turns on Open at
Login once, and macOS tells the owner. After that it is the owner's to switch, from the Hop menu,
the menu bar item, the app's own switch (the last step of setting up, and Settings), or System Settings.
From any other place it cannot be switched on.

## Update Hop

- What the owner sees: at the lower right of the window, on every page but the popover, `Version 1.0.210 is out.` and `Update Hop`, when the client has seen a newer release (`docs/client.md`, "Updates") and Hop is in `/Applications` or `~/Applications`. A Hop run from its build folder never shows it.
- A click: the page asks `{update: true}`. The shell reads `Contents/Resources/install.sh` at the click and starts `/bin/sh -c <updateScript> hop-update <its pid> <the installer's text> <the folder Hop is in> <the log>` with the system's PATH, its output appended to the log. It answers `{started: true}` and quits as Quit Hop does. The helper waits for that Hop to end (60 seconds at most) and hands the installer's text to `/bin/sh` with `HOP_INSTALL_DIR` set to the folder Hop was in. The installer does what the install line does: downloads the newest `Hop.dmg`, checks the app's signature (and its developer, below), looks again that no Hop runs, swaps it in and opens it. The text of the helper is `updateScript` in `Logic.swift`.
- It never runs an installer it downloaded, nor a copy in a file: the one it runs came inside the app, under the app's signature, and is handed over in memory.
- The refusals before Hop quits show on the button's line, word for word: `Move Hop to your Applications folder first, then update it.`, `Rename this app to Hop, then update it.` (`install.sh` replaces only `Hop.app`; Finder's Keep Both makes `Hop 2.app`), `This account cannot change <folder>, so Hop cannot update itself there.`, and `Hop could not start the update.` when `install.sh` is missing or the helper did not start.
- If the installer refuses or fails after Hop has quit (the new Hop is not signed by the same developer or is older, macOS kept it from replacing the app, Hop was opened again or runs in another account, or the download failed or stalled for a minute), the helper opens the Hop that is there again and an alert says `Hop could not update itself.` and `The Hop you had is still there. What went wrong is in the log: <the log's path>`. Update Hop then shows again; the reason is in the log: the lines that start with `hop update`, and the installer's own sentence.
- The log: the shell writes `hop update: refused: <message>`, `hop update: could not start: <the system's reason>`, or `hop update: Hop quits, then the installer inside it updates the Hop in <folder>`. The helper appends, after Hop quit, `hop update: Hop quit; its installer runs`, then the installer's own lines (`Downloading Hop...`, `Hop 1.0.210 is in /Applications.`, or its sentence of refusal), and on a failure `hop update: the installer did not finish; the Hop that is there opens again`; or, when Hop never quit, `hop update: Hop did not quit, so nothing was changed`.
- Once Hop is signed with an Apple Developer ID, `install.sh` takes a new Hop over one that carries a team id only when it is Hop (`me.ashpect.hop`) signed with a Developer ID of that same team, and not older than it (number by number; the same version is taken, so the install line still repairs). So once releases are signed, never release with `HOP_UNSIGNED_RELEASE_OK`: every signed Hop would refuse that release.
- It cannot be tried without a release newer than the Hop that shows it; `--check` tests the helper with stand-ins, and the quit itself.
- Hop 1.0.221 to 1.0.231 cannot update themselves: their quit hangs on "Updating…" (it was asked from a Task, which holds the main queue that the wait for the child runs on), the helper gives up after 60 seconds and nothing is changed. Force quit that Hop and use the install line. The quit is a run loop timer since then (`quitSoon` in `App.swift`).

## Release

A release is a tag. GitHub builds `Hop.dmg` from the tagged commit (`.github/workflows/release.yml`)
and attaches it, with `install.sh` as it is in that commit, to a release of that tag. It also attaches hop for Linux, the command with no app (`hop-linux-amd64`, `hop-linux-arm64`, built by the same job and not signed), and `install-cli.sh`, which fetches it. The same `install.sh` is inside the app, for Update Hop. The README's
install line and its download link, and the website's front page (`hop-frontend/src/pages/Landing.tsx`), point at the newest release, so a change to either reaches
people only with a release.
The tag must be on `main` and must be the version the build gives that commit. The build refuses
any other tag:

```sh
git push origin main && v="v1.0.$(git rev-list --count main)" && git tag "$v" main && git push origin "$v"
```

A server must be updated before the Macs that use it. Update Hop does not update a server, so when a release needs a newer
one, add that to its notes, for people who run their own. A server of `v1.0.265`, for one, shows the owner the mark behind a connector's name
(`Google Calendar#3f9a1c2b`; `docs/internals.md`, 4.12).

Never attach a disk image built on your own Mac: a `hop-frontend/.env` there would be built into it.

## Signing

The release workflow signs in one of two ways.

**With the signing secrets set on the repository.** Hop.app and Hop.dmg are signed with an Apple
Developer ID (the hardened runtime, Apple's timestamp), Apple notarizes both, and each carries its
ticket (`hop-mac/sign.sh`). A Mac that downloaded Hop then opens it: macOS asks once whether to
open an app from the internet, and that is all. With a stable identity macOS also remembers what
Hop was allowed, such as the Desktop.

The secrets live in the repository's environment `release` (Settings, "Environments"), which only
`main` and the `v*` tags may use, so a workflow on any other branch cannot read them:

| Secret | What it is |
|---|---|
| `MAC_CERT_P12_BASE64` | The "Developer ID Application" certificate with its key, exported from Keychain Access as a `.p12` file, in base64 |
| `MAC_CERT_PASSWORD` | The password chosen when exporting that file |
| `APPLE_API_KEY_P8` | An App Store Connect API key for Apple's notary: the text of its `.p8` file |
| `APPLE_API_KEY_ID` | That key's id |
| `APPLE_API_ISSUER` | The issuer id shown above the keys, for a team key. Left out for an individual key |

Export the `.p12` to a folder outside this repository, with a long password, set each secret from the
file (`gh secret set <name> --env release < file`, nothing passes the clipboard), and delete the
files: the certificate stays in the login keychain, and Apple lets a `.p8` be downloaded once only.
An API key reaches App Store Connect only and can be revoked by itself, which is why the notary does
not get an app-specific password: that would also open the account's mail and calendars.

Only the job `sign` uses the environment. It runs Apple's own tools and `hop-mac/sign.sh` on the app
that the job `build` made, and never the app or anything else that was built. The actions it uses
are pinned to commits.

Before the first signed release, run the workflow by hand on `main` (Actions, "release", "Run
workflow"): it does everything but publish, and keeps the disk image as a file of the run. Apple can
hold a new account's first submissions for hours. The run prints each submission's id before it
waits, and a run whose wait ran out can simply be started again.

In this repository a tag fails instead of releasing unsigned when the secrets are missing. To allow
an unsigned release on purpose, set the repository variable `HOP_UNSIGNED_RELEASE_OK` to `true`.

**Without them** (a fork, or a build on your own Mac). Hop.app is signed ad hoc: there is no Apple
Developer ID behind it. On the Mac that built it, it opens. On a Mac that downloaded it, macOS
refuses the first open; the owner clicks "Done", then allows it within the hour in System Settings,
Privacy & Security, "Open Anyway" (macOS 15 and later ask for the password). Every new download
needs that again, and with no stable identity macOS may ask again for the Desktop.

`install.sh` at the repo root avoids the refusal: it downloads the disk image with `curl`, which does
not mark a file as downloaded, so Gatekeeper does not ask about the app it copies to Applications
(macOS still scans it for known malware).
