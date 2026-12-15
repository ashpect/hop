"""The engine's command line, and how it reads the CLI's stream.

No engine runs: subprocess.run is replaced by a fake that records the
command line and answers with a finished run."""

from __future__ import annotations

import json
import subprocess
import tempfile
import unittest
from unittest import mock

from daemon import engine
from daemon.config import load_config
from daemon.context import HopContext
from daemon.handlers import calendar, files
from daemon.handlers._common import to_result

_FILE_TOOLS = {"Read", "Glob", "Grep", "Write", "Edit"}


def _argv(handler) -> list[str]:
    """The command line the handler's run would start."""
    seen = []

    def fake_run(argv, **kw):
        seen.append(argv)
        return subprocess.CompletedProcess(
            argv, 0, stdout=json.dumps({"type": "result", "result": "done"}), stderr="")

    ctx = HopContext(hop_id="hop-1", resource_type=handler.resource_type,
                     action=handler.action, message="delete the 3pm today",
                     sender_user_id="u1", sender_username="dana",
                     sender_nickname=None, grant_expires_at=None)
    with mock.patch.object(engine.subprocess, "run", fake_run):
        handler.execute(ctx)
    (argv,) = seen
    return argv


def _flag(argv: list[str], name: str) -> list[str]:
    return argv[argv.index(name) + 1].split(",")


class DenyListTests(unittest.TestCase):
    """The owner's own Claude Code settings load into every run, and their
    allow rules add to the scope's. A deny beats an allow from any source, so
    every run denies the tools its scope does not need."""

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        cfg = load_config(["--no-register", "--data-dir", tmp.name])
        self.handlers = {(h.resource_type, h.action): h for h in
                         (*files.file_handlers(cfg), *calendar.calendar_handlers(cfg))}

    def test_every_run_denies_what_no_hop_run_needs(self):
        for scope, handler in self.handlers.items():
            with self.subTest(scope=scope):
                denied = _flag(_argv(handler), "--disallowedTools")
                for tool in ("Bash", "WebFetch", "WebSearch", "Agent", "Skill",
                             "NotebookEdit", "mcp__hop", "ArtifactData", "DesignSync"):
                    self.assertIn(tool, denied)
                # What loads the calendar's tools stays.
                self.assertNotIn("ToolSearch", denied)

    def test_a_run_keeps_only_the_file_tools_its_scope_names(self):
        for scope, keep in ((("documents", "read"), {"Read", "Glob", "Grep"}),
                            (("contacts", "read"), {"Read", "Glob", "Grep"}),
                            (("notes", "write"), _FILE_TOOLS),
                            (("calendar", "read"), set()),
                            (("calendar", "write"), set())):
            with self.subTest(scope=scope):
                argv = _argv(self.handlers[scope])
                denied = set(_flag(argv, "--disallowedTools"))
                self.assertEqual(_FILE_TOOLS - denied, keep)
                allowed = {t.partition("(")[0] for t in _flag(argv, "--allowedTools")}
                self.assertFalse(allowed & denied)  # nothing allowed is also denied

    def test_a_calendar_read_denies_every_tool_that_changes_the_calendar(self):
        denied = _flag(_argv(self.handlers[("calendar", "read")]), "--disallowedTools")
        for tool in ("create_event", "update_event", "respond_to_event", "delete_event"):
            self.assertIn(calendar._MCP + tool, denied)

    def test_a_calendar_write_still_denies_delete(self):
        denied = _flag(_argv(self.handlers[("calendar", "write")]), "--disallowedTools")
        self.assertIn(calendar._MCP + "delete_event", denied)
        self.assertNotIn(calendar._MCP + "create_event", denied)


def _stream(*events) -> str:
    return "\n".join(json.dumps(e) for e in events)


def _tool(name):
    return {"type": "assistant", "message": {"content": [{"type": "tool_use", "name": name}]}}


def _result_of_tool(content, is_error=False):
    return {"type": "user", "message": {"content": [
        {"type": "tool_result", "is_error": is_error, "content": content}]}}


class StreamTests(unittest.TestCase):
    def test_an_answer_that_mentions_approval_is_an_answer(self):
        # Words like these are common in policies and calendars: they are
        # what a file says, not a refused tool.
        for text in ("Any spend over 500 requires approval from finance.",
                     "3pm is blocked by Focus time.", "Smoking is not allowed in the flat."):
            with self.subTest(text=text):
                run = engine._parse_stream(_stream(
                    _tool("Read"), _result_of_tool("the policy"),
                    {"type": "result", "result": text}))
                self.assertFalse(run.blocked)
                self.assertEqual((to_result(run).status, to_result(run).response_text),
                                 ("ok", text))

    def test_a_refused_tool_is_still_blocked(self):
        run = engine._parse_stream(_stream(
            _tool("Bash"),
            _result_of_tool("Claude requested permissions to use Bash, but you "
                            "haven't granted it yet.", is_error=True),
            {"type": "result", "result": "I could not run that."}))
        self.assertTrue(run.blocked)
        self.assertEqual(run.blocked_tools, ["Bash"])
        self.assertTrue(to_result(run).response_text.startswith("[CALL BLOCKED]"))


if __name__ == "__main__":
    unittest.main()
