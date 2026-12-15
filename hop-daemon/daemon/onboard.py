"""hop receiver — guided onboarding wizard (the `hop init` flow).

Pure standard library on purpose — installing the CLI must not depend on a
`pip install` of anything else succeeding. `run_onboarding()` walks the owner
through engine → identity → scopes (read/write per capability) and returns the
config dict. Saving it, connecting to the broker and serving are the CLI's job
(see daemon/cli.py): it saves only once sign-in worked, so a failed re-init
leaves the old config and its secret in place.
"""

from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys

HOP_HOME = os.environ.get("HOP_HOME", os.path.expanduser("~/.hop"))
CONFIG_PATH = os.path.join(HOP_HOME, "config.json")
DEFAULT_SERVER = "http://127.0.0.1:3000"
DEFAULT_MODEL = "claude-sonnet-4-6"
DEFAULT_DATA_DIR = os.path.join(HOP_HOME, "data")

# ---------------------------------------------------------------- styling ----

_USE_COLOR = sys.stdout.isatty() and os.environ.get("NO_COLOR") is None


def _c(code: str) -> str:
    return code if _USE_COLOR else ""


RESET = _c("\033[0m")
BOLD = _c("\033[1m")
DIM = _c("\033[2m")
CYAN = _c("\033[36m")
GOLD = _c("\033[33m")
GREEN = _c("\033[32m")
RED = _c("\033[31m")
GREY = _c("\033[90m")

_BOX_W = 46  # interior width


def _boxrow(segments: list[tuple[str, str]]) -> None:
    """Print one bordered row. segments = [(visible_text, color_prefix)]."""
    visible = "".join(s for s, _ in segments)
    pad = " " * max(0, _BOX_W - len(visible))
    inner = "".join(f"{col}{s}{RESET}" for s, col in segments) + pad
    print(f"  {BOLD}{CYAN}│{RESET}{inner}{BOLD}{CYAN}│{RESET}")


def banner() -> None:
    edge = "─" * _BOX_W
    print()
    print(f"  {BOLD}{CYAN}┌{edge}┐{RESET}")
    _boxrow([("  h o p", BOLD + CYAN), ("  ·  receiver setup", BOLD),
             ("          ", ""), ("hop init", DIM)])
    _boxrow([("  let other people's agents use your stuff", GREY)])
    _boxrow([("  — on your terms, scoped, and audited.", GREY)])
    print(f"  {BOLD}{CYAN}└{edge}┘{RESET}")
    print()


def step(n: int, total: int, title: str) -> None:
    print()
    print(f"  {BOLD}{GOLD}[{n}/{total}]{RESET}  {BOLD}{title}{RESET}")
    print(f"  {GREY}{'─' * 45}{RESET}")


def info(msg: str) -> None:
    print(f"  {GREY}{msg}{RESET}")


def ok(msg: str) -> None:
    print(f"  {GREEN}✓{RESET} {msg}")


def warn(msg: str) -> None:
    print(f"  {GOLD}!{RESET} {msg}")


def bad(msg: str) -> None:
    print(f"  {RED}✗{RESET} {msg}")


# --------------------------------------------------------------- prompts ----

def ask(prompt: str, default: str = "") -> str:
    hint = f" {DIM}[{default}]{RESET}" if default else ""
    try:
        raw = input(f"  {CYAN}?{RESET} {prompt}{hint} {GREY}›{RESET} ").strip()
    except (EOFError, KeyboardInterrupt):
        print("\n  aborted.")
        sys.exit(1)
    return raw or default


def confirm(prompt: str, default: bool = True) -> bool:
    d = "Y/n" if default else "y/N"
    raw = ask(f"{prompt} {DIM}({d}){RESET}", "").lower()
    if not raw:
        return default
    return raw in ("y", "yes")


def select(prompt: str, options: list[tuple[str, str, bool]], default_idx: int = 0) -> int:
    """Single-select numbered menu. options = [(label, hint, enabled)]."""
    print(f"  {CYAN}?{RESET} {prompt}")
    for i, (label, hint, enabled) in enumerate(options, 1):
        n = f"{GOLD}{i}{RESET}" if enabled else f"{GREY}{i}{RESET}"
        text = label if enabled else f"{GREY}{label}{RESET}"
        tail = f"  {GREY}{hint}{RESET}" if hint else ""
        print(f"      {n}. {text}{tail}")
    while True:
        raw = ask("choose", str(default_idx + 1))
        if raw.isdigit() and 1 <= int(raw) <= len(options):
            idx = int(raw) - 1
            if options[idx][2]:
                return idx
            warn("that option isn't available yet — pick another.")
        else:
            warn("enter one of the numbers above.")


