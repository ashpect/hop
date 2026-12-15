"""Unit tests for the background-service units and the silent-serve wiring."""

import unittest

from daemon import service
from daemon.cli import config_to_argv


class TestServiceUnits(unittest.TestCase):
    def test_plist_shape(self):
        plist = service.render_plist(["/opt/venv/bin/hop", "run"])
        self.assertIn("<string>me.hop.daemon</string>", plist)
        self.assertIn("<string>/opt/venv/bin/hop</string>", plist)
        self.assertIn("<string>run</string>", plist)
        self.assertIn(service.LOG_PATH, plist)
        # Restart on crash only — a clean exit (401 secret rotation) must not thrash.
        self.assertIn("<key>SuccessfulExit</key><false/>", plist)
        self.assertIn("PYTHONUNBUFFERED", plist)

    def test_systemd_unit_shape(self):
        unit = service.render_systemd_unit(["/opt/venv/bin/hop", "run"])
        self.assertIn("ExecStart=/opt/venv/bin/hop run", unit)
        self.assertIn("Restart=on-failure", unit)
        self.assertIn(service.LOG_PATH, unit)


# Sender wiring (claude + codex) lives in tests/test_sender.py.


class TestSilentServe(unittest.TestCase):
    BASE = {"username": "u", "server_url": "https://x", "scopes": [], "engine": "claude-code"}

    def test_stored_secret_serves_silently(self):
        argv = config_to_argv({**self.BASE, "secret": "s3cr3t"})
        self.assertIn("--no-register", argv)
        self.assertIn("s3cr3t", argv)

    def test_no_secret_keeps_registering_flow(self):
        argv = config_to_argv(self.BASE)
        self.assertNotIn("--no-register", argv)


if __name__ == "__main__":
    unittest.main()
