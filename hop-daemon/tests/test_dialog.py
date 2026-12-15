"""Tests for the approval card and for what the daemon does with an ask.

The card: the swiftDialog binary is stubbed with tiny shell scripts, and
osascript and zenity are reached through a fake subprocess.run, so these run
anywhere and nothing shows on screen. A guard fails any test that would start
a program no test wrote.

The ask: the REAL poll loop and post_decision talk to a stubbed urlopen, and
a fake card answers. An ask is a notification: nothing in it ever runs."""

from __future__ import annotations

import http.client
import io
import json
import os
import plistlib
import stat
import subprocess
import tempfile
import threading
import time
import unittest
import urllib.error
from unittest import mock

from daemon import dialog, poll, server
from daemon.context import HopResult

_REAL_RUN = subprocess.run


def _only_test_programs(argv, *args, **kwargs):
    """No real card from a test: only a program a test wrote to the temp
    folder may start (the swiftDialog stubs below)."""
    tmp = os.path.realpath(tempfile.gettempdir()) + os.sep
    if not os.path.realpath(argv[0]).startswith(tmp):
        raise AssertionError(f"a test tried to start {argv[0]!r}")
    return _REAL_RUN(argv, *args, **kwargs)


def setUpModule():
    guard = mock.patch.object(dialog.subprocess, "run", _only_test_programs)
    guard.start()
    unittest.addModuleCleanup(guard.stop)


def _stub_bin(dir_: str, body: str) -> str:
    path = os.path.join(dir_, "dialog-stub")
    with open(path, "w") as f:
        f.write("#!/bin/sh\n" + body + "\n")
    os.chmod(path, os.stat(path).st_mode | stat.S_IXUSR)
    return path


# What the server sends in a poll answer: {"ask": ASK}. No request, no message.
ASK = {"request_id": "req-1", "sender": "dana", "sender_name": "Dana Lee",
       "scope": "calendar/read"}
DOCS = {"request_id": "req-2", "sender": "dana", "sender_name": "Dana Lee",
        "scope": "documents/write"}
DIRS = [os.path.expanduser("~") + "/Documents/work", "/srv/shared", "/srv/three"]


class SwiftDialogCardTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)

    def test_button1_is_approve_1h(self):
        bin_ = _stub_bin(self.tmp.name, "exit 0")
        self.assertEqual(dialog._swiftdialog_card(bin_, ASK), ("approve", 1))

    def test_button2_is_reject(self):
        bin_ = _stub_bin(self.tmp.name, "exit 2")
        self.assertEqual(dialog._swiftdialog_card(bin_, ASK), ("reject", None))

    def test_quit_is_ignore(self):
        bin_ = _stub_bin(self.tmp.name, "exit 10")
        self.assertEqual(dialog._swiftdialog_card(bin_, ASK), ("ignore", None))

    def test_unknown_exit_is_ignore_not_reject(self):
        # A tool hiccup is not the human saying no.
        bin_ = _stub_bin(self.tmp.name, "exit 7")
        self.assertEqual(dialog._swiftdialog_card(bin_, ASK), ("ignore", None))

    def test_timeout_is_ignore(self):
        bin_ = _stub_bin(self.tmp.name, "sleep 5")
        with mock.patch.object(dialog, "DIALOG_TIMEOUT", 1):
            self.assertEqual(dialog._swiftdialog_card(bin_, ASK), ("ignore", None))

    def test_unrunnable_binary_falls_back(self):
        path = os.path.join(self.tmp.name, "not-executable")
        with open(path, "w") as f:
            f.write("not a program")
        # Not executable → subprocess raises OSError → None (caller falls back).
        with mock.patch("builtins.print"):
            self.assertIsNone(dialog._swiftdialog_card(path, ASK))

    def test_find_prefers_env_override(self):
        bin_ = _stub_bin(self.tmp.name, "exit 0")
        with mock.patch.dict(os.environ, {"HOP_DIALOG_BIN": bin_}):
            self.assertEqual(dialog._find_swiftdialog(), bin_)

    def _on_path(self, target: str) -> str:
        """A `dialog` on PATH that is a link to target, with a scratch HOME,
        no HOP_DIALOG_BIN, no /usr/local/bin/dialog and no swiftDialog from
        its installer. Returns the link."""
        bindir = os.path.join(self.tmp.name, "bin")
        os.makedirs(bindir)
        link = os.path.join(bindir, "dialog")
        os.symlink(target, link)
        isfile = os.path.isfile
        hidden = ("/usr/local/bin/dialog", dialog._PKG_DIALOG)
        for patch in (mock.patch.dict(os.environ, {"PATH": bindir, "HOME": self.tmp.name}),
                      mock.patch.object(dialog.os.path, "isfile",
                                        lambda p: p not in hidden and isfile(p))):
            patch.start()
            self.addCleanup(patch.stop)
        os.environ.pop("HOP_DIALOG_BIN", None)
        return link

    def test_homebrews_ncurses_dialog_is_not_swiftdialog(self):
        # `brew install dialog` puts the ncurses tool on PATH under the same
        # name. It fails on --mini, so taking it would show no card at all.
        ncurses = _stub_bin(self.tmp.name, "exit 255")
        self._on_path(ncurses)
        self.assertIsNone(dialog._find_swiftdialog())

    def _app(self, version: str | None = "3.1.1", launcher: bool = False) -> tuple[str, str]:
        """A Dialog.app in the temp folder: (its inner file, the `dialogcli`
        beside it, which swiftDialog 3 ships and `launcher` asks for).
        `version` goes into its Info.plist; None leaves that file out."""
        contents = os.path.join(self.tmp.name, "Dialog.app", "Contents")
        macos = os.path.join(contents, "MacOS")
        os.makedirs(macos)
        self._set_version(contents, version)
        app, cli = os.path.join(macos, "Dialog"), os.path.join(macos, "dialogcli")
        os.rename(_stub_bin(self.tmp.name, "exit 0"), app)
        if launcher:
            os.rename(_stub_bin(self.tmp.name, "exit 0"), cli)
        return app, cli

    @staticmethod
    def _set_version(contents: str, version: str | None) -> None:
        plist = os.path.join(contents, "Info.plist")
        if version is None:
            if os.path.exists(plist):
                os.remove(plist)
            return
        with open(plist, "wb") as f:
            plistlib.dump({"CFBundleShortVersionString": version}, f)

    def test_a_dialog_that_leads_into_a_dialog_app_is_swiftdialog(self):
        # swiftDialog's installer links `dialog` into its app bundle.
        app, _ = self._app()
        link = self._on_path(app)
        self.assertEqual(dialog._find_swiftdialog(), link)

    def test_swiftdialog_where_its_installer_puts_it_is_found(self):
        # Its installer, which `brew install --cask swiftdialog` runs, puts the
        # app in /Library/Application Support/Dialog, whatever it puts at
        # /usr/local/bin/dialog. Here only Homebrew's dialog is on PATH.
        app, _ = self._app()
        self._on_path(_stub_bin(self.tmp.name, "exit 255"))
        with mock.patch.object(dialog, "_PKG_DIALOG", app):
            self.assertEqual(dialog._find_swiftdialog(), app)

    def test_an_app_with_its_own_launcher_is_started_through_it(self):
        # Started by its inner file, swiftDialog 3 opens no window.
        app, cli = self._app(launcher=True)
        self._on_path(app)
        self.assertEqual(dialog._find_swiftdialog(), os.path.realpath(cli))

    def test_the_override_is_taken_as_given_beside_a_launcher_too(self):
        app, _ = self._app(launcher=True)
        with mock.patch.dict(os.environ, {"HOP_DIALOG_BIN": app}):
            self.assertEqual(dialog._find_swiftdialog(), app)

    def test_a_swiftdialog_where_return_approves_is_not_used(self):
        # 3.1.0 ignores --hidedefaultkeyboardaction, so Return on its card
        # approves. A version that cannot be read counts as old. The override
        # is not spared when it points into an app.
        app, cli = self._app(launcher=True)
        self._on_path(app)
        contents = os.path.dirname(os.path.dirname(app))
        for version, usable in (("3.1.0", False), ("2.5.6", False), ("3.1", False), ("", False),
                                ("three", False), (None, False),
                                ("3.1.1", True), ("3.2", True), ("4.0.0", True), ("10.0", True)):
            self._set_version(contents, version)
            for override in (False, True):
                env = {"HOP_DIALOG_BIN": app} if override else {}
                want = None if not usable else app if override else os.path.realpath(cli)
                with self.subTest(version=version, override=override), \
                     mock.patch.dict(os.environ, env), mock.patch("builtins.print") as said:
                    self.assertEqual(dialog._find_swiftdialog(), want)
                    self.assertEqual(bool(said.call_args_list), not usable)
        # An old app under another name is no way around it.
        renamed = os.path.join(self.tmp.name, "Old.app")
        os.rename(os.path.dirname(contents), renamed)
        self._set_version(os.path.join(renamed, "Contents"), "3.1.0")
        inner = os.path.join(renamed, "Contents", "MacOS", "Dialog")
        with mock.patch.dict(os.environ, {"HOP_DIALOG_BIN": inner}), mock.patch("builtins.print"):
            self.assertIsNone(dialog._find_swiftdialog())