def multiselect(prompt: str, items: list[tuple[str, str, bool]]) -> list[int]:
    """Checkbox multi-select. items = [(label, hint, preselected)].

    Toggle by typing space/comma-separated numbers; 'a' all, 'n' none,
    enter to accept the current selection.
    """
    selected = [pre for (_, _, pre) in items]
    print(f"  {CYAN}?{RESET} {prompt}")
    info("type numbers to toggle (e.g. 1 3 4), 'a' = all, 'n' = none, Enter = accept")
    while True:
        print()
        for i, (label, hint, _) in enumerate(items, 1):
            box = f"{GREEN}[x]{RESET}" if selected[i - 1] else f"{GREY}[ ]{RESET}"
            tail = f"  {GREY}{hint}{RESET}" if hint else ""
            print(f"      {box} {GOLD}{i}{RESET}. {label}{tail}")
        raw = ask("toggle / accept", "").lower().strip()
        if raw == "":
            return [i for i, s in enumerate(selected) if s]
        if raw == "a":
            selected = [True] * len(items)
            continue
        if raw == "n":
            selected = [False] * len(items)
            continue
        toks = raw.replace(",", " ").split()
        if all(t.isdigit() and 1 <= int(t) <= len(items) for t in toks) and toks:
            for t in toks:
                selected[int(t) - 1] = not selected[int(t) - 1]
        else:
            warn("enter numbers, 'a', 'n', or Enter.")


# ----------------------------------------------------------- the capabilities

# What the v1 daemon can actually back today (matches daemon/handlers/).
# (key, label, resource_type, connector_hint, supports_write)
CONNECTOR_CAPS = [
    ("calendar", "Calendar", "calendar", "calendar", True),
]
FILE_CAPS = [
    ("documents", "Documents", "documents", True),
    ("notes", "Notes", "notes", True),
    ("reminder", "Reminders", "reminder", True),
    ("contacts", "Contacts", "contacts", False),  # read-only by design
]


def detect_connectors(claude_bin: str) -> list[str]:
    """Best-effort list of Claude Code MCP connectors (display only)."""
    try:
        out = subprocess.run(
            [claude_bin, "mcp", "list"],
            capture_output=True, text=True, timeout=15,
        )
    except (FileNotFoundError, subprocess.TimeoutExpired):
        return []
    names = []
    for line in (out.stdout or "").splitlines():
        line = line.strip()
        if not line or ":" not in line:
            continue
        name = line.split(":", 1)[0].strip()
        if name and name.lower() not in ("checking", "no mcp servers"):
            names.append(name)
    return names


# --------------------------------------------------------------------- flow

def preflight() -> str:
    step(1, 5, "Preflight")
    py = f"{sys.version_info.major}.{sys.version_info.minor}"
    if sys.version_info >= (3, 10):
        ok(f"Python {py}")
    else:
        bad(f"Python {py} — 3.10+ required")
        sys.exit(1)
    claude_bin = os.environ.get("HOP_CLAUDE_BIN", "claude")
    path = shutil.which(claude_bin)
    if path:
        ok(f"Claude Code CLI  {DIM}({path}){RESET}")
    else:
        warn(f"`{claude_bin}` not found on PATH — the daemon needs it to run hops.")
        warn("install it later; you can still finish setup.")
    return claude_bin


def choose_engine() -> str:
    step(2, 5, "Execution engine")
    info("what runs an incoming hop?")
    print()
    idx = select(
        "engine",
        [
            ("Claude Code", "headless, tool-scoped per hop — best for the demo", True),
            ("Webhook agent", "forward to OpenClaw or any agent with a trigger URL", True),
            ("OpenAI Codex", "coming soon", False),
        ],
        default_idx=0,
    )
    return ["claude-code", "webhook", "codex"][idx]


def webhook_details() -> tuple[str, str]:
    info("hop POSTs the scoped instruction to your agent's trigger URL")
    info("(signed with X-Hop-Secret).")
    print()
    url = ask("agent webhook URL", os.environ.get("HOP_AGENT_URL", ""))
    while not url:
        warn("a URL is required for the webhook engine.")
        url = ask("agent webhook URL", "")
    secret = ask("shared secret (X-Hop-Secret)", os.environ.get("HOP_AGENT_SECRET", ""))
    return url, secret


def identify() -> tuple[str, str]:
    step(3, 5, "Identify to the broker")
    info("you'll approve this machine in your browser — no password typed here.")
    info("(the account that approves it is the account this daemon answers for.)")
    print()
    username = ask("your hop username", os.environ.get("HOP_USERNAME", ""))
    while not username:
        warn("a username is required (register one on the dashboard first).")
        username = ask("your hop username", "")
    server = ask("broker URL", os.environ.get("HOP_SERVER_URL", DEFAULT_SERVER))
    return username, server.rstrip("/")


