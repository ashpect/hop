"""Pull transport: the outbound long-poll loop (transport="pull").

Instead of listening on a port (push), the daemon dials OUT to the broker —
the answer to laptops behind NAT and to hosted brokers whose SSRF guard
rightly refuses LAN endpoints (docs/daemon.md §3.5):

    GET  {server}/api/v1/daemon/jobs?wait=50&asks=1   parked up to ~50s server-side
                                                      (wait=5&asks=0 while a card is up)
    POST {server}/api/v1/daemon/jobs/{id}/result      the answer (ok|declined|error)
    POST {server}/api/v1/daemon/requests/{id}/decide  the owner's answer to an ask

All three authenticate with the registration secret (X-Hop-User +
X-Hop-Secret), not a JWT, so a long-lived daemon never loses auth to token
expiry. A poll answers with a job or with an ask. A job is the push dispatch
body (schema_version, hop_id, from, scope, message), so execution goes
through the same `server.execute_hop_payload` path. An ask is
{"ask": {"request_id", "sender", "sender_name", "scope"}}: someone waits for
a grant. It carries no request, and nothing in it runs: the daemon shows the
card and posts the owner's answer. Stdlib urllib only.
"""

from __future__ import annotations

import http.client
import json
import random
import threading
import time
import urllib.error
import urllib.request

# Server parks up to this many seconds per poll; the socket timeout leaves
# slack on top so a full park never reads as a network error.
WAIT_SECONDS = 50
SOCKET_TIMEOUT = WAIT_SECONDS + 15
# A poll that takes no ask is kept this short, so the next ask's card comes
# within seconds of a card closing and not after a full park (seen: 40s).
CARD_WAIT_SECONDS = 5
BACKOFF_MAX = 30.0


def _request(url: str, *, username: str, secret: str, payload: dict | None = None,
             timeout: float = SOCKET_TIMEOUT):
    data = json.dumps(payload).encode("utf-8") if payload is not None else None
    req = urllib.request.Request(url, data=data, method="POST" if data else "GET")
    req.add_header("X-Hop-User", username)
    req.add_header("X-Hop-Secret", secret)
    if data:
        req.add_header("Content-Type", "application/json")
    return urllib.request.urlopen(req, timeout=timeout)


def post_result(server_url: str, username: str, secret: str, hop_id: str, reply: dict) -> None:
    """POST one job's result. A 409 means the broker already has an answer
    (janitor beat us, or a retried POST) — logged, never fatal."""
    url = f"{server_url}/api/v1/daemon/jobs/{hop_id}/result"
    body = {
        "status": reply.get("status", "error"),
        "response_text": reply.get("response_text", ""),
        "artifact_count": reply.get("artifact_count", 0),
    }
    try:
        with _request(url, username=username, secret=secret, payload=body, timeout=30):
            pass
    except urllib.error.HTTPError as exc:
        if exc.code == 409:
            print(f"result for hop {hop_id} was already recorded (409) — dropped", flush=True)
        else:
            print(f"result POST for hop {hop_id} failed: HTTP {exc.code}", flush=True)
    except (urllib.error.URLError, http.client.HTTPException, TimeoutError, OSError) as exc:
        # A dropped connection or a cut-off reply must not end the poll loop:
        # one line, and the broker's janitor bounds the hop from here.
        print(f"result POST for hop {hop_id} failed: {exc}", flush=True)


def post_decision(server_url: str, username: str, secret: str,
                  request_id: str, decision: str, ttl_hours: int | None) -> None:
    """POST the owner's answer to an ask, and print one line: what was sent,
    and whether the server took it (HTTP 200). Nothing runs after it: the
    sender sends the request again, and it comes as a job once a grant
    exists."""
    url = f"{server_url}/api/v1/daemon/requests/{request_id}/decide"
    body: dict = {"decision": decision}
    if ttl_hours is not None:
        body["ttl_hours"] = ttl_hours
    try:
        with _request(url, username=username, secret=secret, payload=body, timeout=15) as resp:
            status = resp.status
        outcome = ("the server took it" if status == 200
                   else f"the server did not take it (HTTP {status})")
    except urllib.error.HTTPError as exc:
        outcome = f"the server did not take it (HTTP {exc.code})"
    except (urllib.error.URLError, http.client.HTTPException, TimeoutError, OSError) as exc:
        # HTTPException: a reply that is not HTTP or is cut off (not an OSError).
        outcome = f"the server did not take it ({exc})"
    print(f"ask {request_id}: sent {json.dumps(body)}, {outcome}", flush=True)


