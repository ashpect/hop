"""The approval card: a notification about a waiting ask.

When someone asks for a grant and no rule answers, the server hands the pull
daemon an ask: who asks, and for which resource and permission. An ask
carries no request and no message, so the card shows none. The daemon shows
the owner the card and sends the answer. Renderers, best first:

- **swiftDialog** (3.1.1 or newer, if installed): a small non-blocking card
  in the top-right corner — AirDrop-ish, Approve/Deny buttons, no visible
  countdown. It takes the keyboard when it comes up, so it starts with
  --hidedefaultkeyboardaction: Return and Esc answer nothing. An older
  swiftDialog is not used, because 3.1.0 ignores that switch and Return
  approves. Preferred because macOS 26 denies Notification Center
  registration to anything without Apple-rooted signing, and swiftDialog
  (Developer-ID signed + notarized) is the closest thing that works. Found
  via $HOP_DIALOG_BIN, ~/.hop/Dialog.app, /usr/local/bin/dialog, its
  installer's /Library/Application Support/Dialog/Dialog.app, or PATH; a
  `dialog` only when it leads into a Dialog.app. It is started through its
  own launcher, `dialogcli`, when the app has one.
- **osascript** `display alert` (ships with macOS): the zero-dependency
  fallback, a blocking system alert. Linux tries zenity. Anything else
  shows no card.

On a Mac, a plain notification with no buttons goes out too, right before
the card: a small card in a corner is easy to miss.

Decisions are three-valued: "approve" (with a ttl), "reject" (an active no:
the server rejects the ask), and "ignore" (nobody answered, the card was
closed or failed, or no card could be shown). An ignore posts nothing, and
the ask still waits on the website. Every renderer can say "ignore": only a
tap on Deny is a reject.

The card is the product's trust moment, so it answers the four questions a
person actually has, in that order: WHO is asking, WHAT they get, for HOW LONG,
and HOW to take it back. macOS `display alert` gives us a headline + body split
and a caution badge, which reads far closer to a real permission sheet than a
plain dialog.

Deny is the DEFAULT button on purpose: a stray Return while the alert steals
focus must not hand out access. Approving is always a deliberate click.

The alert text rides in as `on run argv` arguments, never interpolated into the
AppleScript source, so nothing the server sends can inject script.
Stdlib only (subprocess, platform, plistlib, shutil).
"""

from __future__ import annotations

import os
import platform
import plistlib
import shutil
import subprocess

# How long a card may wait for a human. Then it closes, nothing is sent, and
# the ask still waits on the website.
DIALOG_TIMEOUT = 8 * 60

# Buttons → (decision, ttl_hours). macOS caps an alert at three buttons, so the
# menu is deny / short lease / day lease. Labels say the duration out loud —
# "Approve" alone hides the fact that a grant outlives this one request.
_APPROVE_1H = "Approve 1 hour"
_APPROVE_24H = "Approve 24 hours"
_DENY = "Deny"
_BUTTON_MAP = {
    _APPROVE_1H: ("approve", 1),
    _APPROVE_24H: ("approve", 24),
    _DENY: ("reject", None),
}


def _who(ask: dict) -> str:
    """'Dana Lee (dana)' when the ask carries a display name, else 'dana'."""
    sender = ask.get("sender") or "someone"
    # Kept on one line, whatever the server sent: no line break draws a fake row.
    name = " ".join(str(ask.get("sender_name") or "").split())
    return f"{name} ({sender})" if name else sender


def _scope_phrase(scope: str) -> tuple[str, str]:
    """('your documents', 'Read') from a 'documents/read' scope string."""
    resource, _, action = scope.partition("/")
    nouns = {
        "documents": "documents",
        "notes": "notes",
        "reminder": "reminders",
        "contacts": "contacts",
        "calendar": "calendar",
    }
    verbs = {"read": "Read", "write": "Write to"}
    noun = nouns.get(resource, resource or "data")
    verb = verbs.get(action, (action or "use").capitalize())
    return noun, verb


def _pretty_dirs(dirs: list[str] | None) -> str:
    """'~/Documents/work' — the folders this scope can actually reach, homed."""
    if not dirs:
        return ""
    home = os.path.expanduser("~")
    shown = [("~" + d[len(home):]) if d.startswith(home) else d for d in dirs[:2]]
    extra = len(dirs) - len(shown)
    return "  ·  ".join(shown) + (f"  +{extra} more" if extra > 0 else "")


