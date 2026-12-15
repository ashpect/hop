"""Which scopes a saved `hop init` config turns on, from the config to the
answer a request gets.

A config with no `scopes` turns on every scope the daemon can run. A saved
empty list turns on none: the owner picked nothing, so nothing is shared. The
path is the one `hop run` takes: config_to_argv, load_config, Dispatcher. No
engine starts and no call leaves this computer: the engine's two ways out are
replaced, and a call to either fails the test."""

from __future__ import annotations

import io
import os
import tempfile
import unittest
from contextlib import redirect_stdout
from unittest import mock

from daemon import onboard, server
from daemon.cli import config_to_argv
from daemon.config import load_config
from daemon.dispatch import Dispatcher

# Every scope the daemon can run, in the order Dispatcher.scopes() gives.
ALL_SCOPES = [
    "calendar/read", "calendar/write", "contacts/read",
    "documents/read", "documents/write", "notes/read", "notes/write",
    "reminder/read", "reminder/write",
]


class SavedScopesTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.data_dir = tmp.name
        # The shell that runs the tests must not answer for the config.
        env = mock.patch.dict(os.environ)
        env.start()
        self.addCleanup(env.stop)
        os.environ.pop("HOP_ENABLED_SCOPES", None)
        # `claude -p` and the webhook call: neither may happen in a test.
        self.claude = self._forbid("subprocess.run")
        self.webhook = self._forbid("urllib.request.urlopen")

    def _forbid(self, target):
        patch = mock.patch(target, side_effect=AssertionError("nothing may run"))
        self.addCleanup(patch.stop)
        return patch.start()

    def _dispatcher(self, engine="claude-code", **saved):
        """The dispatcher `hop run` builds from a saved config."""
        cfg = {"username": "ashish", "server_url": "https://hop.example",
               "secret": "s", "engine": engine, "data_dir": self.data_dir, **saved}
        return Dispatcher(load_config(config_to_argv(cfg)))

    def _ask(self, dispatcher, scope):
        """Hand the daemon one request for `scope`, as the server does."""
        rtype, action = scope.split("/")
        with mock.patch.object(server, "DISPATCHER", dispatcher, create=True), \
             mock.patch("builtins.print"):
            return server.execute_hop_payload({
                "schema_version": 1, "hop_id": "hop-1",
                "from": {"user_id": "u1", "username": "dana"},
                "scope": {"resource_type": rtype, "action": action},
                "message": "what is on friday"})

    def assertNotHandled(self, reply):
        self.assertEqual(reply["status"], "error")
        self.assertTrue(reply["response_text"].startswith("scope not handled"),
                        reply["response_text"])

    def test_a_config_with_no_scopes_turns_every_scope_on(self):
        for engine in ("claude-code", "webhook"):
            with self.subTest(engine=engine):
                self.assertEqual(self._dispatcher(engine).scopes(), ALL_SCOPES)
        # A hand-written `"scopes": null` is no setting too.
        self.assertEqual(self._dispatcher(scopes=None).scopes(), ALL_SCOPES)

    def test_a_saved_empty_list_turns_no_scope_on_and_no_request_runs(self):
        for engine in ("claude-code", "webhook"):
            with self.subTest(engine=engine):
                dispatcher = self._dispatcher(engine, scopes=[])
                self.assertEqual(dispatcher.scopes(), [])
                for scope in ALL_SCOPES:
                    self.assertNotHandled(self._ask(dispatcher, scope))
        self.claude.assert_not_called()
        self.webhook.assert_not_called()

    def test_a_list_with_one_scope_turns_only_that_one_on(self):
        dispatcher = self._dispatcher(scopes=["notes/read"])
        self.assertEqual(dispatcher.scopes(), ["notes/read"])
        self.assertNotHandled(self._ask(dispatcher, "notes/write"))
        self.claude.assert_not_called()

    def test_an_empty_env_value_turns_no_scope_on(self):
        # `python3 -m daemon` reads the environment when --scopes is not given.
        os.environ["HOP_ENABLED_SCOPES"] = ""
        cfg = load_config(["--no-register", "--data-dir", self.data_dir])
        self.assertEqual(Dispatcher(cfg).scopes(), [])


class ReviewTests(unittest.TestCase):
    def _review(self, scopes):
        out = io.StringIO()
        with redirect_stdout(out):
            onboard.summarize({
                "engine": "claude-code", "username": "ashish",
                "server_url": "https://hop.example", "scopes": scopes,
                "data_dir": "/tmp/hop-data", "dirs": {}, "model": "m"})
        return out.getvalue()

    def test_the_review_says_nothing_is_shared_only_when_no_scope_is_picked(self):
        self.assertIn("nothing is shared", self._review([]))
        self.assertNotIn("nothing is shared", self._review(["notes/read"]))


if __name__ == "__main__":
    unittest.main()