# The Mac's notification, up to its two arguments: the title and the body.
NOTE = ["osascript", "-e", "on run argv",
        "-e", "display notification (item 2 of argv) with title (item 1 of argv)",
        "-e", "end run", "--"]


def _show(system, swift, zenity, results, ask=ASK, notify=(0, ""), notes=None):
    """ask_approval with subprocess.run faked: one (returncode, stdout) per
    card call, or an exception to raise. A notification answers `notify` the
    same way and goes to `notes`, not to the argvs. Returns (argvs, decision,
    kwargs)."""
    seen, kwargs, todo = [], [], list(results)
    notes = [] if notes is None else notes

    def fake_run(argv, **kw):
        if argv[:len(NOTE)] == NOTE:
            assert kw.get("timeout", 99) <= 5, kw  # never holds up the card
            notes.append(argv)
            result = notify
        else:
            seen.append(argv)
            kwargs.append(kw)
            result = todo.pop(0)
        if isinstance(result, BaseException):
            raise result
        return subprocess.CompletedProcess(argv, result[0], stdout=result[1], stderr="")

    with mock.patch.object(dialog.subprocess, "run", fake_run), \
         mock.patch.object(dialog.platform, "system", return_value=system), \
         mock.patch.object(dialog, "_find_swiftdialog", return_value=swift), \
         mock.patch.object(dialog.shutil, "which",
                           return_value="/usr/bin/zenity" if zenity else None), \
         mock.patch("builtins.print"):
        decision = dialog.ask_approval(ask, DIRS)
    assert todo == [], todo
    return seen, decision, kwargs


# The exact argv of each card. Who asks ("Display Name (username)"), for
# what, and the buttons: Approve and Deny on the corner card; Deny, Approve 1
# hour and Approve 24 hours on the alert and in zenity.
_HEADLINE = "hop  ·  Dana Lee (dana) wants to write to your documents"
_BODY = ("👤  Dana Lee (dana), through their AI agent\n"
         "🔓  Write to your documents — nothing else\n"
         "📂  ~/Documents/work  ·  /srv/shared  +1 more\n\n"
         "Approve grants access for the window you pick · revoke anytime in hop")
SWIFT_CARD = [
    "/fake/dialog", "--mini", "--position", "topright", "--ontop", "--moveable",
    "--title", "hop — Dana Lee (dana) asks",
    "--message", "calendar / read · 1h grant",
    "--button1text", "Approve", "--button2text", "Deny",
    "--hidedefaultkeyboardaction"]
ALERT_CARD = [
    "osascript", "-e", "on run argv", "-e", "with timeout of 540 seconds", "-e",
    'tell application "System Events" to display alert (item 1 of argv) message '
    '(item 2 of argv) as critical buttons {"Deny", "Approve 1 hour", "Approve 24 hours"} '
    'default button "Deny" giving up after 480',
    "-e", "end timeout", "-e", "end run", _HEADLINE, _BODY]
ZENITY_CARD = [
    "zenity", "--question", "--title=hop — approval needed",
    f"--text=<b>{_HEADLINE}</b>\n\n{_BODY}",
    "--ok-label=Approve 1 hour", "--cancel-label=Deny",
    "--extra-button=Approve 24 hours", "--default-cancel", "--timeout=480"]


