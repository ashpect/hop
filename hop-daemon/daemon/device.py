"""Signing in from the terminal, through the browser (the device flow).

`hop init` used to ask for a password. That quietly excluded everyone who
signed up with Google: those accounts have NO password at all — the broker
stores an empty hash on purpose — so there was nothing to type. This module is
the way in for them, and the nicer way in for everybody else:

    POST {broker}/api/v1/device/start   -> a short HOP-XXXXXX code + a secret
                                           only this process holds
    (the human approves the code in a browser that is already signed in)
    POST {broker}/api/v1/device/poll    -> 202 while waiting, then the SAME
                                           session payload /login returns

The secret never leaves this machine and the code alone is worthless, so the
approval hands the session to this one waiting process and to nothing else.

Stdlib urllib only, like the rest of the package. Every network call has a
timeout, every failure carries a sentence a human can act on, and the whole
thing gives up at the broker's own deadline rather than polling forever.
"""

from __future__ import annotations

import json
import socket
import time
import urllib.error
import urllib.request

# Fallbacks for a broker that answers without them (it always sends both).
DEFAULT_INTERVAL = 5.0
DEFAULT_EXPIRES_IN = 600.0
# Network backoff for a poll that fails transiently (broker restart, flaky
# wifi). Capped so a long outage still polls a few times before the deadline.
BACKOFF_MAX = 30.0


class DeviceFlowUnsupported(Exception):
    """The broker has no device-flow endpoints (older deployment).

    Its own class because it is not a failure: the caller falls back to the
    password prompt, which is exactly what that broker expects.
    """


class DeviceFlowError(RuntimeError):
    """Any other failure. The message is written to be printed as-is."""


def local_hostname() -> str:
    """This machine's name, for display on the approval page only."""
    try:
        return socket.gethostname()
    except OSError:
        return ""


def _post(url: str, payload: dict, timeout: float = 15.0) -> tuple[int, dict]:
    """POST JSON; return (status, parsed body). 4xx/5xx raise HTTPError."""
    data = json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(url, data=data, method="POST")
    req.add_header("Content-Type", "application/json")
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        body = resp.read().decode("utf-8")
        return resp.status, (json.loads(body) if body.strip() else {})


def _detail(exc: urllib.error.HTTPError) -> str:
    """The broker's plain-text error body, if it sent one."""
    try:
        return exc.read().decode("utf-8").strip()
    except Exception:  # noqa: BLE001 — diagnostics must never raise
        return ""


def start_device_login(server_url: str, hostname: str | None = None,
                       timeout: float = 15.0) -> dict:
    """Open a login this process can't finish alone.

    Returns the broker's start payload: user_code, device_secret, verify_url,
    expires_in, interval. Raises DeviceFlowUnsupported on 404 (older broker),
    DeviceFlowError on anything else.
    """
    base = server_url.rstrip("/")
    payload = {"hostname": hostname if hostname is not None else local_hostname()}
    try:
        _, body = _post(f"{base}/api/v1/device/start", payload, timeout)
    except urllib.error.HTTPError as exc:
        if exc.code == 404:
            raise DeviceFlowUnsupported() from None
        raise DeviceFlowError(
            f"couldn't start browser sign-in: HTTP {exc.code}"
            + (f" — {_detail(exc)}" if _detail(exc) else "")
        ) from None
    except urllib.error.URLError as exc:
        raise DeviceFlowError(f"cannot reach hop server at {base}: {exc.reason}") from None
    except (OSError, ValueError) as exc:
        raise DeviceFlowError(f"couldn't start browser sign-in: {exc}") from None

    if not body.get("user_code") or not body.get("device_secret"):
        raise DeviceFlowError("the broker started a sign-in but returned no code")
    return body


def poll_device_login(server_url: str, user_code: str, device_secret: str,
                      interval: float = DEFAULT_INTERVAL,
                      expires_in: float = DEFAULT_EXPIRES_IN,
                      sleep=time.sleep, now=time.monotonic,
                      on_wait=None) -> dict:
    """Wait for the human, then return the session payload (with its `token`).

    Status handling is the whole contract: 202 keep waiting, 200 done, 403
    denied, 410 expired/already used, 404 unknown code. A transient network
    error is NOT one of those — it backs off and keeps waiting, because the
    person walking to their browser shouldn't lose the login to one dropped
    packet. Gives up at the broker's own deadline.
    """
    base = server_url.rstrip("/")
    url = f"{base}/api/v1/device/poll"
    payload = {"user_code": user_code, "device_secret": device_secret}
    deadline = now() + float(expires_in)
    wait = max(1.0, float(interval))
    backoff = wait
    waited = 0.0

    while True:
        try:
            status, body = _post(url, payload, timeout=20.0)
        except urllib.error.HTTPError as exc:
            if exc.code == 403:
                raise DeviceFlowError("that sign-in was denied in the browser.") from None
            if exc.code == 410:
                raise DeviceFlowError(
                    "that code expired (or was already used) — run `hop init` again."
                ) from None
            if exc.code == 404:
                raise DeviceFlowError(
                    "the broker doesn't know that code — run `hop init` again."
                ) from None
            transient = f"HTTP {exc.code}"  # 5xx and friends: keep waiting
        except (urllib.error.URLError, TimeoutError, OSError, ValueError) as exc:
            transient = str(exc)
        else:
            transient = ""
            if status == 200:
                if not body.get("token"):
                    raise DeviceFlowError("sign-in approved but the broker returned no token")
                return body
            # 202: nobody has decided yet — the ordinary case.

        if transient:
            # A blip must not cost someone their onboarding: report it, back
            # off, and keep waiting until the broker's own deadline.
            if on_wait:
                on_wait(f"waiting (broker unreachable: {transient})")
            pause = min(backoff, BACKOFF_MAX)
            backoff = min(backoff * 2, BACKOFF_MAX)
        else:
            backoff = wait
            pause = wait
            if on_wait:
                on_wait(f"waiting for approval… ({int(waited)}s)")

        if now() >= deadline:
            break
        sleep(pause)
        waited += pause

    raise DeviceFlowError(
        "nobody approved the sign-in in time — run `hop init` again when you're "
        "at your browser."
    )


def open_browser(url: str) -> bool:
    """Best-effort: pop the approval page. Never fatal — the printed URL is the
    real interface, and headless boxes have no browser to pop."""
    try:
        import webbrowser

        return bool(webbrowser.open(url))
    except Exception:  # noqa: BLE001 — a browser is a convenience, not a step
        return False
