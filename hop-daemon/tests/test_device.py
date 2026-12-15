"""Browser sign-in from the terminal: the state machine, not the network.

`hop init` no longer asks for a password — it prints a code and waits for the
human to approve it in a browser. What has to be exactly right here is how the
wait ends: 202 keeps waiting, 200 hands over the session, 403/410/404 stop for
good, and a 404 on the START call means "this broker is too old" and must fall
back to the password prompt instead of failing the install.

urllib is mocked throughout — no broker, no sleeping, no clock.
"""

from __future__ import annotations

import io
import json
import sys
import unittest
import urllib.error
from unittest import mock

sys.path.insert(0, str(__import__("pathlib").Path(__file__).resolve().parent.parent))

from daemon import device  # noqa: E402


class _Resp:
    """The bits of an http.client.HTTPResponse urllib hands back."""

    def __init__(self, status: int, body: dict | None = None):
        self.status = status
        self._body = json.dumps(body).encode("utf-8") if body is not None else b""

    def read(self):
        return self._body

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False


def _http_error(code: int, body: str = "") -> urllib.error.HTTPError:
    return urllib.error.HTTPError(
        "http://broker/api/v1/device/poll", code, "err", {}, io.BytesIO(body.encode())
    )


SESSION = {
    "id": "u-1", "username": "dana", "name": "Dana",
    "email": "dana@example.com", "token": "jwt-token",
}
START = {
    "user_code": "HOP-7F3KQZ", "device_secret": "s3cr3t",
    "verify_url": "https://hop.example/device?code=HOP-7F3KQZ",
    "expires_in": 600, "interval": 5,
}


class Start(unittest.TestCase):
    def test_returns_the_code_and_names_this_machine(self):
        with mock.patch("urllib.request.urlopen", return_value=_Resp(200, START)) as u:
            out = device.start_device_login("https://hop.example/", hostname="dana-mbp")
        self.assertEqual(out["user_code"], "HOP-7F3KQZ")
        req = u.call_args[0][0]
        self.assertEqual(req.full_url, "https://hop.example/api/v1/device/start")
        self.assertEqual(json.loads(req.data)["hostname"], "dana-mbp")

    def test_404_means_older_broker_not_failure(self):
        # The fallback trigger: this exact case must let `hop init` drop back
        # to the password prompt rather than dying.
        with mock.patch("urllib.request.urlopen", side_effect=_http_error(404)):
            with self.assertRaises(device.DeviceFlowUnsupported):
                device.start_device_login("https://hop.example")

    def test_other_http_errors_are_real_failures(self):
        with mock.patch("urllib.request.urlopen", side_effect=_http_error(500, "boom")):
            with self.assertRaises(device.DeviceFlowError) as err:
                device.start_device_login("https://hop.example")
        self.assertIn("500", str(err.exception))

    def test_unreachable_broker_says_so(self):
        with mock.patch("urllib.request.urlopen",
                        side_effect=urllib.error.URLError("connection refused")):
            with self.assertRaises(device.DeviceFlowError) as err:
                device.start_device_login("https://hop.example")
        self.assertIn("cannot reach", str(err.exception))

    def test_a_reply_without_a_code_is_refused(self):
        with mock.patch("urllib.request.urlopen", return_value=_Resp(200, {"expires_in": 600})):
            with self.assertRaises(device.DeviceFlowError):
                device.start_device_login("https://hop.example")


class Poll(unittest.TestCase):
    def _poll(self, responses, **kw):
        """Run the poll loop over a scripted sequence of urlopen outcomes."""
        self.slept = []
        with mock.patch("urllib.request.urlopen", side_effect=responses):
            return device.poll_device_login(
                "https://hop.example", "HOP-7F3KQZ", "s3cr3t",
                interval=kw.pop("interval", 5), expires_in=kw.pop("expires_in", 600),
                sleep=self.slept.append, now=kw.pop("now", lambda: 0.0), **kw)

    def test_pending_then_approved(self):
        session = self._poll([_Resp(202, {"status": "pending"}), _Resp(200, SESSION)])
        self.assertEqual(session["token"], "jwt-token")
        self.assertEqual(session["username"], "dana")
        self.assertEqual(self.slept, [5])  # waited exactly one interval

    def test_sends_both_halves_of_the_handshake(self):
        with mock.patch("urllib.request.urlopen", return_value=_Resp(200, SESSION)) as u:
            device.poll_device_login("https://hop.example", "HOP-7F3KQZ", "s3cr3t",
                                     sleep=lambda _s: None)
        body = json.loads(u.call_args[0][0].data)
        self.assertEqual(body, {"user_code": "HOP-7F3KQZ", "device_secret": "s3cr3t"})

    def test_denied_is_final(self):
        with self.assertRaises(device.DeviceFlowError) as err:
            self._poll([_Resp(202, {}), _http_error(403, "that sign-in was denied")])
        self.assertIn("denied", str(err.exception))

    def test_expired_or_already_used_is_final(self):
        with self.assertRaises(device.DeviceFlowError) as err:
            self._poll([_http_error(410, "expired")])
        self.assertIn("expired", str(err.exception))
        self.assertIn("hop init", str(err.exception))  # tells them what to do

    def test_unknown_code_is_final(self):
        with self.assertRaises(device.DeviceFlowError) as err:
            self._poll([_http_error(404)])
        self.assertIn("doesn't know that code", str(err.exception))

    def test_a_network_blip_does_not_lose_the_login(self):
        # Someone walking to their browser must not be punished for one dropped
        # packet — transient failures back off and keep waiting.
        session = self._poll([
            urllib.error.URLError("temporary failure"),
            _http_error(502),
            _Resp(202, {}),
            _Resp(200, SESSION),
        ])
        self.assertEqual(session["token"], "jwt-token")
        self.assertGreaterEqual(len(self.slept), 3)

    def test_gives_up_at_the_deadline(self):
        clock = iter([0.0, 1.0, 2.0, 999.0, 1000.0, 1001.0])
        with self.assertRaises(device.DeviceFlowError) as err:
            self._poll([_Resp(202, {})] * 6, expires_in=600,
                       now=lambda: next(clock))
        self.assertIn("in time", str(err.exception))

    def test_approved_without_a_token_is_refused(self):
        with self.assertRaises(device.DeviceFlowError):
            self._poll([_Resp(200, {"username": "dana"})])

    def test_reports_progress_to_the_caller(self):
        lines = []
        self._poll([_Resp(202, {}), _Resp(200, SESSION)], on_wait=lines.append)
        self.assertTrue(any("waiting for approval" in line for line in lines))


