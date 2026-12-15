"""Sender wiring: one key, every installed agent CLI, nothing silent.

`hop init` connects the RECEIVER (this daemon) and the SENDER halves in one
pass — these cover the sender half: the exact CLI invocations, the Codex
env-var indirection (its MCP config takes a variable NAME, not the token),
and the rule that a missing CLI is reported rather than skipped in silence."""

from __future__ import annotations

import json
import os
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, str(__import__("pathlib").Path(__file__).resolve().parent.parent))

from daemon import cli  # noqa: E402


class AddArgs(unittest.TestCase):
    def test_claude_args(self):
        args = cli._sender_add_args("claude", "https://hop.example", "hop_abc")
        self.assertEqual(args[:3], ["claude", "mcp", "add"])
        self.assertIn("--scope", args)
        self.assertIn("user", args)  # global, not per-project
        self.assertIn("https://hop.example/mcp", args)
        self.assertIn("Authorization: Bearer hop_abc", args)

    def test_codex_args_pass_env_var_name_not_the_key(self):
        args = cli._codex_add_args("codex", "https://hop.example")
        self.assertEqual(args[:3], ["codex", "mcp", "add"])
        self.assertIn("hop", args)
        self.assertIn("--url", args)
        self.assertIn("https://hop.example/mcp", args)
        self.assertIn("--bearer-token-env-var", args)
        self.assertIn(cli.SENDER_ENV_VAR, args)
        # The secret must never reach codex's config file.
        self.assertFalse(any(a.startswith("hop_") for a in args))