def choose_capabilities(claude_bin: str, engine: str = "claude-code") -> tuple[list[str], str]:
    step(4, 5, "What to share")
    found = detect_connectors(claude_bin)
    if found:
        ok(f"detected Claude Code connectors: {', '.join(found)}")
    else:
        info("no CLI-configured connectors detected (claude.ai connectors are inherited at run time)")
    print()

    preset = select(
        "start from a preset",
        [
            ("Recommended", "read-only: Calendar, Documents, Notes", True),
            ("Everything available", "all capabilities, read + write", True),
            ("Custom", "pick each one yourself", True),
        ],
        default_idx=0,
    )

    caps = [(k, lbl, rt, w) for (k, lbl, rt, _h, w) in CONNECTOR_CAPS] + \
           [(k, lbl, rt, w) for (k, lbl, rt, w) in FILE_CAPS]

    if preset == 0:  # Recommended: read-only on the common three
        chosen = {"calendar": False, "documents": False, "notes": False}
    elif preset == 1:  # Everything available
        chosen = {k: w for (k, _l, _rt, w) in caps}
    else:  # Custom
        labels = [
            (lbl, f"{rt}" + ("  (read/write available)" if w else "  (read only)"), k in ("calendar", "documents", "notes"))
            for (k, lbl, rt, w) in caps
        ]
        picked = sorted(set(multiselect("enable which capabilities? (read access)", labels)))
        chosen = {caps[i][0]: False for i in picked}
        writable = [(caps[i][1], caps[i][2], False) for i in picked if caps[i][3]]
        if writable:
            print()
            write_idx = set(multiselect("grant WRITE on any of these? (default: read only)", writable))
            writable_keys = [caps[i][0] for i in picked if caps[i][3]]
            for j, key in enumerate(writable_keys):
                if j in write_idx:
                    chosen[key] = True

    # Build the --scopes list.
    by_key = {k: (rt, w) for (k, _l, rt, w) in caps}
    scopes: list[str] = []
    for key, write in chosen.items():
        rt = by_key[key][0]
        scopes.append(f"{rt}/read")
        if write and by_key[key][1]:
            scopes.append(f"{rt}/write")
    scopes = sorted(set(scopes))

    data_dir = DEFAULT_DATA_DIR
    # The local file store only applies to the Claude Code engine; a webhook agent
    # backs these scopes itself, so don't ask for a folder there.
    dirs: dict[str, list[str]] = {}
    if engine == "claude-code":
        dirs = choose_folders(scopes, data_dir)

    return scopes, data_dir, dirs


# Resource type -> (label, default subdir under the hop data dir). Mirrors
# config.DEFAULT_SUBDIRS; kept here so the wizard stays import-light.
_FOLDER_SCOPES = [
    ("documents", "Documents", "docs"),
    ("notes", "Notes", "notes"),
    ("reminder", "Reminders", "reminders"),
    ("contacts", "Contacts", "contacts"),
]


def choose_folders(scopes: list[str], data_dir: str) -> dict[str, list[str]]:
    """Ask which real folders back each enabled file scope.

    One question per capability, not one for all of them: the whole point of
    per-scope folders is that a `notes` request can't reach the documents
    folder. Enter accepts hop's own managed folder, so the fast path is still
    all-enters.
    """
    enabled = [(rt, label, sub) for rt, label, sub in _FOLDER_SCOPES
               if any(s.startswith(rt + "/") for s in scopes)]
    if not enabled:
        return {}

    print()
    info("each capability reads only the folder(s) you name here — nothing else.")
    dirs: dict[str, list[str]] = {}
    for rtype, label, sub in enabled:
        default = _abspath(os.path.join(data_dir, sub))
        chosen: list[str] = []
        while True:
            prompt = f"folder for {label}" if not chosen else f"another folder for {label}"
            raw = ask(prompt, default if not chosen else "")
            if not raw:
                break
            # Enter on the first question keeps hop's own managed folder, which
            # handlers create on demand — so it skips the exists check that a
            # folder the owner typed must pass.
            if _abspath(raw) == default:
                chosen.append(default)
                info(f"{label}: hop's own folder ({default})")
                break
            resolved = _accept_folder(raw)
            if resolved is None:
                continue  # rejected — ask the same question again
            if resolved not in chosen:
                chosen.append(resolved)
                ok(f"{label}: {resolved}")
            if not confirm(f"add another folder for {label}?", False):
                break
        dirs[rtype] = chosen or [default]
    return dirs