class CardTests(unittest.TestCase):
    """Who asks and for what, and how long an approval lasts. Never a
    message: an ask has none."""

    def test_each_card_shows_who_asks_for_what_and_its_buttons(self):
        for name, system, swift, zenity, ask, want in (
                ("corner card", "Darwin", "/fake/dialog", False, ASK, SWIFT_CARD),
                ("alert", "Darwin", None, False, DOCS, ALERT_CARD),
                ("zenity", "Linux", None, True, DOCS, ZENITY_CARD)):
            with self.subTest(name):
                seen, _, _ = _show(system, swift, zenity, [(0, "")], ask)
                self.assertEqual(seen, [want])

    def test_the_alert_listens_as_long_as_it_is_up(self):
        # An Apple event to System Events fails after 2 minutes unless told
        # otherwise, and the alert stays 8: a click after 2 minutes must count.
        seen, _, _ = _show("Darwin", None, False, [(0, "")], DOCS)
        script = seen[0][2:-2:2]  # the lines after each -e
        self.assertEqual(script[1], f"with timeout of {dialog.DIALOG_TIMEOUT + 60} seconds")
        self.assertEqual(script[-2:], ["end timeout", "end run"])

    def test_return_on_the_corner_card_answers_nothing(self):
        # swiftDialog maps Return to button1 (Approve) unless told not to.
        self.assertIn("--hidedefaultkeyboardaction",
                      dialog._swiftdialog_argv("/fake/dialog", ASK))

    def test_the_person_is_named_by_display_name_and_username(self):
        for ask, want in (
                ({"sender": "dana", "sender_name": "Dana Lee"}, "Dana Lee (dana)"),
                ({"sender": "dana", "sender_name": ""}, "dana"),
                ({"sender": "dana"}, "dana"),
                ({"sender": "dana", "sender_name": "  Dana\nLee  "}, "Dana Lee (dana)"),
                ({}, "someone")):
            with self.subTest(ask=ask):
                self.assertEqual(dialog._who(ask), want)
                ask = dict(ask, scope="notes/read")
                self.assertEqual(dialog._mini_text(ask)[0], f"hop — {want} asks")
                self.assertIn(f"👤  {want}, through their AI agent", dialog._card_text(ask)[1])

    def test_no_words_of_a_message_on_any_card(self):
        # Even an ask that wrongly carries a request shows none of it.
        wrong = dict(DOCS, message="SECRET words", instruction="SECRET words",
                     hop_id="hop-1", payload={"message": "SECRET words"})
        for system, swift, zenity in (("Darwin", "/fake/dialog", False),
                                      ("Darwin", None, False), ("Linux", None, True)):
            with self.subTest(system=system, swift=swift, zenity=zenity):
                seen, _, _ = _show(system, swift, zenity, [(0, "")], wrong)
                self.assertNotIn("SECRET", json.dumps(seen, ensure_ascii=False))
                self.assertEqual(seen, _show(system, swift, zenity, [(0, "")], DOCS)[0])

    def test_pango_markup_is_escaped_for_zenity(self):
        self.assertEqual(dialog._pango_escape('<b>a</b>&c'), "&lt;b&gt;a&lt;/b&gt;&amp;c")


class CardOutcomeTests(unittest.TestCase):
    """Only the Approve buttons and Deny are answers. Nobody answering, a
    closed card, a failed card or no card at all is "ignore", on every kind
    of card: nothing is posted."""

    def test_corner_card(self):
        for result, want in (((0, ""), ("approve", 1)), ((2, ""), ("reject", None)),
                             ((10, ""), ("ignore", None)), ((7, ""), ("ignore", None)),
                             (subprocess.TimeoutExpired("dialog", 1), ("ignore", None))):
            with self.subTest(result=result):
                self.assertEqual(_show("Darwin", "/fake/dialog", False, [result])[1], want)

    def test_a_corner_card_that_cannot_start_falls_back_to_the_alert(self):
        seen, decision, _ = _show(
            "Darwin", "/fake/dialog", False,
            [OSError("no"), (0, "button returned:Approve 24 hours, gave up:false")], DOCS)
        self.assertEqual(seen[1], ALERT_CARD)
        self.assertEqual(decision, ("approve", 24))

    def test_alert(self):
        for result, want in (
                ((0, "button returned:Approve 1 hour, gave up:false"), ("approve", 1)),
                ((0, "button returned:Approve 24 hours, gave up:false"), ("approve", 24)),
                ((0, "button returned:Deny, gave up:false"), ("reject", None)),
                ((0, "button returned:, gave up:true"), ("ignore", None)),  # nobody answered
                ((0, "button returned:Allow 1 hour, gave up:false"), ("ignore", None)),
                ((1, ""), ("ignore", None)),  # the alert failed or was closed
                (subprocess.TimeoutExpired("osascript", 1), ("ignore", None)),
                (OSError("no osascript"), ("ignore", None))):
            with self.subTest(result=result):
                self.assertEqual(_show("Darwin", None, False, [result], DOCS)[1], want)

    def test_zenity(self):
        for result, want in (((0, ""), ("approve", 1)), ((4, ""), ("reject", None)),
                             # the extra button prints its label
                             ((3, "Approve 24 hours\n"), ("approve", 24)),
                             ((1, "Approve 24 hours\n"), ("approve", 24)),
                             ((1, ""), ("ignore", None)),    # GTK opened no window
                             ((3, ""), ("ignore", None)),    # closed: Esc or close button
                             ((5, ""), ("ignore", None)),    # nobody answered
                             ((255, ""), ("ignore", None)),  # zenity failed
                             (subprocess.TimeoutExpired("zenity", 1), ("ignore", None)),
                             (OSError("no zenity"), ("ignore", None))):
            with self.subTest(result=result):
                self.assertEqual(_show("Linux", None, True, [result], DOCS)[1], want)

    def test_zenity_tells_a_closed_window_and_no_window_from_deny(self):
        # zenity exits 1 for Deny, for a closed window and when GTK cannot
        # open a window at all, unless Deny and Esc get codes of their own.
        _, _, kwargs = _show("Linux", None, True, [(0, "")], DOCS)
        self.assertEqual(kwargs[0]["env"]["ZENITY_ESC"], "3")
        self.assertEqual(kwargs[0]["env"]["ZENITY_CANCEL"], "4")
        self.assertEqual(kwargs[0]["env"]["PATH"], os.environ["PATH"])

    def test_a_zenity_with_no_display_posts_nothing(self):
        # The service started before the desktop, or the owner is logged out:
        # zenity exits 1 and nobody saw a card.
        with mock.patch.object(poll, "post_decision") as post, \
             mock.patch.object(dialog.subprocess, "run",
                               return_value=subprocess.CompletedProcess([], 1, "", "")), \
             mock.patch.object(dialog.platform, "system", return_value="Linux"), \
             mock.patch.object(dialog.shutil, "which", return_value="/usr/bin/zenity"), \
             mock.patch("builtins.print"):
            poll._handle_ask("http://x", "u", "s", DOCS, None)
        post.assert_not_called()

    def test_no_card_at_all_is_ignore(self):
        seen, decision, _ = _show("Linux", None, False, [])
        self.assertEqual((seen, decision), ([], ("ignore", None)))