class BrowserOpen(unittest.TestCase):
    def test_failure_is_never_fatal(self):
        # Headless boxes have no browser; the printed URL is the real interface.
        with mock.patch("webbrowser.open", side_effect=RuntimeError("no display")):
            self.assertFalse(device.open_browser("https://hop.example/device"))
        with mock.patch("webbrowser.open", return_value=True):
            self.assertTrue(device.open_browser("https://hop.example/device"))


class CliWiring(unittest.TestCase):
    """`hop init`'s side: which door it takes, and what happens when it's shut."""

    CFG = {"server_url": "https://hop.example", "username": "dana", "transport": "pull"}

    def setUp(self):
        from daemon import cli

        self.cli = cli
        self.printed = []
        for name in ("ok", "warn", "info", "bad"):
            p = mock.patch.object(cli.onboard, name,
                                  side_effect=lambda m, n=name: self.printed.append(f"{n.upper()} {m}"))
            p.start()
            self.addCleanup(p.stop)
        p = mock.patch("builtins.print", side_effect=lambda *a, **k: self.printed.append(" ".join(map(str, a))))
        p.start()
        self.addCleanup(p.stop)

    def test_device_flow_is_the_default_and_no_password_is_asked(self):
        cfg = dict(self.CFG)
        with mock.patch("daemon.device.start_device_login", return_value=START), \
             mock.patch("daemon.device.poll_device_login", return_value=SESSION), \
             mock.patch("daemon.device.open_browser", return_value=False), \
             mock.patch("getpass.getpass", side_effect=AssertionError("asked for a password")):
            token = self.cli._device_token(cfg)
        self.assertEqual(token, "jwt-token")
        self.assertIn("HOP-7F3KQZ", "\n".join(self.printed))  # the code is shown

    def test_older_broker_falls_back_to_the_password_prompt(self):
        cfg = dict(self.CFG)
        with mock.patch("daemon.device.start_device_login",
                               side_effect=device.DeviceFlowUnsupported):
            self.assertIsNone(self.cli._device_token(cfg))
        joined = "\n".join(self.printed)
        self.assertIn("doesn't support browser sign-in", joined)  # said out loud

    def test_the_approving_account_wins_over_the_typed_username(self):
        # The daemon polls as this username; a mismatch would 401 forever.
        cfg = dict(self.CFG, username="typo")
        with mock.patch("daemon.device.start_device_login", return_value=START), \
             mock.patch("daemon.device.poll_device_login", return_value=SESSION), \
             mock.patch("daemon.device.open_browser", return_value=False):
            self.cli._device_token(cfg)
        self.assertEqual(cfg["username"], "dana")
        self.assertIn("WARN", "\n".join(self.printed))

    def test_ctrl_c_offers_the_password_path(self):
        cfg = dict(self.CFG)
        with mock.patch("daemon.device.start_device_login", return_value=START), \
             mock.patch("daemon.device.poll_device_login", side_effect=KeyboardInterrupt), \
             mock.patch("daemon.device.open_browser", return_value=False), \
             mock.patch.object(self.cli.onboard, "confirm", return_value=True):
            self.assertIsNone(self.cli._device_token(cfg))

    def test_ctrl_c_then_no_aborts_without_writing(self):
        cfg = dict(self.CFG)
        with mock.patch("daemon.device.start_device_login", return_value=START), \
             mock.patch("daemon.device.poll_device_login", side_effect=KeyboardInterrupt), \
             mock.patch("daemon.device.open_browser", return_value=False), \
             mock.patch.object(self.cli.onboard, "confirm", return_value=False):
            with self.assertRaises(SystemExit):
                self.cli._device_token(cfg)

    def test_password_flag_skips_the_browser_entirely(self):
        cfg = dict(self.CFG)
        with mock.patch.object(self.cli, "_device_token",
                               side_effect=AssertionError("started a browser sign-in")), \
             mock.patch.object(self.cli, "_password_token", return_value="pw-token"), \
             mock.patch("daemon.register.register_daemon", return_value="daemon-secret"), \
             mock.patch.object(self.cli.onboard, "save_config"):
            token = self.cli._register_and_store(cfg, use_password=True)
        self.assertEqual(token, "pw-token")
        self.assertEqual(cfg["secret"], "daemon-secret")

    def test_registration_uses_the_device_token_unchanged(self):
        # The point of the whole refactor: registration doesn't care WHERE the
        # token came from.
        cfg = dict(self.CFG)
        with mock.patch.object(self.cli, "_device_token", return_value="jwt-token"), \
             mock.patch("daemon.register.register_daemon", return_value="daemon-secret") as reg, \
             mock.patch.object(self.cli.onboard, "save_config"):
            token = self.cli._register_and_store(cfg)
        self.assertEqual(token, "jwt-token")
        self.assertEqual(reg.call_args[0][1], "jwt-token")
        self.assertEqual(reg.call_args[0][3], "pull")


if __name__ == "__main__":
    unittest.main()