def _card_text(ask: dict, dirs: list[str] | None = None) -> tuple[str, str]:
    """(headline, body) for the blocking card: who asks, for what, and where
    it lands. No words of a message: an ask has none."""
    sender = _who(ask)
    noun, verb = _scope_phrase(ask.get("scope") or "")

    headline = f"hop  ·  {sender} wants to {verb.lower()} your {noun}"

    # Short on purpose: an approval nobody reads is an approval nobody made.
    # Headline carries who + what, the body carries only what the headline
    # can't. Proportional font, so no column padding; the emoji column is what
    # lines the rows up.
    lines = [f"👤  {sender}, through their AI agent",
             f"🔓  {verb} your {noun} — nothing else"]
    where = _pretty_dirs(dirs)
    if where:
        lines.append(f"📂  {where}")
    lines += ["", "Approve grants access for the window you pick · revoke anytime in hop"]
    return headline, "\n".join(lines)


# Where swiftDialog's own installer puts the app. `brew install --cask
# swiftdialog` runs that installer.
_PKG_DIALOG = "/Library/Application Support/Dialog/Dialog.app/Contents/MacOS/Dialog"


def _launcher(path: str) -> str:
    """The `dialogcli` beside an app's own `Dialog` file, when there is one.

    swiftDialog 3 ships that launcher inside the app. Started by its inner
    file the app runs and opens no window (seen with swiftDialog 3.1 on macOS
    26.6: a window in 3 of 23 starts, against 18 of 18 through the launcher).
    The launcher's source names the cause: a SwiftUI bug drops the window
    when a switch with no value comes before the other arguments, so the
    launcher moves those switches to the end. It hands on the app's exit
    code, and the app quits when the launcher dies, so a card past its time
    still closes."""
    real = os.path.realpath(path)
    cli = os.path.join(os.path.dirname(real), "dialogcli")
    if os.path.basename(real) == "Dialog" and os.path.isfile(cli) and os.access(cli, os.X_OK):
        return cli
    return path


# The first swiftDialog whose card keeps Return from approving. 3.1.0 ignores
# --hidedefaultkeyboardaction: Return on the card approved there (seen on a
# real Mac), and 3.1.1 fixed it (its issue 696).
_MIN_SWIFTDIALOG = (3, 1, 1)


def _version(path: str) -> tuple[int, ...]:
    """The version of the Dialog.app that holds `path`, from its Info.plist.
    () when it cannot be read: older than every version."""
    bundle = os.path.realpath(path).rpartition("/Contents/MacOS/")[0]
    try:
        with open(bundle + "/Contents/Info.plist", "rb") as f:
            text = str(plistlib.load(f)["CFBundleShortVersionString"])
        return tuple(int(part) for part in text.split("."))
    except Exception:  # no file, not a plist, no such key, not numbers
        return ()


def _find_swiftdialog() -> str | None:
    """Locate a swiftDialog binary, most explicit first. None = none to use.

    A `dialog` counts only when its real path is inside a Dialog.app:
    Homebrew's ncurses `dialog` has the same name, fails on --mini, and would
    leave every ask with no card. $HOP_DIALOG_BIN alone may point outside
    one, and is then taken as given. A swiftDialog older than 3.1.1 is not
    used: Return on its card approves. A find that is the app's inner file
    is started through its launcher."""
    override = os.environ.get("HOP_DIALOG_BIN", "")
    candidates = [
        override,
        os.path.expanduser("~/.hop/Dialog.app/Contents/MacOS/Dialog"),
        "/usr/local/bin/dialog",
        _PKG_DIALOG,
        shutil.which("dialog"),
    ]
    for c in candidates:
        if not (c and os.path.isfile(c) and os.access(c, os.X_OK)):
            continue
        in_app, version = "/Dialog.app/" in os.path.realpath(c), _version(c)
        if (in_app or version) and version < _MIN_SWIFTDIALOG:
            print(f"hop: the swiftDialog at {c} is not 3.1.1 or newer (on an older "
                  "one, Return on the card approves): not used. Update it "
                  "(brew upgrade --cask swiftdialog).", flush=True)
        elif c == override:
            return c
        elif in_app:
            return _launcher(c)
    return None