class NotificationTests(unittest.TestCase):
    """On a Mac, one plain notification goes out with each card, since a
    small card in a corner is easy to miss. No buttons: the card is where the
    owner answers."""

    def test_on_a_mac_an_ask_posts_one_notification_naming_who_and_what(self):
        zoe = {"request_id": "req-3", "sender": "zoe_crfj", "sender_name": "Zoe Okafor",
               "scope": "documents/read", "message": "SECRET words"}
        want = [NOTE + ["hop", "Zoe Okafor (zoe_crfj) asks to read your documents"]]
        for name, swift, results in (
                ("corner card", "/fake/dialog", [(0, "")]),
                ("alert", None, [(0, "button returned:Deny, gave up:false")]),
                # the corner card cannot start, so the alert shows: still one
                ("both", "/fake/dialog", [OSError("no"), (0, "")])):
            with self.subTest(name):
                notes = []
                _show("Darwin", swift, False, results, zoe, notes=notes)
                self.assertEqual(notes, want)
                self.assertNotIn("SECRET", json.dumps(notes))

    def test_a_name_with_a_quote_a_backslash_and_a_newline_is_one_argument(self):
        # The name is an argument of the script, never part of its text.
        ask = dict(DOCS, sender_name='Zoe "Z" \\ O\nkafor')
        notes = []
        _show("Darwin", None, False, [(0, "")], ask, notes=notes)
        self.assertEqual(notes, [NOTE + [
            "hop", 'Zoe "Z" \\ O kafor (dana) asks to write to your documents']])

    def test_a_failed_or_stuck_notification_still_shows_the_card(self):
        for notify in ((1, ""), subprocess.TimeoutExpired("osascript", 5),
                       OSError("no osascript")):
            for swift, result, want in (
                    ("/fake/dialog", (2, ""), ("reject", None)),
                    (None, (0, "button returned:Approve 24 hours, gave up:false"),
                     ("approve", 24))):
                with self.subTest(notify=notify, swift=swift):
                    seen, decision, _ = _show("Darwin", swift, False, [result], DOCS,
                                              notify=notify)
                    self.assertEqual((len(seen), decision), (1, want))

    def test_no_notification_off_a_mac(self):
        for system, zenity, results in (("Linux", True, [(0, "")]), ("Linux", False, []),
                                        ("Windows", False, [])):
            with self.subTest(system=system, zenity=zenity):
                notes = []
                _show(system, None, zenity, results, DOCS, notes=notes)
                self.assertEqual(notes, [])


class _Resp(io.BytesIO):
    """urlopen() stand-in: a context manager that can be read once."""

    def __init__(self, body: bytes = b"", status: int = 200):
        super().__init__(body)
        self.status = status

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self.close()
        return False


