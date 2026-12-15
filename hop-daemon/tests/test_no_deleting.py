"""No deleting in Version 1: write is create and change (for reminders,
create and add to).

Calendar delete is refused in code: the tool is never allowed and is passed
as disallowed. For the file stores the refusal is the prompt's words. No
engine runs: run_claude is replaced by a fake that records its arguments."""

from __future__ import annotations

import tempfile
import unittest
from unittest import mock

from daemon.config import load_config
from daemon.context import HopContext
from daemon.engine import ClaudeRun
from daemon.handlers import calendar, files

CTX = HopContext(hop_id="hop-1", resource_type="", action="",
                 message="delete my dentist reminder", sender_user_id="u1",
                 sender_username="dana", sender_nickname=None, grant_expires_at=None)


def _calls(handler, module):
    seen = []

    def fake_run_claude(prompt, allowed_tools, **kw):
        seen.append({"prompt": prompt, "allowed": allowed_tools, **kw})
        return ClaudeRun(text="ok")

    with mock.patch.object(module, "run_claude", fake_run_claude):
        handler.execute(CTX)
    return seen


class CalendarDeleteIsRefusedInCode(unittest.TestCase):
    def test_delete_event_is_never_allowed_and_always_disallowed_on_write(self):
        cfg = load_config(["--no-register"])
        delete = calendar._MCP + "delete_event"
        for action in ("read", "write"):
            with self.subTest(action=action):
                (call,) = _calls(calendar.CalendarHandler(action, cfg), calendar)
                self.assertNotIn(delete, call["allowed"])
        (call,) = _calls(calendar.CalendarHandler("write", cfg), calendar)
        self.assertIn(delete, call["disallowed_tools"])


class FilePromptSaysNoDeleting(unittest.TestCase):
    def test_both_write_sentences_say_what_write_allows_and_never_removing(self):
        with tempfile.TemporaryDirectory() as tmp:
            cfg = load_config(["--no-register", "--data-dir", tmp])
            prompts = {h.resource_type: _calls(h, files)[0]["prompt"]
                       for h in files.file_handlers(cfg) if h.action == "write"}
        # 02-onboarding.md: reminders are only added or added to.
        for scope, noun, verbs in (("reminder", "reminders", "create or add to"),
                                   ("documents", "documents", "create or change"),
                                   ("notes", "notes", "create or change")):
            with self.subTest(scope=scope):
                prompt = prompts[scope]
                self.assertEqual(prompt.count(verbs), 2)
                self.assertEqual(prompt.count(f"never remove existing {noun} content or files"), 2)


if __name__ == "__main__":
    unittest.main()