def run_poll_loop(server_url: str, username: str, secret: str, execute,
                  dirs_for=None) -> None:
    """Poll → execute → post-result, forever. `execute` is
    server.execute_hop_payload — payload dict in, reply dict out. A poll
    answer with an "ask" is never a job: it shows the card, and nothing in
    it runs. `dirs_for(scope)` gives the folders a card names.

    Transient network errors back off exponentially (with jitter, capped at
    ~30s) and recover on the next success; so does a reply that is cut off or
    is not a JSON object. A 401 is fatal — the secret was rotated by a
    re-registration elsewhere, so this process can never win.
    """
    url = f"{server_url}/api/v1/daemon/jobs"
    backoff = 1.0
    while True:
        # The server hands each ask out once, so take one only when no card is
        # up: an ask held behind a card goes stale, or is lost on a restart.
        with _INFLIGHT_LOCK:
            query = f"wait={CARD_WAIT_SECONDS}&asks=0" if _INFLIGHT else f"wait={WAIT_SECONDS}&asks=1"
        try:
            with _request(f"{url}?{query}", username=username, secret=secret) as resp:
                if resp.status == 204:
                    backoff = 1.0
                    continue
                payload = json.loads(resp.read().decode("utf-8"))
                if not isinstance(payload, dict):
                    raise ValueError("the reply is not a JSON object")
        except urllib.error.HTTPError as exc:
            if exc.code == 204:  # some stacks surface 204 here
                backoff = 1.0
                continue
            if exc.code == 401:
                # Exit 0 deliberately: under launchd/systemd we restart only
                # on FAILURE, and a rotated secret can never win by retrying —
                # re-running `hop init` is the only fix. Exiting non-zero
                # would make the service manager thrash against a 401 forever.
                print("broker rejected this daemon's credentials (secret rotated?) — "
                      "re-run `hop init` to re-register.", flush=True)
                raise SystemExit(0)
            print(f"poll failed: HTTP {exc.code} — retrying in {backoff:.0f}s", flush=True)
            time.sleep(backoff + random.uniform(0, backoff / 2))
            backoff = min(backoff * 2, BACKOFF_MAX)
            continue
        except (urllib.error.URLError, http.client.HTTPException, ValueError,
                TimeoutError, OSError) as exc:
            # HTTPException: a reply cut off or not HTTP. ValueError: a body
            # that is not a JSON object, such as a proxy's or a portal's page.
            print(f"poll failed: {exc} — retrying in {backoff:.0f}s", flush=True)
            time.sleep(backoff + random.uniform(0, backoff / 2))
            backoff = min(backoff * 2, BACKOFF_MAX)
            continue

        backoff = 1.0

        # An ask is a notification, never a job: nothing in it runs. The card
        # can sit for minutes waiting on a human, so it runs on its own
        # thread, and the loop goes straight back to claiming jobs.
        if "ask" in payload:
            if isinstance(payload["ask"], dict):
                _spawn_ask_card(server_url, username, secret, payload["ask"], dirs_for)
            else:
                print("poll: an ask with no details was dropped", flush=True)
            continue

        reply = execute(payload)
        post_result(server_url, username, secret, payload.get("hop_id", ""), reply)


# One card on screen at a time (stacked cards land on top of each other in the
# same corner), and one card per ask: a copy of an ask whose card is up gets
# no second card.
_CARD_LOCK = threading.Lock()
_INFLIGHT: set[str] = set()
_INFLIGHT_LOCK = threading.Lock()


def _spawn_ask_card(server_url: str, username: str, secret: str,
                    ask: dict, dirs_for) -> None:
    request_id = ask.get("request_id", "")
    with _INFLIGHT_LOCK:
        if request_id and request_id in _INFLIGHT:
            print(f"card for ask {request_id} already showing: no second card", flush=True)
            return
        _INFLIGHT.add(request_id)

    def run() -> None:
        try:
            _handle_ask(server_url, username, secret, ask, dirs_for)
        finally:
            with _INFLIGHT_LOCK:
                _INFLIGHT.discard(request_id)

    threading.Thread(target=run, daemon=True,
                     name=f"hop-ask-{request_id or 'unknown'}").start()


def _handle_ask(server_url: str, username: str, secret: str,
                ask: dict, dirs_for) -> None:
    """Card → the owner's answer to the server, and nothing more.

    Approve and Deny are posted. No answer, a closed card, a timeout, or no
    way to show a card ("ignore") posts nothing: the ask still waits on the
    website. Nothing runs and no result is posted.
    """
    from .dialog import ask_approval
    request_id = ask.get("request_id", "")
    # Show the concrete folders the scope reaches, so "read your documents"
    # names a place rather than a category.
    dirs = dirs_for(ask.get("scope") or "") if dirs_for else None
    with _CARD_LOCK:
        decision, ttl_hours = ask_approval(ask, dirs)
    if decision == "ignore":
        print(f"ask {request_id}: no answer on the card, nothing sent "
              "(it still waits on the website)", flush=True)
        return
    post_decision(server_url, username, secret, request_id, decision, ttl_hours)
