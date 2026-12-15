"""
hop receiver daemon — STUB.

The receiver side of "hop". When the hop server approves a cross-user
delegation, it POSTs the request to a user's daemon; the daemon executes it
within the granted scope and replies. This is a *stub*: it speaks the exact
wire contract from `netlayer-ai/docs/daemon.md` (v1) and returns sensible
canned responses per scope, so the full arc

    Claude (sender)  ->  hop server  ->  THIS daemon  ->  response

can be demoed without the real daemon (daemon/). It mounts no real
tools and touches no real backends — it just proves the shape.

Zero dependencies: Python 3 stdlib `http.server` only. No pip install.

----------------------------------------------------------------------------
Run
----------------------------------------------------------------------------
    HOP_DAEMON_SECRET=changeme python3 hop_daemon_stub.py --port 8001 --name ashish

Config (env var, overridable by the matching CLI flag):
    HOP_DAEMON_SECRET   shared secret the server must present (REQUIRED in
                        practice; defaults to "dev-secret" for local poking).
    HOP_DAEMON_PORT     listen port. Default 8001. CLI: --port
    HOP_DAEMON_HOST     bind address. Default 127.0.0.1. CLI: --host
    HOP_DAEMON_NAME     display name of the user this daemon belongs to,
                        used only to flavor canned replies. Default "the owner".
                        CLI: --name

Two users run two instances on different ports for the demo, e.g.
    HOP_DAEMON_SECRET=s1 python3 hop_daemon_stub.py --port 8001 --name ashish
    HOP_DAEMON_SECRET=s2 python3 hop_daemon_stub.py --port 8002 --name aditya

----------------------------------------------------------------------------
Endpoints
----------------------------------------------------------------------------
    GET  /health   -> 200 {"status":"ok", ...}  (pingable, no auth)
    POST /hop      -> the dispatch contract below.

Dispatch (server -> daemon):
    POST /hop
    Content-Type: application/json
    X-Hop-Secret: <shared secret>
    {
      "schema_version": 1,
      "hop_id": "uuid",
      "from": {"user_id":"uuid","username":"aditya"},
      "to_user_id": "uuid",
      "scope": {"resource_type":"calendar","action":"read"},
      "message": "check the calendar for any meeting tomorrow"
    }

Response (daemon -> server):
    {"hop_id":"uuid","status":"ok|declined|error",
     "response_text":"...","artifact_count":0}

----------------------------------------------------------------------------
Example curl
----------------------------------------------------------------------------
    curl -s -X POST http://127.0.0.1:8001/hop \
      -H 'Content-Type: application/json' \
      -H 'X-Hop-Secret: changeme' \
      -d '{"schema_version":1,"hop_id":"demo-1",
           "from":{"user_id":"a","username":"aditya","nickname":"adi"},
           "to_user_id":"b","scope":{"resource_type":"calendar","action":"read"},
           "message":"any meetings tomorrow?",
           "grant_expires_at":"2026-06-14T15:04:05Z"}' | python3 -m json.tool

----------------------------------------------------------------------------
Server-side registration (NOT done here)
----------------------------------------------------------------------------
For the hop server to dispatch to this daemon it must know this daemon's
endpoint_url (e.g. http://127.0.0.1:8001) and the same secret, stored in the
server's `daemons` table. Register a push daemon with that address through
POST /api/v1/daemon (docs/daemon.md section 2), then start this stub with the
secret from the reply. This stub does NOT register itself or touch the
server's DB.
"""

from __future__ import annotations

import argparse
import json
import os
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

# The only schema version this daemon understands. Anything else is rejected
# (an error response, never a guess) per daemon.md section 3.
SUPPORTED_SCHEMA_VERSION = 1

# Hard cap on response_text. The server truncates beyond 64 KB (daemon.md s.6);
# our canned text is tiny, but we guard the catch-all path anyway.
RESPONSE_TEXT_CAP = 64 * 1024

# Resolved at startup in main(). Module-level so the request handler can read
# it without threading state through (the handler is instantiated per request).
CONFIG: dict[str, str] = {}


