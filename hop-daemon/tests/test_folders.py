"""Per-scope folder sharing: the guardrails, the config merge, and the tool
allowlist that turns a folder list into an enforced boundary.

The allowlist assertions are the load-bearing ones — they are what stops a
`notes` request from reading the documents folder. Run from hop-daemon/:

    python3 -m unittest discover -s tests
"""
from __future__ import annotations

import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from daemon import folders  # noqa: E402
from daemon.config import load_config  # noqa: E402
from daemon.handlers.files import file_handlers  # noqa: E402


class TestValidate(unittest.TestCase):
    def test_home_itself_is_refused(self):
        _, error, _ = folders.validate("~")
        self.assertIsNotNone(error)
        self.assertIn("home directory", error)

    def test_root_is_refused(self):
        _, error, _ = folders.validate("/")
        self.assertIsNotNone(error)

    def test_credential_dirs_are_refused(self):
        for path in ("~/.ssh", "~/.aws", "~/.hop", "~/.ssh/keys"):
            with self.subTest(path=path):
                _, error, _ = folders.validate(path)
                self.assertIsNotNone(error, f"{path} should be refused")

    def test_system_dirs_are_refused(self):
        _, error, _ = folders.validate("/etc")
        self.assertIsNotNone(error)

    def test_missing_path_is_refused(self):
        _, error, _ = folders.validate("/tmp/definitely-not-here-9f3a")
        self.assertIn("no such folder", error)

    def test_file_is_not_a_folder(self):
        with tempfile.NamedTemporaryFile(dir="/tmp") as f:
            _, error, _ = folders.validate(f.name)
            self.assertIn("not a folder", error)

    def test_ordinary_folder_is_accepted(self):
        with tempfile.TemporaryDirectory(dir="/tmp") as d:
            resolved, error, warning = folders.validate(d)
            self.assertIsNone(error)
            self.assertIsNone(warning)
            self.assertEqual(resolved, os.path.realpath(d))

    def test_traversal_cannot_escape_the_denylist(self):
        # ~/Documents/../.. is $HOME's parent -> resolves out of the shorthand
        # check, so the resolved form is what must be judged.
        _, error, _ = folders.validate("~/Documents/..")
        self.assertIsNotNone(error, "resolved path is $HOME and must be refused")

    def test_home_every_folder_above_it_and_its_secret_folders_are_refused(self):
        # A scratch home: sharing a folder above it would share ~/.ssh and
        # ~/.hop with it. A Mac's disk ignores case, so ~/.SSH is ~/.ssh there.
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            home = os.path.join(tmp, "a", "home")
            for sub in (".ssh", ".hop/data", "Documents"):
                os.makedirs(os.path.join(home, sub))
            with mock.patch.dict(os.environ, {"HOME": home}):
                for path in ("~", "~/..", "~/../..", "~/Documents/../..", "/",
                             "~/.ssh", "~/.hop", "~/.hop/data", "~/.SSH", "~/../HOME"):
                    with self.subTest(path=path):
                        self.assertIsNotNone(folders.validate(path)[1])
                self.assertEqual(folders.validate("~/Documents")[1:],
                                 (None, None))

    def test_a_secret_folder_that_is_a_link_is_refused_and_so_is_what_holds_it(self):
        # A dotfile manager or a sync tool often makes ~/.ssh a link.
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            home = os.path.join(tmp, "home")
            for sub in ("dotfiles/ssh", "sync/hop", "Documents"):
                os.makedirs(os.path.join(home, sub))
            os.symlink(os.path.join(home, "dotfiles", "ssh"), os.path.join(home, ".ssh"))
            os.symlink(os.path.join(home, "sync", "hop"), os.path.join(home, ".hop"))
            with mock.patch.dict(os.environ, {"HOME": home}):
                for path in ("~/.ssh", "~/.ssh/", "~/dotfiles", "~/dotfiles/ssh",
                             "~/.hop", "~/sync"):
                    with self.subTest(path=path):
                        self.assertIsNotNone(folders.validate(path)[1])
                self.assertEqual(folders.validate("~/Documents")[1:],
                                 (None, None))

    def test_git_checkout_warns(self):
        with tempfile.TemporaryDirectory(dir="/tmp") as d:
            os.makedirs(os.path.join(d, ".git"))
            _, error, warning = folders.validate(d)
            self.assertIsNone(error)
            self.assertIn("git repo", warning)