def _http_error(code: int, body: bytes = b"") -> urllib.error.HTTPError:
    return urllib.error.HTTPError("http://broker/x", code, "error", {}, io.BytesIO(body))


class _Stop(BaseException):
    """Ends the forever poll loop: none of its except arms catch it."""


def _broker(polls, decide):
    """A fake urlopen. Each poll gets the next of `polls`: a dict (JSON, HTTP
    200) or a _Resp. When they run out, the loop is stopped. /decide answers
    `decide`: a dict (JSON, HTTP 200), a (status, bytes) pair, or an
    exception to raise. Records every poll URL and every POST."""
    sent = {"polls": [], "decide": [], "result": []}
    polls = list(polls)

    def urlopen(req, timeout=None):
        if req.data is None:
            sent["polls"].append(req.full_url)
            if not polls:
                raise _Stop()
            nxt = polls.pop(0)
            if isinstance(nxt, BaseException):
                raise nxt
            return nxt if isinstance(nxt, _Resp) else _Resp(json.dumps(nxt).encode("utf-8"))
        body = json.loads(req.data.decode("utf-8"))
        if req.full_url.endswith("/decide"):
            sent["decide"].append((req.full_url, body))
            if isinstance(decide, BaseException):
                raise decide
            if isinstance(decide, tuple):
                return _Resp(decide[1], decide[0])
            return _Resp(json.dumps(decide).encode("utf-8"))
        if req.full_url.endswith("/result"):
            sent["result"].append((req.full_url, body))
            return _Resp()
        raise AssertionError(f"unexpected URL {req.full_url}")

    return urlopen, sent


def _join_cards():
    for t in threading.enumerate():
        if t.name.startswith("hop-ask-"):
            t.join(5)


def _run(polls, answer=("ignore", None), decide=None, execute=None):
    """The REAL poll loop over `polls`, with a fake card that answers
    `answer`, until the polls run out. Returns (sent, shown, ran, printed):
    shown is each (ask, dirs) the card got, ran each payload executed."""
    urlopen, sent = _broker(polls, {"status": "ok"} if decide is None else decide)
    shown, ran, printed = [], [], []

    def card(ask, dirs=None):
        shown.append((ask, dirs))
        return answer

    def run_job(payload):
        ran.append(payload)
        return {"status": "ok", "response_text": "done"}

    with mock.patch.object(dialog, "ask_approval", card), \
         mock.patch.object(poll.urllib.request, "urlopen", urlopen), \
         mock.patch("builtins.print",
                    side_effect=lambda *a, **k: printed.append(" ".join(map(str, a)))):
        try:
            poll.run_poll_loop("http://broker", "ashish", "s", execute or run_job,
                               dirs_for=lambda scope: [f"~/{scope.partition('/')[0]}"])
        except _Stop:
            pass
        _join_cards()
    return sent, shown, ran, printed


DECIDE_URL = "http://broker/api/v1/daemon/requests/req-1/decide"