# ---------------------------------------------------------------------------
# Scope-aware canned execution
#
# The CORE SECURITY PROPERTY of hop: the `message` is untrusted input written
# by another user. The ONLY authority for what the daemon does is `scope`.
# A real daemon enforces this by mounting only the tools mapped to the scope;
# this stub enforces it by branching SOLELY on (resource_type, action) and
# never letting message text reach a different branch. The message is echoed
# into replies as display text only — it never selects behavior.
# ---------------------------------------------------------------------------

def _who(frm: dict) -> str:
    """Human label for the sender, preferring the receiver's nickname for them."""
    nickname = (frm or {}).get("nickname")
    username = (frm or {}).get("username") or "someone"
    return f"{nickname} ({username})" if nickname else username


def execute_scope(scope: dict, message: str, frm: dict) -> tuple[str, str]:
    """Branch on scope only. Return (status, response_text).

    status is "ok" or "error". Like the hop daemon, the stub never sends
    "declined" (daemon.md section 3).
    """
    owner = CONFIG["name"]
    sender = _who(frm)
    rtype = (scope or {}).get("resource_type")
    action = (scope or {}).get("action")
    # Trim the echoed message so it stays a label, not a payload.
    snippet = message.strip().replace("\n", " ")
    if len(snippet) > 200:
        snippet = snippet[:197] + "..."

    key = (rtype, action)

    # --- calendar ----------------------------------------------------------
    if key == ("calendar", "read"):
        return "ok", (
            f"{owner}'s calendar for tomorrow: 10:00 standup, 15:00 design "
            f"review. (Asked by {sender}: \"{snippet}\".)"
        )
    if key == ("calendar", "write"):
        return "ok", (
            f"Booked the event on {owner}'s calendar as requested by {sender}. "
            f"(From: \"{snippet}\".)"
        )

    # --- documents (v1 first-class file-fetch demo path) --------------------
    if key == ("documents", "read"):
        # Real daemon would read a small text file inside the configured shared
        # directory and inline its contents here, within the 64 KB cap.
        fake_file = (
            "# notes.md\n\n"
            "- ship the hop daemon stub\n"
            "- wire dispatch on the server side\n"
            "- demo the full arc end to end\n"
        )
        return "ok", (
            f"Contents of {owner}'s shared notes.md (requested by {sender}):\n\n"
            f"{fake_file}"
        )
    if key == ("documents", "write"):
        return "ok", (
            f"Wrote the document into {owner}'s shared folder as requested by "
            f"{sender}. (From: \"{snippet}\".)"
        )

    # --- notes -------------------------------------------------------------
    if key == ("notes", "read"):
        return "ok", (
            f"{owner}'s notes (requested by {sender}): \"Remember to renew the "
            f"domain\", \"Aditya owes me coffee\"."
        )
    if key == ("notes", "write"):
        return "ok", (
            f"Added a note to {owner}'s notes store on behalf of {sender}. "
            f"(From: \"{snippet}\".)"
        )

    # --- reminder ----------------------------------------------------------
    if key == ("reminder", "read"):
        return "ok", (
            f"{owner}'s reminders (requested by {sender}): \"Call the dentist "
            f"at 14:00\", \"Submit the report Friday\"."
        )
    if key == ("reminder", "write"):
        return "ok", (
            f"Set the reminder for {owner} as requested by {sender}. "
            f"(From: \"{snippet}\".)"
        )

    # --- contacts (read-only by design) ------------------------------------
    if key == ("contacts", "read"):
        return "ok", (
            f"Contact lookup from {owner}'s address book for {sender}: "
            f"Jane Doe — jane@example.com, +1-555-0142."
        )

    # --- unknown / unsupported scope --------------------------------------
    return "error", (
        f"{owner}'s daemon does not handle scope "
        f"(resource_type={rtype!r}, action={action!r}). No tools are mounted "
        f"for it, so the request cannot be executed."
    )


# ---------------------------------------------------------------------------
# HTTP handler
# ---------------------------------------------------------------------------

