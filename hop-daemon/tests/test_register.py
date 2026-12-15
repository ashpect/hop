"""Password sign-in: the person reads why it failed. urllib is mocked, no server."""

from __future__ import annotations

import io
import sys
import unittest
import urllib.error
from unittest import mock

sys.path.insert(0, str(__import__("pathlib").Path(__file__).resolve().parent.parent))

from daemon import register  # noqa: E402

LOCKED = "Too many wrong passwords. Try again in 15 minutes."


def _http_error(code: int, body: str = "") -> urllib.error.HTTPError:
    return urllib.error.HTTPError(
        "http://broker/api/v1/login", code, "err", {}, io.BytesIO(body.encode())
    )


class Login(unittest.TestCase):
    def _login_error(self, exc: urllib.error.HTTPError) -> str:
        with mock.patch("urllib.request.urlopen", side_effect=exc):
            with self.assertRaises(RuntimeError) as err:
                register.login_with_password("https://hop.example", "dana", "pw")
        return str(err.exception)

    def test_lockout_says_when_to_try_again(self):
        # http.Error ends the body with a newline
        msg = self._login_error(_http_error(429, LOCKED + "\n"))
        self.assertEqual(msg, f"login failed (HTTP 429): {LOCKED}")

    def test_no_body_still_names_the_code(self):
        self.assertEqual(self._login_error(_http_error(500)), "login failed (HTTP 500)")

    def test_wrong_password_keeps_its_own_message(self):
        self.assertIn("login rejected", self._login_error(_http_error(401, "Invalid password")))


if __name__ == "__main__":
    unittest.main()