def _mini_text(ask: dict) -> tuple[str, str]:
    """(title, message) for the minimal corner card: who asks, then the scope
    and the lease. The lease line is the honest bit: this answer really does
    mint a grant. No words of a message: an ask has none."""
    sender = _who(ask)
    resource, _, action = (ask.get("scope") or "").partition("/")
    return f"hop — {sender} asks", f"{resource or 'access'} / {action or 'use'} · 1h grant"


def _swiftdialog_argv(bin_path: str, ask: dict) -> list[str]:
    """The exact command line for the corner card. Split out from the runner
    so the card a given ask produces can be asserted on directly: a test
    that needs a real swiftDialog to see it is a test nobody runs."""
    title, message = _mini_text(ask)
    return [
        bin_path, "--mini", "--position", "topright", "--ontop", "--moveable",
        "--title", title, "--message", message,
        "--button1text", "Approve", "--button2text", _DENY,
        # Return and Esc answer nothing: approving is a click, as on the alert.
        "--hidedefaultkeyboardaction",
    ]


def _swiftdialog_card(bin_path: str, ask: dict) -> tuple[str, int | None] | None:
    """Show the minimal swiftDialog card. Returns the decision, or None when
    the tool itself failed to run (caller falls back to the blocking alert).

    The card carries no visible timer on purpose — we enforce the window by
    killing the subprocess, so an ignored card just vanishes."""
    argv = _swiftdialog_argv(bin_path, ask)
    try:
        proc = subprocess.run(argv, capture_output=True, text=True,
                              timeout=DIALOG_TIMEOUT)
    except subprocess.TimeoutExpired:
        # run() already killed the card; nobody answered.
        return ("ignore", None)
    except (OSError, ValueError) as exc:
        print(f"hop: swiftDialog unavailable ({exc}) — falling back.", flush=True)
        return None
    if proc.returncode == 0:  # button1 = Approve
        return ("approve", 1)
    # ponytail: the launcher reports a card killed by a signal as that
    # signal's number, so a `kill -INT` on the card reads as Deny. Nothing
    # sends one by itself (log out is 15, a kill 9 or 15). If that changes,
    # take the answer from the card's own output, not its exit code.
    if proc.returncode == 2:  # button2 = Deny
        return ("reject", None)
    if proc.returncode == 10:  # ⌘Q — dismissed without a verdict
        return ("ignore", None)
    # Anything else (killed, internal error): no verdict was given — never
    # treat a tool hiccup as the human saying no.
    return ("ignore", None)


def _notify(ask: dict) -> None:
    """One plain macOS notification beside the card, since a small card in a
    corner is easy to miss. No buttons: the card is where the owner answers.
    The text rides in as `on run argv` arguments, as on the alert. Best
    effort: it never holds up the card for long or fails it."""
    noun, verb = _scope_phrase(ask.get("scope") or "")
    argv = ["osascript", "-e", "on run argv",
            "-e", "display notification (item 2 of argv) with title (item 1 of argv)",
            "-e", "end run", "--", "hop", f"{_who(ask)} asks to {verb.lower()} your {noun}"]
    try:
        subprocess.run(argv, capture_output=True, timeout=5)
    except (OSError, ValueError, subprocess.TimeoutExpired) as exc:
        print(f"hop: no notification ({exc}).", flush=True)


def ask_approval(ask: dict, dirs: list[str] | None = None) -> tuple[str, int | None]:
    """Show the card for an ask and return (decision, ttl_hours).

    decision is "approve", "reject", or "ignore" (see module docstring);
    ttl_hours is the grant lifetime the approve button stands for, in hours.
    `dirs` are the folders this scope can reach, shown on the blocking card
    so "read your documents" is concrete. No card at all is an ignore."""
    if platform.system() == "Darwin":
        _notify(ask)
        if (bin_path := _find_swiftdialog()) is not None:
            result = _swiftdialog_card(bin_path, ask)
            if result is not None:
                return result
        headline, body = _card_text(ask, dirs)
        return _macos_dialog(headline, body)
    headline, body = _card_text(ask, dirs)
    # Best-effort Linux fallback.
    if shutil.which("zenity"):
        return _zenity_dialog(headline, body)
    print("hop: no card can be shown on this computer: nothing sent "
          "(answer on the website).", flush=True)
    return ("ignore", None)