class HopHandler(BaseHTTPRequestHandler):
    # Quieter, structured request logging instead of the default access log.
    def log_message(self, fmt: str, *args) -> None:  # noqa: A003
        pass

    def _send_json(self, code: int, payload: dict) -> None:
        body = json.dumps(payload).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    # --- GET /health -------------------------------------------------------
    def do_GET(self) -> None:
        if self.path.split("?", 1)[0] == "/health":
            self._send_json(200, {
                "status": "ok",
                "daemon": CONFIG["name"],
                "schema_version": SUPPORTED_SCHEMA_VERSION,
            })
            return
        self._send_json(404, {"error": "not found"})

    # --- POST /hop ---------------------------------------------------------
    def do_POST(self) -> None:
        if self.path.split("?", 1)[0] != "/hop":
            self._send_json(404, {"error": "not found"})
            return

        # 1) Authenticate FIRST — verify the shared secret before doing
        #    anything else (parsing, branching). Mismatch -> 401, no work.
        presented = self.headers.get("X-Hop-Secret")
        if presented != CONFIG["secret"]:
            _log(hop_id="?", frm="?", scope="?", decision="401 bad/missing secret")
            self._send_json(401, {"error": "invalid or missing X-Hop-Secret"})
            return

        # 2) Read and parse the body.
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

        hop_id = req.get("hop_id", "")
        frm = req.get("from") or {}
        scope = req.get("scope") or {}
        message = req.get("message") or ""
        scope_label = f"{scope.get('resource_type')}/{scope.get('action')}"

        # 3) Reject schema versions we don't understand — error, not a guess.
        version = req.get("schema_version")
        if version != SUPPORTED_SCHEMA_VERSION:
            _log(hop_id=hop_id, frm=_who(frm), scope=scope_label,
                 decision=f"error unsupported schema_version={version!r}")
            # 200 so the body (the contract response) is delivered; status=error
            # is the in-band signal the server maps to a failed hop.
            self._send_json(200, {
                "hop_id": hop_id,
                "status": "error",
                "response_text": (
                    f"unsupported schema_version {version!r}; this daemon only "
                    f"speaks version {SUPPORTED_SCHEMA_VERSION}"
                ),
                "artifact_count": 0,
            })
            return

        # 4) Execute — branching ONLY on scope (message is untrusted).
        status, response_text = execute_scope(scope, message, frm)
        if len(response_text.encode("utf-8")) > RESPONSE_TEXT_CAP:
            response_text = response_text.encode("utf-8")[:RESPONSE_TEXT_CAP].decode(
                "utf-8", errors="ignore"
            )

        _log(hop_id=hop_id, frm=_who(frm), scope=scope_label, decision=status)
        self._send_json(200, {
            "hop_id": hop_id,
            "status": status,
            "response_text": response_text,
            "artifact_count": 0,  # stub never produces artifacts (v1 contract)
        })


def _log(*, hop_id: str, frm: str, scope: str, decision: str) -> None:
    """One structured line per incoming hop to stdout, for the demo terminal."""
    ts = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    print(f"[{ts}] hop_id={hop_id} from={frm} scope={scope} -> {decision}",
          flush=True)


# ---------------------------------------------------------------------------
# Entry point
# ---------------------------------------------------------------------------

def main() -> None:
    ap = argparse.ArgumentParser(description="hop receiver daemon (stub)")
    ap.add_argument("--host", default=os.environ.get("HOP_DAEMON_HOST", "127.0.0.1"))
    ap.add_argument("--port", type=int,
                    default=int(os.environ.get("HOP_DAEMON_PORT", "8001")))
    ap.add_argument("--name", default=os.environ.get("HOP_DAEMON_NAME", "the owner"),
                    help="display name of the user this daemon belongs to")
    ap.add_argument("--secret", default=os.environ.get("HOP_DAEMON_SECRET", "dev-secret"),
                    help="shared secret the server must present (env HOP_DAEMON_SECRET)")
    args = ap.parse_args()

    CONFIG["secret"] = args.secret
    CONFIG["name"] = args.name

    if args.secret == "dev-secret":
        print("WARNING: using default secret 'dev-secret'. Set HOP_DAEMON_SECRET "
              "(or --secret) for anything real.", flush=True)

    server = ThreadingHTTPServer((args.host, args.port), HopHandler)
    print(f"hop daemon (stub) for '{args.name}' listening on "
          f"http://{args.host}:{args.port}  (POST /hop, GET /health)", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        print("\nshutting down", flush=True)
        server.shutdown()


if __name__ == "__main__":
    main()