class AskTests(unittest.TestCase):
    """An ask is a notification: the card, the owner's answer, nothing more."""

    def test_the_poll_asks_for_asks(self):
        sent, _, _, _ = _run([])
        self.assertEqual(sent["polls"], ["http://broker/api/v1/daemon/jobs?wait=50&asks=1"])

    def test_no_ask_is_taken_while_a_card_is_up(self):
        # The server hands each ask out once: one held behind a card goes
        # stale, or is lost on a restart. Jobs still come while a card is up.
        # Those polls are short, so the next ask's card comes within seconds
        # of this one closing: a full park made it 40 seconds late.
        release = threading.Event()

        def card(ask, dirs=None):
            release.wait(5)
            return ("ignore", None)

        urlopen, sent = _broker([{"ask": ASK}, _Resp(b"", 204)], {"status": "ok"})
        with mock.patch.object(dialog, "ask_approval", card), \
             mock.patch.object(poll.urllib.request, "urlopen", urlopen), \
             mock.patch("builtins.print"):
            try:
                poll.run_poll_loop("http://broker", "ashish", "s", lambda p: {})
            except _Stop:
                pass
            release.set()
            _join_cards()
        self.assertEqual([url.partition("?")[2] for url in sent["polls"]],
                         ["wait=50&asks=1", "wait=5&asks=0", "wait=5&asks=0"])

    def test_an_ask_is_never_a_job(self):
        # Even an ask that wrongly carries a request: nothing in it runs.
        wrong = {"ask": ASK, "schema_version": 1, "hop_id": "hop-1",
                 "from": {"username": "dana"},
                 "scope": {"resource_type": "calendar", "action": "read"},
                 "message": "what is on friday"}
        for answer in (("approve", 1), ("reject", None), ("ignore", None)):
            with self.subTest(answer=answer):
                sent, shown, ran, _ = _run([wrong], answer)
                self.assertEqual(shown, [(ASK, ["~/calendar"])])
                self.assertEqual((ran, sent["result"]), ([], []))

    def test_approve_posts_the_decision_with_its_hours_and_nothing_more(self):
        for ttl in (1, 24):
            with self.subTest(ttl=ttl):
                sent, _, ran, _ = _run([{"ask": ASK}], ("approve", ttl))
                self.assertEqual(sent["decide"], [
                    (DECIDE_URL, {"decision": "approve", "ttl_hours": ttl})])
                self.assertEqual((ran, sent["result"]), ([], []))

    def test_deny_posts_reject_and_nothing_more(self):
        sent, _, ran, _ = _run([{"ask": ASK}], ("reject", None))
        self.assertEqual(sent["decide"], [(DECIDE_URL, {"decision": "reject"})])
        self.assertEqual((ran, sent["result"]), ([], []))

    def test_no_answer_posts_nothing(self):
        sent, shown, ran, printed = _run([{"ask": ASK}], ("ignore", None))
        self.assertEqual(len(shown), 1)
        self.assertEqual((sent["decide"], sent["result"], ran), ([], [], []))
        self.assertEqual([line for line in printed if "req-1" in line], [
            "ask req-1: no answer on the card, nothing sent (it still waits on the website)"])

    def test_no_reply_from_the_server_makes_anything_run(self):
        # A reply that says run, an error, or no reply: nothing more happens.
        for decide in ({"status": "ok", "run": True}, {"status": "ok"},
                       _http_error(400, b"request already decided"), _http_error(500),
                       urllib.error.URLError("connection refused"), TimeoutError("timed out"),
                       http.client.BadStatusLine("garbage"), http.client.IncompleteRead(b""),
                       (201, b"")):
            with self.subTest(decide=decide):
                sent, _, ran, _ = _run([{"ask": ASK}], ("approve", 1), decide)
                self.assertEqual(len(sent["decide"]), 1)
                self.assertEqual((ran, sent["result"]), ([], []))

    def test_one_line_says_what_was_sent_and_whether_the_server_took_it(self):
        for answer, decide, want in (
                (("approve", 24), None,
                 'ask req-1: sent {"decision": "approve", "ttl_hours": 24}, the server took it'),
                (("reject", None), None,
                 'ask req-1: sent {"decision": "reject"}, the server took it'),
                (("approve", 1), _http_error(400, b"request already decided"),
                 'ask req-1: sent {"decision": "approve", "ttl_hours": 1}, '
                 'the server did not take it (HTTP 400)'),
                (("reject", None), (201, b""),
                 'ask req-1: sent {"decision": "reject"}, the server did not take it (HTTP 201)'),
                (("reject", None), urllib.error.URLError("connection refused"),
                 'ask req-1: sent {"decision": "reject"}, '
                 'the server did not take it (<urlopen error connection refused>)')):
            with self.subTest(want=want):
                _, _, _, printed = _run([{"ask": ASK}], answer, decide)
                self.assertEqual([line for line in printed if "req-1" in line], [want])

    def test_an_ask_with_no_details_shows_no_card_and_the_loop_goes_on(self):
        for bad in (None, "req-1", ["req-1"]):
            with self.subTest(bad=bad):
                sent, shown, ran, _ = _run([{"ask": bad}, {"ask": ASK}])
                self.assertEqual([ask for ask, _ in shown], [ASK])
                self.assertEqual((ran, sent["result"], sent["decide"]), ([], [], []))

    def test_a_copy_of_an_ask_whose_card_is_up_gets_no_second_card(self):
        shown = []
        release = threading.Event()

        def slow_card(ask, dirs=None):
            shown.append(ask["request_id"])
            release.wait(5)
            return ("approve", 1)

        with mock.patch.object(dialog, "ask_approval", side_effect=slow_card), \
             mock.patch.object(poll, "post_decision") as decide, \
             mock.patch("builtins.print"):
            poll._spawn_ask_card("http://x", "u", "s", ASK, None)
            for _ in range(500):  # wait for the first card to be up
                if shown:
                    break
                time.sleep(0.01)
            poll._spawn_ask_card("http://x", "u", "s", dict(ASK), None)
            release.set()
            _join_cards()
        self.assertEqual(shown, ["req-1"])  # one card, the copy dropped
        decide.assert_called_once_with("http://x", "u", "s", "req-1", "approve", 1)

    def test_cards_for_two_asks_show_one_at_a_time(self):
        shown, up, most = [], [0], [0]
        count = threading.Lock()

        def card(ask, dirs=None):
            with count:
                up[0] += 1
                most[0] = max(most[0], up[0])
            shown.append(ask["request_id"])
            time.sleep(0.05)
            with count:
                up[0] -= 1
            return ("ignore", None)

        with mock.patch.object(dialog, "ask_approval", side_effect=card), \
             mock.patch("builtins.print"):
            poll._spawn_ask_card("http://x", "u", "s", ASK, None)
            poll._spawn_ask_card("http://x", "u", "s", DOCS, None)
            _join_cards()
        self.assertEqual(sorted(shown), ["req-1", "req-2"])
        self.assertEqual(most[0], 1)