class TestScopeDirsConfig(unittest.TestCase):
    def _cfg(self, *extra):
        return load_config(["--no-register", "--data-dir", "/tmp/dd", *extra])

    def test_repeated_dir_flags_accumulate(self):
        cfg = self._cfg("--dir", "documents=/tmp/a", "--dir", "documents=/tmp/b")
        self.assertEqual(cfg.dirs_for("documents"), ["/tmp/a", "/tmp/b"])

    def test_named_folders_replace_the_default(self):
        cfg = self._cfg("--dir", "documents=/tmp/a")
        self.assertNotIn("/tmp/dd/docs", cfg.dirs_for("documents"))

    def test_untouched_scopes_keep_the_data_dir_default(self):
        cfg = self._cfg("--dir", "documents=/tmp/a")
        self.assertEqual(cfg.dirs_for("notes"), ["/tmp/dd/notes"])

    def test_no_dirs_at_all_is_the_old_layout(self):
        cfg = self._cfg()
        self.assertEqual(cfg.dirs_for("documents"), ["/tmp/dd/docs"])
        self.assertEqual(cfg.dirs_for("contacts"), ["/tmp/dd/contacts"])

    def test_docs_dir_is_an_alias(self):
        cfg = self._cfg("--docs-dir", "/tmp/legacy")
        self.assertEqual(cfg.dirs_for("documents"), ["/tmp/legacy"])

    def test_unknown_scope_is_rejected(self):
        with self.assertRaises(SystemExit):
            self._cfg("--dir", "calendar=/tmp/a")

    def test_malformed_dir_is_rejected(self):
        with self.assertRaises(SystemExit):
            self._cfg("--dir", "documents")

    def test_env_json_is_honoured(self):
        os.environ["HOP_SCOPE_DIRS"] = '{"notes": ["/tmp/env-notes"]}'
        try:
            self.assertEqual(self._cfg().dirs_for("notes"), ["/tmp/env-notes"])
        finally:
            del os.environ["HOP_SCOPE_DIRS"]


class TestAllowlistBoundary(unittest.TestCase):
    """One rule per shared folder, and never another scope's folder."""

    def _handlers(self):
        cfg = load_config([
            "--no-register", "--data-dir", "/tmp/dd",
            "--dir", "documents=/tmp/docs-a", "--dir", "documents=/tmp/docs-b",
        ])
        return {(h.resource_type, h.action): h for h in file_handlers(cfg)}

    def test_read_scope_gets_read_only_per_folder(self):
        tools = self._handlers()[("documents", "read")]._allowed_tools()
        self.assertEqual(tools, ["Read(//tmp/docs-a/**)", "Read(//tmp/docs-b/**)"])

    def test_write_scope_adds_write_and_edit(self):
        tools = self._handlers()[("documents", "write")]._allowed_tools()
        self.assertIn("Write(//tmp/docs-a/**)", tools)
        self.assertIn("Edit(//tmp/docs-b/**)", tools)

    def test_other_scope_cannot_reach_the_documents_folders(self):
        tools = self._handlers()[("notes", "read")]._allowed_tools()
        self.assertEqual(tools, ["Read(//tmp/dd/notes/**)"])
        self.assertFalse([t for t in tools if "docs-a" in t or "docs-b" in t])

    def test_first_folder_is_the_write_target(self):
        self.assertEqual(self._handlers()[("documents", "write")].primary_dir, "/tmp/docs-a")


if __name__ == "__main__":
    unittest.main()