def _macos_dialog(headline: str, body: str) -> tuple[str, int | None]:
    # argv-passed strings (on run argv) → no AppleScript string interpolation,
    # so nothing in the text can escape into executable script. `as critical`
    # gets the caution badge; `giving up after` lets the alert time itself out
    # (reported as "gave up:true") instead of being killed mid-draw. The
    # button labels are our own constants: nothing from the server reaches
    # this script text.
    buttons = [_DENY, _APPROVE_1H, _APPROVE_24H]
    button_list = ", ".join(f'"{b}"' for b in buttons)
    src = [
        "on run argv",
        # An Apple event to another app waits 2 minutes by default, and the
        # alert waits 8: without this, a click after 2 minutes is lost.
        f"with timeout of {DIALOG_TIMEOUT + 60} seconds",
        'tell application "System Events" to display alert (item 1 of argv) '
        'message (item 2 of argv) as critical '
        f'buttons {{{button_list}}} '
        f'default button "{_DENY}" '
        f"giving up after {DIALOG_TIMEOUT}",
        "end timeout",
        "end run",
    ]
    argv = ["osascript"]
    for line in src:
        argv += ["-e", line]
    argv += [headline, body]
    try:
        # Backstop only — AppleScript gives up first under normal conditions.
        proc = subprocess.run(argv, capture_output=True, text=True,
                              timeout=DIALOG_TIMEOUT + 90)
    except subprocess.TimeoutExpired:
        print("hop: nobody answered the card: nothing sent.", flush=True)
        return ("ignore", None)
    except (OSError, ValueError) as exc:
        print(f"hop: could not show the card ({exc}): nothing sent.", flush=True)
        return ("ignore", None)
    if proc.returncode != 0:  # the alert failed or was closed: no verdict
        return ("ignore", None)
    # stdout like: "button returned:Approve 1 hour, gave up:false"
    button = ""
    for part in proc.stdout.strip().split(","):
        part = part.strip()
        if part.startswith("gave up:") and part[len("gave up:"):].strip() == "true":
            print("hop: nobody answered the card: nothing sent.", flush=True)
            return ("ignore", None)
        if part.startswith("button returned:"):
            button = part[len("button returned:"):].strip()
    return _BUTTON_MAP.get(button, ("ignore", None))


def _pango_escape(s: str) -> str:
    """Escape the three characters Pango treats as markup."""
    return s.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def _zenity_dialog(headline: str, body: str) -> tuple[str, int | None]:
    # OK is Approve 1 hour, Cancel is Deny, and an extra button, which prints
    # its label when clicked, is Approve 24 hours.
    # zenity reads --text as Pango markup, and the card carries names the
    # server sent: escape them so a "<b>" is shown, not obeyed. The one
    # deliberate tag (the headline's bold) is added after the escape.
    headline, body = _pango_escape(headline), _pango_escape(body)
    try:
        proc = subprocess.run(
            ["zenity", "--question", "--title=hop — approval needed",
             f"--text=<b>{headline}</b>\n\n{body}",
             f"--ok-label={_APPROVE_1H}", f"--cancel-label={_DENY}",
             f"--extra-button={_APPROVE_24H}",
             "--default-cancel", f"--timeout={DIALOG_TIMEOUT}"],
            capture_output=True, text=True, timeout=DIALOG_TIMEOUT + 30,
            # Deny, Esc and GTK failing to open a window all exit 1 by
            # default. Give Deny and Esc their own codes, so 1 means no window.
            env={**os.environ, "ZENITY_ESC": "3", "ZENITY_CANCEL": "4"})
    except (OSError, ValueError, subprocess.TimeoutExpired):
        return ("ignore", None)
    if proc.returncode == 0:
        return ("approve", 1)
    if proc.stdout.strip() == _APPROVE_24H:  # the extra button, whatever its exit code
        return ("approve", 24)
    if proc.returncode == 4:  # Deny
        return ("reject", None)
    return ("ignore", None)  # no window (1), closed (3), no answer (5), or an error
