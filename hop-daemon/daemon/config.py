"""Configuration: env vars (overridable by CLI flags) + backend paths.

Extends the stub's secret/host/port/name model with backend roots, the
execution model id, the per-hop claude timeout, and a per-scope enable set.

Registration (default): on startup the daemon logs in as its owner and
registers its endpoint with the hop server, receiving the secret automatically
(see daemon/register.py). --no-register skips that and uses --secret instead
(the old manual-secret mode).

Env vars (CLI flag in parentheses):
    HOP_SERVER_URL      (--server-url) hop server base URL to register against.
                                    Default http://127.0.0.1:3000.
    HOP_TRANSPORT       (--transport) "pull" (default) = outbound long-poll —
                                    no ports opened, works behind NAT and with
                                    hosted brokers. "push" = listen on
                                    host:port and advertise an endpoint URL
                                    (LAN demos, public hosts).
    HOP_ADVERTISE_URL   (--advertise-url) push only: URL advertised to the
                                    server as this daemon's endpoint. Empty
                                    (default) = auto http://<LAN IP>:<port>;
                                    set a public host / tunnel URL and it wins
                                    verbatim.
    HOP_USERNAME        (--username) owner's hop username. Prompted if unset.
                                    Password is never a flag — getpass prompt, or
                                    HOP_PASSWORD env for scripted demos.
    HOP_DAEMON_SECRET   (--secret)  manual shared secret; used only with
                                    --no-register.
    HOP_DAEMON_HOST     (--host)    bind address. Default 0.0.0.0 so the
                                    advertised LAN IP is reachable over wifi.
    HOP_DAEMON_PORT     (--port)    listen port. Default 8001.
    HOP_DAEMON_NAME     (--name)    display name of the owner. Default "the owner".
    HOP_DATA_DIR        (--data-dir) base dir for file-backed stores, used for
                                    any scope with no --dir of its own. Default
                                    ./hop_data. Subdirs: docs/ notes/
                                    reminders/ contacts/.
    HOP_SCOPE_DIRS      (--dir)     per-scope folders the owner actually uses:
                                    repeat --dir TYPE=PATH (e.g.
                                    --dir documents=~/Documents/work --dir
                                    documents=~/specs --dir notes=~/notes). The
                                    env form is a JSON object
                                    {"documents": ["~/Documents/work"]}. A scope
                                    with no entry falls back to its data-dir
                                    subdir, so old configs keep working.
    HOP_DOCS_DIR        (--docs-dir) alias for --dir documents=… (kept for
                                    compatibility).
    HOP_DAEMON_MODEL    (--model)   model id for claude -p. Default
                                    claude-sonnet-4-6 (pinned for determinism).
    HOP_CLAUDE_BIN      (--claude-bin) path to the claude CLI. Default "claude".
    HOP_CLAUDE_TIMEOUT  (--claude-timeout) per-hop seconds. Default 100 (< the
                                    server's 120s dispatch timeout).
    HOP_ENABLED_SCOPES  (--scopes) comma list of "rtype/action" to enable. Not
                                    set = all implemented scopes. Set but
                                    empty = none. A disabled scope registers
                                    no handler = not executable.

All timestamps in this project are UTC.
"""

from __future__ import annotations

import argparse
import json
import os
from dataclasses import dataclass

DEFAULT_MODEL = "claude-sonnet-4-6"

# File-backed resource type -> the data_dir subdirectory used when the owner
# named no folder of their own. This is the pre-folders behaviour, kept as the
# fallback so existing ~/.hop/config.json files need no migration.
DEFAULT_SUBDIRS = {
    "documents": "docs",
    "notes": "notes",
    "reminder": "reminders",
    "contacts": "contacts",
}


def _abs(path: str) -> str:
    return os.path.abspath(os.path.expanduser(path))


@dataclass
class Config:
    secret: str
    host: str
    port: int
    name: str
    server_url: str
    transport: str  # "pull" (outbound long-poll, default) | "push" (listen + advertise)
    advertise_url: str
    username: str
    register: bool
    # Folders each file-backed scope may touch, e.g.
    # {"documents": ["/Users/x/Documents/work"], "notes": ["/Users/x/notes"]}.
    # Always populated for every file-backed type (data_dir subdir by default),
    # so handlers can index it without a fallback of their own.
    scope_dirs: dict[str, list[str]]
    model: str
    claude_bin: str
    claude_timeout: float
    enabled_scopes: frozenset[str] | None  # None => all implemented scopes; empty => none
    engine: str  # "claude-code" (headless, scoped) | "webhook" (forward to an agent)
    agent_url: str  # webhook engine: the external agent's trigger URL
    agent_secret: str  # webhook engine: shared secret sent as X-Hop-Secret

    def scope_enabled(self, resource_type: str, action: str) -> bool:
        if self.enabled_scopes is None:
            return True
        return f"{resource_type}/{action}" in self.enabled_scopes

    def dirs_for(self, resource_type: str) -> list[str]:
        """Folders this scope may read/write. Never empty for a file-backed type."""
        return self.scope_dirs.get(resource_type, [])


