"""HTTP layer: routing, auth, schema gate, response shaping, logging.

Carried over from hop_daemon_stub.py (the contract layer was correct); the only
behavioral changes are (1) a constant-time secret compare and (2) execution now
goes through the Dispatcher instead of returning canned strings.

Wire contract (server -> daemon -> server), from netlayer-ai/docs/daemon.md:
    POST /hop  with header X-Hop-Secret and a schema_version 1 body ->
    {"hop_id","status":"ok|error","response_text","artifact_count"}
    GET  /health -> 200, no auth.
"""

from __future__ import annotations

import argparse  # noqa: F401  (kept for parity; parsing lives in config.py)
import getpass
import hmac
import json
import os
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from .config import Config, load_config
from .context import HopContext
from .dispatch import Dispatcher

SUPPORTED_SCHEMA_VERSIONS = (1,)
RESPONSE_TEXT_CAP = 64 * 1024  # server truncates beyond this; refuse to exceed it

# Set in main(); the per-request handler reads them (handler is instantiated per
# request, ThreadingHTTPServer dispatches concurrently).
CONFIG: Config
DISPATCHER: Dispatcher


def _log(*, hop_id: str, frm: str, scope: str, decision: str,
         tools: list[str] | None = None) -> None:
    ts = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    # Per-hop audit trail: which tools the scoped agent actually touched.
    trail = f"  tools=[{', '.join(tools)}]" if tools else ""
    print(f"[{ts}] hop_id={hop_id} from={frm} scope={scope} -> {decision}{trail}", flush=True)


def _who(frm: dict) -> str:
    nickname = (frm or {}).get("nickname")
    username = (frm or {}).get("username") or "someone"
    return f"{nickname} ({username})" if nickname else username


class HopHandler(BaseHTTPRequestHandler):
    def log_message(self, fmt: str, *args) -> None:  # noqa: A003 — silence default log
        pass

    def _send_json(self, code: int, payload: dict) -> None:
        body = json.dumps(payload).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self) -> None:
        if self.path.split("?", 1)[0] == "/health":
            self._send_json(200, {
                "status": "ok",
                "daemon": CONFIG.name,
                "schema_version": SUPPORTED_SCHEMA_VERSIONS[-1],
                "scopes": DISPATCHER.scopes(),
            })
            return
        self._send_json(404, {"error": "not found"})

    def do_POST(self) -> None:
        if self.path.split("?", 1)[0] != "/hop":
            self._send_json(404, {"error": "not found"})
            return

        # 1) Authenticate FIRST, constant-time, before any parsing or work.
        presented = self.headers.get("X-Hop-Secret") or ""
        if not hmac.compare_digest(presented, CONFIG.secret):
            _log(hop_id="?", frm="?", scope="?", decision="401 bad/missing secret")
            self._send_json(401, {"error": "invalid or missing X-Hop-Secret"})
            return

        # 2) Read + parse the body.
        try:
            length = int(self.headers.get("Content-Length") or 0)
        except ValueError:
            length = 0
        raw = self.rfile.read(length) if length else b""
        try:
            req = json.loads(raw.decode("utf-8")) if raw else {}
        except (json.JSONDecodeError, UnicodeDecodeError):
            _log(hop_id="?", frm="?", scope="?", decision="400 bad json")
            self._send_json(400, {"error": "invalid JSON body"})
            return

        # 3+4) Shared with the pull transport: schema gate + execute + shape.
        self._send_json(200, execute_hop_payload(req))


def execute_hop_payload(req: dict) -> dict:
    """Schema-gate and execute one hop payload, returning the reply dict the
    broker expects. The payload shape is identical for both transports (a push
    POST body and a pulled job), so this is the single execution seam — the
    webhook handler and the poll loop both come through here. Auth is the
    caller's job (X-Hop-Secret check for push; the poll transport already
    authenticated to fetch the job)."""
    hop_id = req.get("hop_id", "")
    frm = req.get("from") or {}
    scope = req.get("scope") or {}
    message = req.get("message") or ""
    rtype = scope.get("resource_type")
    action = scope.get("action")
    scope_label = f"{rtype}/{action}"

    version = req.get("schema_version")
    if version not in SUPPORTED_SCHEMA_VERSIONS:
        _log(hop_id=hop_id, frm=_who(frm), scope=scope_label,
             decision=f"error unsupported schema_version={version!r}")
        return {
            "hop_id": hop_id,
            "status": "error",
            "response_text": (
                f"unsupported schema_version {version!r}; this daemon only "
                "speaks version 1"
            ),
            "artifact_count": 0,
        }

    ctx = HopContext(
        hop_id=hop_id,
        resource_type=rtype,
        action=action,
        message=message,
        sender_user_id=frm.get("user_id", ""),
        sender_username=frm.get("username", ""),
        sender_nickname=frm.get("nickname"),
        grant_expires_at=req.get("grant_expires_at"),
    )
    result = DISPATCHER.execute(ctx)

    response_text = result.response_text
    encoded = response_text.encode("utf-8")
    if len(encoded) > RESPONSE_TEXT_CAP:
        response_text = encoded[:RESPONSE_TEXT_CAP].decode("utf-8", errors="ignore")

    _log(hop_id=hop_id, frm=_who(frm), scope=scope_label, decision=result.status,
         tools=result.tools_used)
    return {
        "hop_id": hop_id,
        "status": result.status,
        "response_text": response_text,
        "artifact_count": result.artifact_count,
    }


