"""`hop init` run again: the old config and its secret stay on disk until the
new registration has worked.

The whole wizard runs with scripted answers. Sign-in, registering and serving
are faked, the config lives in a temp folder, and nothing starts: no
`claude`, no background service, no network."""

from __future__ import annotations

import os
import tempfile
import unittest
from unittest import mock

from daemon import cli, onboard

OLD = {"engine": "claude-code", "agent_url": "", "agent_secret": "", "username": "dana",
       "server_url": "https://hop.example", "transport": "pull", "scopes": ["notes/read"],
       "data_dir": "/tmp/hop-data", "dirs": {}, "model": "m", "secret": "OLD-SECRET"}


def _answers(prompt: str = "") -> str:
    """Enter on every question (its default), except these."""
    if "username" in prompt:
        return "dana"
    if "broker URL" in prompt:
        return "https://hop.example"
    if "background" in prompt:
        return "n"
    return ""


class ReinitTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        for patch in (
                mock.patch.object(onboard, "HOP_HOME", tmp.name),
                mock.patch.object(onboard, "CONFIG_PATH", os.path.join(tmp.name, "config.json")),
                mock.patch.dict(os.environ),
                mock.patch("builtins.input", _answers),
                mock.patch("builtins.print"),
                # `claude mcp list`, the service, and a serve: none may happen.
                mock.patch.object(onboard, "detect_connectors", return_value=[]),
                mock.patch("subprocess.run", side_effect=AssertionError("a program started")),
                mock.patch("urllib.request.urlopen", side_effect=AssertionError("a call left")),
                mock.patch("daemon.service.install",
                           side_effect=AssertionError("installed the service"))):
            patch.start()
            self.addCleanup(patch.stop)
        os.environ.pop("HOP_TRANSPORT", None)
        self.served = []
        patch = mock.patch.object(cli, "_serve", side_effect=lambda cfg: self.served.append(
            onboard.load_saved_config()) or 0)
        patch.start()
        self.addCleanup(patch.stop)
        onboard.save_config(dict(OLD))

    def test_a_failed_sign_in_keeps_the_old_config_and_its_secret(self):
        for failure in (SystemExit("sign-in failed — nothing was written."),
                        SystemExit("aborted — nothing was written."),
                        SystemExit("sign-in failed: cannot reach hop server")):
            with self.subTest(failure=failure), \
                 mock.patch.object(cli, "_device_token", side_effect=failure):
                with self.assertRaises(SystemExit):
                    cli.cmd_init(["--no-sender"])
                self.assertEqual(onboard.load_saved_config(), OLD)

    def test_a_failed_registration_keeps_the_old_config(self):
        with mock.patch.object(cli, "_device_token", return_value="jwt"), \
             mock.patch("daemon.register.register_daemon",
                        side_effect=RuntimeError("daemon registration failed: HTTP 500")):
            with self.assertRaises(SystemExit):
                cli.cmd_init(["--no-sender"])
        self.assertEqual(onboard.load_saved_config(), OLD)

    def test_a_new_registration_saves_the_new_answers_and_secret(self):
        with mock.patch.object(cli, "_device_token", return_value="jwt"), \
             mock.patch("daemon.register.register_daemon", return_value="NEW-SECRET"):
            cli.cmd_init(["--no-sender"])
        saved = onboard.load_saved_config()
        self.assertEqual(saved["secret"], "NEW-SECRET")
        self.assertEqual(saved["scopes"], ["calendar/read", "documents/read", "notes/read"])
        self.assertEqual(self.served, [saved])

    def test_push_saves_the_answers_before_it_serves(self):
        os.environ["HOP_TRANSPORT"] = "push"
        with mock.patch.object(cli, "_device_token",
                               side_effect=AssertionError("push signs in at serve")):
            cli.cmd_init(["--no-sender"])
        (saved,) = self.served
        self.assertEqual(saved["transport"], "push")
        self.assertNotIn("secret", saved)

    def test_no_to_save_writes_nothing(self):
        with mock.patch("builtins.input",
                        lambda p="": "n" if "save this" in p else _answers(p)):
            self.assertEqual(cli.cmd_init(["--no-sender"]), 0)
        self.assertEqual(onboard.load_saved_config(), OLD)


if __name__ == "__main__":
    unittest.main()
