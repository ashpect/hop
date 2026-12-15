"""Daemon self-registration with the hop server.

On startup the daemon authenticates as its owner (username + password -> JWT)
and registers the URL the server should POST hops to, receiving the
`X-Hop-Secret` the server will present on every dispatch. Zero third-party deps
(stdlib urllib only), to match the rest of the package.

The advertised URL is resolved by `advertised_endpoint()` — the ONE seam to
change for v1-deploy:

  * today (same-laptop / same-wifi demo): http://<this machine's LAN IP>:<port>,
    reachable by other devices on the same network.
  * v1-deploy: set HOP_ADVERTISE_URL to a public hostname / tunnel URL and it
    wins verbatim. Auto-detection is only the fallback, so the switch is one
    env var — no code change.
"""

from __future__ import annotations

import json
import socket
import urllib.error
import urllib.request


def detect_lan_ip() -> str:
    """Best-effort LAN IP: the local source address used to reach the network.

    Opens a UDP socket toward a public address and reads the local sockname; no
    packets are actually sent (UDP connect just fixes the route). Falls back to
    127.0.0.1 if there is no network.
    """
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    try:
        s.connect(("8.8.8.8", 80))
        return s.getsockname()[0]
    except OSError:
        return "127.0.0.1"
    finally:
        s.close()


def advertised_endpoint(port: int, override: str = "") -> str:
    """The base URL the hop server dispatches to (it POSTs `{url}/hop`).

    `override` (HOP_ADVERTISE_URL) wins verbatim — the v1-deploy switch. With no
    override, advertise http://<lan-ip>:<port>, reachable across the same wifi.
    """
    override = (override or "").strip()
    if override:
        return override.rstrip("/")
    return f"http://{detect_lan_ip()}:{port}"


def _post_json(
    url: str,
    payload: dict,
    headers: dict | None = None,
    timeout: float = 15.0,
) -> dict:
    """POST JSON, return the parsed JSON response. Raises urllib errors."""
    data = json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(url, data=data, method="POST")
    req.add_header("Content-Type", "application/json")
    for key, value in (headers or {}).items():
        req.add_header(key, value)
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        body = resp.read().decode("utf-8")
    return json.loads(body) if body else {}


def login_with_password(server_url: str, username: str, password: str) -> str:
    """Authenticate as the owner and return the session JWT.

    One of TWO ways to get that token — the other is the browser device flow
    (daemon/device.py), which is what `hop init` reaches for first and the only
    one that works for a passwordless (Google) account.
    """
    base = server_url.rstrip("/")
    try:
        login = _post_json(
            f"{base}/api/v1/login",
            {"username": username, "password": password},
        )
    except urllib.error.HTTPError as exc:
        if exc.code in (400, 401):
            raise RuntimeError("login rejected — check username / password") from None
        # The server's own words, such as the 429 lockout's "Try again in 15 minutes."
        detail = ""
        try:
            detail = exc.read().decode("utf-8").strip()
        except Exception:
            pass
        raise RuntimeError(
            f"login failed (HTTP {exc.code})" + (f": {detail}" if detail else "")
        ) from None
    except urllib.error.URLError as exc:
        raise RuntimeError(f"cannot reach hop server at {base}: {exc.reason}") from None

    token = login.get("token")
    if not token:
        raise RuntimeError("login succeeded but the server returned no token")
    return token


def register_daemon(
    server_url: str,
    token: str,
    endpoint_url: str = "",
    transport: str = "push",
) -> str:
    """Register this daemon with an already-obtained session token; return the
    shared secret (shown once).

        POST /api/v1/daemon (Bearer)  -> { "secret": "...", "status": "..." }

    transport="pull" registers with NO endpoint (the daemon dials out via the
    jobs long-poll — daemon/poll.py); "push" advertises endpoint_url as before.
    The token's provenance is irrelevant here, which is exactly why the device
    flow could be added without touching this step at all.
    """
    base = server_url.rstrip("/")
    payload = {"transport": transport}
    if transport != "pull":
        payload["endpoint_url"] = endpoint_url
    try:
        reg = _post_json(
            f"{base}/api/v1/daemon",
            payload,
            headers={"Authorization": f"Bearer {token}"},
        )
    except urllib.error.HTTPError as exc:
        detail = ""
        try:
            detail = exc.read().decode("utf-8").strip()
        except Exception:
            pass
        raise RuntimeError(
            f"daemon registration failed: HTTP {exc.code}"
            + (f" — {detail}" if detail else "")
        ) from None
    except urllib.error.URLError as exc:
        raise RuntimeError(f"cannot reach hop server at {base}: {exc.reason}") from None

    secret = reg.get("secret")
    if not secret:
        raise RuntimeError("registration returned no secret")
    return secret


def register_with_server(
    server_url: str,
    username: str,
    password: str,
    endpoint_url: str,
    transport: str = "push",
) -> tuple[str, str]:
    """Log in with a password, register this daemon, and return (secret, jwt).

    The password path, kept whole for the foreground/push flow (daemon/server.py)
    and for `hop init --password`. Raises RuntimeError with a readable message
    on any failure; the caller turns that into a clean startup exit.
    """
    token = login_with_password(server_url, username, password)
    return register_daemon(server_url, token, endpoint_url, transport), token