class SenderEnvFile(unittest.TestCase):
    """The key lands 0600 in ~/.hop; the profile only SOURCES it."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.home = self.tmp.name
        self.env_file = os.path.join(self.home, "sender.env")
        self.profile = os.path.join(self.home, ".zshrc")
        self.p_home = mock.patch.object(cli.onboard, "HOP_HOME", self.home)
        self.p_file = mock.patch.object(cli, "SENDER_ENV_FILE", self.env_file)
        self.p_prof = mock.patch.object(cli, "_shell_profile", lambda: self.profile)
        for p in (self.p_home, self.p_file, self.p_prof):
            p.start()
            self.addCleanup(p.stop)

    def test_writes_key_0600_and_sources_from_profile(self):
        out = cli._write_sender_env("hop_secret")
        self.assertEqual(out, self.profile)
        with open(self.env_file) as f:
            self.assertIn('export HOP_API_KEY="hop_secret"', f.read())
        self.assertEqual(os.stat(self.env_file).st_mode & 0o777, 0o600)
        with open(self.profile) as f:
            body = f.read()
        self.assertIn(self.env_file, body)
        self.assertIn(cli._PROFILE_BEGIN, body)
        # The secret itself must NOT be in the (world-readable) profile.
        self.assertNotIn("hop_secret", body)

    def test_rewrite_is_idempotent(self):
        with open(self.profile, "w") as f:
            f.write("# my stuff\nexport EDITOR=vim\n")
        cli._write_sender_env("hop_one")
        cli._write_sender_env("hop_two")
        with open(self.profile) as f:
            body = f.read()
        self.assertEqual(body.count(cli._PROFILE_BEGIN), 1)
        self.assertEqual(body.count(cli._PROFILE_END), 1)
        self.assertIn("export EDITOR=vim", body)  # user content preserved
        with open(self.env_file) as f:
            self.assertIn("hop_two", f.read())  # newest key wins

    def test_unknown_shell_still_writes_the_key(self):
        with mock.patch.object(cli, "_shell_profile", lambda: None):
            self.assertIsNone(cli._write_sender_env("hop_three"))
        with open(self.env_file) as f:
            self.assertIn("hop_three", f.read())


class MintKey(unittest.TestCase):
    """The key goes into a file the shell sources, so only the server's own
    format is taken: anything else could run as code in every new shell."""

    def _mint(self, key):
        resp = mock.MagicMock()
        resp.__enter__.return_value.read.return_value = json.dumps({"key": key}).encode()
        with mock.patch.object(cli.urllib.request, "urlopen", return_value=resp):
            return cli._mint_sender_key("https://hop.example", "jwt")

    def test_a_key_in_the_servers_format_is_taken(self):
        key = "hop_" + "0123456789abcdef" * 4
        self.assertEqual(self._mint(key), key)

    def test_anything_else_is_refused(self):
        for key in ('hop_x"; touch "/tmp/INJECTED"; echo "', 'hop_$(touch "/tmp/INJECTED")',
                    "", None, 42, "hop_" + "A" * 64, "hop_" + "0" * 63,
                    "hop_" + "0" * 64 + "\n"):
            with self.subTest(key=key), self.assertRaises(RuntimeError):
                self._mint(key)


class WireSenders(unittest.TestCase):
    CFG = {"server_url": "https://hop.example"}

    def _run(self, present: dict[str, str], wired: list, mint="hop_key", mint_err=None):
        """present: binary name → resolved path (absent names return None)."""
        calls = []

        def fake_wire(label):
            def wire(path, server, key):
                calls.append((label, path, server, key))
                return (True, "ok")
            return wire

        clients = (
            ("Claude Code", "HOP_CLAUDE_BIN", "claude", fake_wire("claude")),
            ("Codex", "HOP_CODEX_BIN", "codex", fake_wire("codex")),
        )
        printed = []
        with mock.patch.object(cli, "_SENDER_CLIENTS", clients), \
             mock.patch("shutil.which", side_effect=lambda b: present.get(b)), \
             mock.patch.object(cli, "_mint_sender_key",
                               side_effect=(mint_err or (lambda s, t: mint))), \
             mock.patch("builtins.print", side_effect=lambda *a, **k: printed.append(" ".join(map(str, a)))), \
             mock.patch.object(cli.onboard, "warn", side_effect=lambda m: printed.append("WARN " + m)), \
             mock.patch.object(cli.onboard, "ok", side_effect=lambda m: printed.append("OK " + m)), \
             mock.patch.object(cli.onboard, "info", side_effect=lambda m: printed.append("INFO " + m)):
            cli._wire_senders(self.CFG, "jwt-token")
        wired.extend(calls)
        return "\n".join(printed)

    def test_wires_every_installed_client_with_one_key(self):
        calls = []
        out = self._run({"claude": "/bin/claude", "codex": "/bin/codex"}, calls)
        self.assertEqual([c[0] for c in calls], ["claude", "codex"])
        self.assertEqual({c[3] for c in calls}, {"hop_key"})  # ONE key, shared
        self.assertIn("OK Claude Code connected", out)
        self.assertIn("OK Codex connected", out)

    def test_wires_only_what_is_installed(self):
        calls = []
        self._run({"codex": "/bin/codex"}, calls)
        self.assertEqual([c[0] for c in calls], ["codex"])

    def test_no_client_is_LOUD_not_silent(self):
        # The bug this replaces: a missing `claude` returned silently, so the
        # whole sender half vanished with no output at all.
        calls = []
        out = self._run({}, calls)
        self.assertEqual(calls, [])
        self.assertIn("WARN", out)
        self.assertIn("nothing can SEND yet", out)
        self.assertIn("claude mcp add", out)   # manual fallbacks printed
        self.assertIn("codex  mcp add", out)

    def test_mint_failure_is_reported(self):
        calls = []

        def boom(server, token):
            raise RuntimeError("401 unauthorized")

        out = self._run({"claude": "/bin/claude"}, calls, mint_err=boom)
        self.assertEqual(calls, [])
        self.assertIn("couldn't mint a sender key", out)
        self.assertIn("401 unauthorized", out)

    def test_one_client_failing_does_not_stop_the_other(self):
        def good(path, server, key):
            return True, "fine"

        def bad(path, server, key):
            raise OSError("exec format error")

        clients = (
            ("Claude Code", "HOP_CLAUDE_BIN", "claude", bad),
            ("Codex", "HOP_CODEX_BIN", "codex", good),
        )
        printed = []
        with mock.patch.object(cli, "_SENDER_CLIENTS", clients), \
             mock.patch("shutil.which", side_effect=lambda b: "/bin/" + b), \
             mock.patch.object(cli, "_mint_sender_key", lambda s, t: "hop_k"), \
             mock.patch("builtins.print"), \
             mock.patch.object(cli.onboard, "warn", side_effect=lambda m: printed.append("WARN " + m)), \
             mock.patch.object(cli.onboard, "ok", side_effect=lambda m: printed.append("OK " + m)), \
             mock.patch.object(cli.onboard, "info"):
            cli._wire_senders(self.CFG, "jwt")
        joined = "\n".join(printed)
        self.assertIn("WARN Claude Code: wiring failed", joined)
        self.assertIn("OK Codex connected", joined)


if __name__ == "__main__":
    unittest.main()