class _Engine:
    """server.DISPATCHER without an engine: records each hop it would run."""

    def __init__(self):
        self.ran = []

    def execute(self, ctx):
        self.ran.append(ctx.hop_id)
        return HopResult("ok", "ran")


class JobTests(unittest.TestCase):
    def test_empty_polls_then_a_plain_job_runs_once_and_posts_one_result(self):
        job = {"schema_version": 1, "hop_id": "hop-9", "from": {"username": "dana"},
               "scope": {"resource_type": "calendar", "action": "read"},
               "message": "when am i free"}
        sent, shown, ran, _ = _run([_Resp(b"", 204), _Resp(b"", 204), job])
        self.assertEqual(len(sent["polls"]), 4)
        self.assertEqual((ran, shown, sent["decide"]), ([job], [], []))
        self.assertEqual(sent["result"], [("http://broker/api/v1/daemon/jobs/hop-9/result",
                                           {"status": "ok", "response_text": "done",
                                            "artifact_count": 0})])

    def test_a_held_card_job_never_runs_and_shows_no_card(self):
        # A job with an approval block and schema_version 2 is no ask: no
        # card, and the schema gate refuses to run it.
        job = {"schema_version": 2, "hop_id": "hop-1", "from": {"username": "dana"},
               "scope": {"resource_type": "calendar", "action": "read"},
               "message": "what is on friday",
               "approval": {"request_id": "req-1", "scope": "calendar/read", "sender": "dana"}}
        engine = _Engine()
        with mock.patch.object(server, "DISPATCHER", engine, create=True):
            sent, shown, _, _ = _run([job], ("approve", 1), execute=server.execute_hop_payload)
        self.assertEqual((engine.ran, shown, sent["decide"]), ([], [], []))
        self.assertEqual([body["status"] for _, body in sent["result"]], ["error"])

    def test_a_dropped_connection_on_a_result_is_one_line_not_a_crash(self):
        for exc in (urllib.error.URLError("connection reset"),
                    http.client.IncompleteRead(b"", 10), http.client.BadStatusLine("x")):
            def urlopen(req, timeout=None, exc=exc):
                raise exc

            printed = []
            with self.subTest(exc=exc), \
                 mock.patch.object(poll.urllib.request, "urlopen", urlopen), \
                 mock.patch("builtins.print",
                            side_effect=lambda *a, **k: printed.append(" ".join(map(str, a)))):
                poll.post_result("http://broker", "ashish", "s", "hop-1",
                                 {"status": "ok", "response_text": "done"})
                self.assertEqual(len(printed), 1)

    def test_a_bad_reply_is_one_line_and_the_loop_goes_on(self):
        # A proxy's page, a cut-off body, or JSON that is not an object.
        class _Cut(_Resp):
            def read(self, *a):
                raise http.client.IncompleteRead(b'{"ask":', 40)

        job = {"schema_version": 1, "hop_id": "hop-9", "from": {"username": "dana"},
               "scope": {"resource_type": "calendar", "action": "read"}, "message": "hi"}
        for bad in (_Resp(b"<html>Log in to the Wi-Fi</html>"), _Resp(b""), _Resp(b"null"),
                    _Resp(b"[]"), _Resp(b'"hi"'), _Resp(b"\xff\xfe"), _Cut(),
                    http.client.BadStatusLine("HTTP/1.1 2x0")):
            with self.subTest(bad=bad), mock.patch.object(poll.time, "sleep"):
                sent, _, ran, printed = _run([bad, job])
                self.assertEqual(ran, [job])  # the loop lived to run the next job
                self.assertEqual(len([line for line in printed
                                      if line.startswith("poll failed")]), 1)


if __name__ == "__main__":
    unittest.main()