def _resolve_scope_dirs(args, data_dir: str, env_json: str | None) -> dict[str, list[str]]:
    """Merge the folder sources into one {resource_type: [abs dirs]} map.

    Precedence, lowest first: the data_dir subdirectory (the pre-folders
    default), HOP_SCOPE_DIRS, --docs-dir (documents only), --dir. Explicit
    folders REPLACE the default for that type rather than adding to it — a
    receiver who named ~/Documents/work does not also want ~/.hop/data/docs
    silently readable. Order is preserved and duplicates dropped; the first
    entry is the write target (see handlers/files.py).
    """
    named: dict[str, list[str]] = {}

    def add(rtype: str, path: str) -> None:
        rtype = rtype.strip()
        path = path.strip()
        if not rtype or not path:
            return
        entry = _abs(path)
        bucket = named.setdefault(rtype, [])
        if entry not in bucket:
            bucket.append(entry)

    if env_json:
        try:
            parsed = json.loads(env_json)
        except json.JSONDecodeError:
            parsed = {}
        if isinstance(parsed, dict):
            for rtype, paths in parsed.items():
                for path in ([paths] if isinstance(paths, str) else paths or []):
                    if isinstance(path, str):
                        add(rtype, path)

    if getattr(args, "docs_dir", None):
        add("documents", args.docs_dir)

    for item in getattr(args, "dir", None) or []:
        rtype, sep, path = item.partition("=")
        if not sep:
            raise SystemExit(f"--dir expects TYPE=PATH, got {item!r}")
        if rtype.strip() not in DEFAULT_SUBDIRS:
            raise SystemExit(
                f"--dir: unknown scope {rtype.strip()!r} "
                f"(one of {', '.join(sorted(DEFAULT_SUBDIRS))})")
        add(rtype, path)

    # Every file-backed type ends up present, so handlers never branch on absence.
    return {
        rtype: named.get(rtype) or [os.path.join(data_dir, sub)]
        for rtype, sub in DEFAULT_SUBDIRS.items()
    }


def load_config(argv: list[str] | None = None) -> Config:
    env = os.environ.get
    ap = argparse.ArgumentParser(description="hop receiver daemon (v1)")
    ap.add_argument("--host", default=env("HOP_DAEMON_HOST", "0.0.0.0"))
    ap.add_argument("--port", type=int, default=int(env("HOP_DAEMON_PORT", "8001")))
    ap.add_argument("--name", default=env("HOP_DAEMON_NAME", "the owner"))
    ap.add_argument("--server-url", default=env("HOP_SERVER_URL", "http://127.0.0.1:3000"))
    ap.add_argument("--transport", default=env("HOP_TRANSPORT", "pull"),
                    choices=["pull", "push"])
    ap.add_argument("--advertise-url", default=env("HOP_ADVERTISE_URL", ""))
    ap.add_argument("--username", default=env("HOP_USERNAME", ""))
    ap.add_argument("--no-register", action="store_true",
                    help="skip server registration; use --secret (HOP_DAEMON_SECRET) instead")
    ap.add_argument("--secret", default=env("HOP_DAEMON_SECRET", "dev-secret"))
    ap.add_argument("--data-dir", default=env("HOP_DATA_DIR", "./hop_data"))
    ap.add_argument("--dir", action="append", default=[], metavar="TYPE=PATH",
                    help="folder a file scope may use; repeatable "
                         "(--dir documents=~/Documents/work)")
    ap.add_argument("--docs-dir", default=env("HOP_DOCS_DIR"))
    ap.add_argument("--model", default=env("HOP_DAEMON_MODEL", DEFAULT_MODEL))
    ap.add_argument("--claude-bin", default=env("HOP_CLAUDE_BIN", "claude"))
    ap.add_argument(
        "--claude-timeout",
        type=float,
        default=float(env("HOP_CLAUDE_TIMEOUT", "100")),
    )
    ap.add_argument("--scopes", default=env("HOP_ENABLED_SCOPES"))
    ap.add_argument("--engine", default=env("HOP_ENGINE", "claude-code"),
                    choices=["claude-code", "webhook"])
    ap.add_argument("--agent-url", default=env("HOP_AGENT_URL", ""))
    ap.add_argument("--agent-secret", default=env("HOP_AGENT_SECRET", ""))
    args = ap.parse_args(argv)

    data_dir = _abs(args.data_dir)
    scope_dirs = _resolve_scope_dirs(args, data_dir, env("HOP_SCOPE_DIRS"))

    # Display name: an explicit --name/HOP_DAEMON_NAME wins; otherwise the hop
    # username is a far better identity than the "the owner" placeholder — it
    # names the daemon in banners and, critically, in scoped agent prompts
    # (a mismatched owner name sends the agent hunting for e.g. a calendar
    # literally called "the owner"'s counterpart).
    name = args.name
    if name == "the owner" and args.username:
        name = args.username

    # Not set (no flag, no env) => every implemented scope. Set but empty =>
    # none: an owner who picked nothing at `hop init` shares nothing.
    enabled = (
        None if args.scopes is None
        else frozenset(s.strip() for s in args.scopes.split(",") if s.strip())
    )

    return Config(
        secret=args.secret,
        host=args.host,
        port=args.port,
        name=name,
        server_url=args.server_url.rstrip("/"),
        transport=args.transport,
        advertise_url=args.advertise_url,
        username=args.username,
        register=not args.no_register,
        scope_dirs=scope_dirs,
        model=args.model,
        claude_bin=args.claude_bin,
        claude_timeout=args.claude_timeout,
        enabled_scopes=enabled,
        engine=args.engine,
        agent_url=args.agent_url,
        agent_secret=args.agent_secret,
    )