def _abspath(path: str) -> str:
    return os.path.abspath(os.path.expanduser(path))


def _accept_folder(raw: str) -> str | None:
    """Validate one typed folder; None means 'rejected, ask again'.

    Hard errors can't be overridden — every one of them is a mistake rather
    than a choice. Soft warnings are the owner's call.
    """
    from . import folders

    resolved, error, warning = folders.validate(raw)
    if error:
        bad(f"{resolved or raw}: {error}")
        return None
    if warning:
        warn(f"{resolved}: {warning}")
        if not confirm("share it anyway?", False):
            return None
    return resolved


def summarize(cfg: dict) -> None:
    step(5, 5, "Review")
    scopes = cfg["scopes"] or ["none: nothing is shared"]
    print(f"  {BOLD}engine{RESET}      {cfg['engine']}")
    if cfg.get("engine") == "webhook":
        print(f"  {BOLD}agent url{RESET}   {cfg.get('agent_url') or '(none)'}")
    print(f"  {BOLD}username{RESET}    {cfg['username']}")
    print(f"  {BOLD}broker{RESET}      {cfg['server_url']}")
    transport = cfg.get("transport", "pull")
    transport_hint = "outbound long-poll — no ports opened" if transport == "pull" \
        else "listens locally and advertises an endpoint"
    print(f"  {BOLD}connection{RESET}  {transport}  {GREY}({transport_hint}){RESET}")
    dirs = cfg.get("dirs") or {}
    if dirs:
        print(f"  {BOLD}folders{RESET}     ", end="")
        for i, (rtype, paths) in enumerate(sorted(dirs.items())):
            sep = "" if i == 0 else "\n              "
            print(f"{sep}{GREY}{rtype}{RESET}  {', '.join(paths)}", end="")
        print()
    else:
        print(f"  {BOLD}data dir{RESET}    {cfg['data_dir']}")
    print(f"  {BOLD}model{RESET}       {cfg['model']}")
    print(f"  {BOLD}scopes{RESET}      ", end="")
    for i, s in enumerate(scopes):
        col = GREEN if s.endswith("/read") else GOLD
        sep = "" if i == 0 else "\n              "
        print(f"{sep}{col}{s}{RESET}", end="")
    print()
    write_scopes = [s for s in cfg["scopes"] if s.endswith("/write")]
    if write_scopes:
        print()
        warn(f"WRITE granted on {len(write_scopes)} scope(s) — remote senders can change that data.")


# ------------------------------------------------------------- entry points

def config_exists() -> bool:
    return os.path.isfile(CONFIG_PATH)


def save_config(cfg: dict) -> None:
    """Write ~/.hop/config.json at mode 0600 — it may carry the registration
    secret (persisted at `hop init` so the background service never prompts)."""
    os.makedirs(HOP_HOME, exist_ok=True)
    with open(CONFIG_PATH, "w") as f:
        json.dump(cfg, f, indent=2)
    os.chmod(CONFIG_PATH, 0o600)


def load_saved_config() -> dict | None:
    try:
        with open(CONFIG_PATH) as f:
            return json.load(f)
    except (OSError, json.JSONDecodeError):
        return None


def run_onboarding() -> dict | None:
    """Walk the wizard and return the config (or None if the user declined).
    Writes nothing, and does NOT connect or serve: that's the CLI's job."""
    banner()
    claude_bin = preflight()
    engine = choose_engine()
    agent_url, agent_secret = ("", "")
    if engine == "webhook":
        agent_url, agent_secret = webhook_details()
    username, server = identify()
    scopes, data_dir, dirs = choose_capabilities(claude_bin, engine)

    cfg = {
        "engine": engine,
        "agent_url": agent_url,
        "agent_secret": agent_secret,
        "username": username,
        "server_url": server,
        # Outbound long-poll by default: no ports opened, works behind NAT
        # and with hosted brokers (whose SSRF guard refuses LAN endpoints).
        # Power users can flip to push via HOP_TRANSPORT/--transport.
        "transport": os.environ.get("HOP_TRANSPORT", "pull"),
        "scopes": scopes,
        "data_dir": data_dir,
        # Per-scope folders; empty for the webhook engine (the agent backs its
        # own stores). Absent in configs written before folders shipped, which
        # config.py handles by falling back to data_dir subdirs.
        "dirs": dirs,
        "model": os.environ.get("HOP_DAEMON_MODEL", DEFAULT_MODEL),
    }
    summarize(cfg)

    print()
    if not confirm("save this and connect?", True):
        print("  nothing written. re-run `hop init` anytime.")
        return None
    return cfg