def _card_dirs(scope: str) -> list[str]:
    """Folders a card names: only for a scope this daemon runs on local files."""
    if CONFIG.engine != "claude-code" or scope not in DISPATCHER.scopes():
        return []
    return CONFIG.dirs_for(scope.partition("/")[0])


def _register_or_exit() -> str:
    """Interactive self-registration: prompt for the owner's credentials,
    register this daemon with the hop server, and store the issued secret on
    CONFIG. Pull transport registers with no endpoint (it dials out); push
    advertises a URL as before. Returns the owner's JWT (kept for
    compatibility). Exits cleanly on any failure."""
    from .register import advertised_endpoint, register_with_server

    username = CONFIG.username or input("hop username: ").strip()
    CONFIG.username = username
    password = os.environ.get("HOP_PASSWORD") or getpass.getpass("hop password: ")
    if CONFIG.transport == "pull":
        endpoint = ""
        print(f"registering with hop server {CONFIG.server_url} as '{username}' "
              f"(transport pull — outbound only, no ports opened) ...", flush=True)
    else:
        endpoint = advertised_endpoint(CONFIG.port, CONFIG.advertise_url)
        print(f"registering with hop server {CONFIG.server_url} as '{username}' "
              f"(advertising {endpoint}) ...", flush=True)
    try:
        secret, token = register_with_server(
            CONFIG.server_url, username, password, endpoint, CONFIG.transport)
    except RuntimeError as exc:
        raise SystemExit(f"registration failed: {exc}")
    CONFIG.secret = secret
    print("registered ✓ — secret received.", flush=True)
    return token


def main(argv: list[str] | None = None) -> None:
    global CONFIG, DISPATCHER
    CONFIG = load_config(argv)

    # Default path: authenticate as the owner and register this daemon,
    # receiving the secret. --no-register falls back to a manual secret.
    if CONFIG.register:
        _register_or_exit()
    elif CONFIG.secret == "dev-secret":
        print("WARNING: --no-register with the default secret 'dev-secret'. Set "
              "--secret (HOP_DAEMON_SECRET) to match the server's daemons row.",
              flush=True)

    DISPATCHER = Dispatcher(CONFIG)

    banner_common = [
        f"  scopes enabled: {', '.join(DISPATCHER.scopes())}",
    ]
    engine_line = f"  engine={CONFIG.engine}"
    if CONFIG.engine == "webhook":
        engine_line += f" → {CONFIG.agent_url}"
    banner_common += [engine_line, f"  model={CONFIG.model}"]
    # Name the shared folders at startup: the receiver should never have to
    # guess what a "documents" hop can actually reach.
    for rtype in sorted(CONFIG.scope_dirs):
        if any(s.startswith(rtype + "/") for s in DISPATCHER.scopes()):
            banner_common.append(f"  {rtype} folder(s): {', '.join(CONFIG.dirs_for(rtype))}")

    if CONFIG.transport == "pull":
        from .poll import run_poll_loop
        print(f"hop daemon for '{CONFIG.name}' connected to {CONFIG.server_url} "
              f"(transport pull — outbound long-poll, no ports opened)", flush=True)
        for line in banner_common:
            print(line, flush=True)
        try:
            run_poll_loop(CONFIG.server_url, CONFIG.username, CONFIG.secret,
                          execute_hop_payload, dirs_for=_card_dirs)
        except KeyboardInterrupt:
            print("\nshutting down", flush=True)
        return

    server = ThreadingHTTPServer((CONFIG.host, CONFIG.port), HopHandler)
    print(f"hop daemon for '{CONFIG.name}' listening on "
          f"http://{CONFIG.host}:{CONFIG.port}  (POST /hop, GET /health)", flush=True)
    for line in banner_common:
        print(line, flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        print("\nshutting down", flush=True)
        server.shutdown()


if __name__ == "__main__":
    main()
