"""`hop` command — the installable CLI entry point.

Subcommands:
    hop init     wizard → register (password asked ONCE, secret persisted) →
                 background service (default) or foreground serve
    hop run      serve in the foreground from ~/.hop/config.json (debug mode —
                 no password prompt when the secret is stored)
    hop start    install + start the background service (LaunchAgent / systemd)
    hop stop     stop the background service and remove it
    hop status   service state + config summary + recent log lines
    hop logs     show the daemon log (-f follows, -n N lines)
    hop version  print the version
    hop help     show this help

With no arguments, `hop` runs (if a saved config exists) or inits (if not).

Signing in at `hop init` goes through the BROWSER by default (daemon/device.py):
the CLI prints a short code, you approve it wherever you're already signed in,
and no password is ever typed here. That is not a convenience — an account
created with Google has no password at all, so the old prompt could never
onboard one. `hop init --password` forces the classic prompt, and a broker too
old to know the device endpoints falls back to it automatically.

Either way the issued secret is persisted in ~/.hop/config.json (chmod 600) so
the background service — which has no TTY — connects silently. Re-running
`hop init` re-registers (rotating the secret); a broker 401 means exactly that.
"""

from __future__ import annotations

import getpass
import json
import os
import re
import sys
import time
import urllib.error
import urllib.request

from . import onboard
from .config import DEFAULT_MODEL
from .server import main as serve_main

VERSION = "1.0.0"


def config_to_argv(cfg: dict) -> list[str]:
    """Translate a saved config dict into daemon (server.main) CLI flags."""
    argv = [
        "--name", cfg["username"],
        "--username", cfg["username"],
        "--server-url", cfg["server_url"],
        "--transport", cfg.get("transport", "pull"),
        "--model", cfg.get("model", DEFAULT_MODEL),
        "--engine", cfg.get("engine", "claude-code"),
    ]
    # A stored secret (persisted at `hop init` registration) means serve
    # silently — no password prompt, no secret rotation on every start.
    if cfg.get("secret"):
        argv += ["--no-register", "--secret", cfg["secret"]]
    # An empty list is passed on too: the owner picked nothing, so the daemon
    # serves no scope. Only a config with no "scopes" serves them all.
    if cfg.get("scopes") is not None:
        argv += ["--scopes", ",".join(cfg["scopes"])]
    if cfg.get("data_dir"):
        argv += ["--data-dir", cfg["data_dir"]]
    # Per-scope folders the owner named at `hop init`. Absent for configs
    # written before folders existed — those fall back to data_dir subdirs.
    for rtype, paths in (cfg.get("dirs") or {}).items():
        for path in paths:
            argv += ["--dir", f"{rtype}={path}"]
    if cfg.get("engine") == "webhook":
        argv += ["--agent-url", cfg.get("agent_url", "")]
        if cfg.get("agent_secret"):
            argv += ["--agent-secret", cfg["agent_secret"]]
    return argv


def _serve(cfg: dict) -> int:
    # Hands off to the daemon: register with the broker (asks for the password),
    # then serve_forever(). Does not return under normal operation.
    serve_main(config_to_argv(cfg))
    return 0


def _password_token(cfg: dict) -> str:
    """The classic path: one password prompt -> a session token."""
    from .register import login_with_password

    password = os.environ.get("HOP_PASSWORD") or getpass.getpass("  hop password: ")
    try:
        return login_with_password(cfg["server_url"], cfg["username"], password)
    except RuntimeError as exc:
        raise SystemExit(f"sign-in failed: {exc}")


def _device_token(cfg: dict) -> str | None:
    """Sign in through the browser: print a code, wait for the human to approve
    it, come back with a session token.

    The default because it is the only path a Google account HAS — those
    accounts are passwordless by construction, so there is nothing to type.
    Returns None when this broker is too old to know the endpoints (the caller
    falls back to the password prompt) — every other failure exits, loudly.
    """
    from . import device

    try:
        start = device.start_device_login(cfg["server_url"])
    except device.DeviceFlowUnsupported:
        onboard.info("this broker doesn't support browser sign-in yet — "
                     "using the password prompt instead.")
        return None
    except device.DeviceFlowError as exc:
        raise SystemExit(f"sign-in failed: {exc}")

    code, url = start["user_code"], start.get("verify_url", "")
    print()
    print(f"  {onboard.BOLD}Approve this machine in your browser{onboard.RESET}")
    print(f"    1. open  {onboard.CYAN}{url}{onboard.RESET}")
    print(f"    2. check the code matches  {onboard.BOLD}{onboard.GOLD}{code}{onboard.RESET}")
    print(f"    3. click {onboard.BOLD}Approve this device{onboard.RESET}")
    print(f"  {onboard.GREY}sign in there however you normally do — password or Google. "
          f"this terminal never sees either.{onboard.RESET}")
    if url and device.open_browser(url):
        onboard.info("opened your browser.")
    print()

    last = [""]

    def on_wait(msg: str) -> None:
        # One live line, not a wall of dots.
        if msg != last[0]:
            print(f"  {onboard.GREY}{msg}{onboard.RESET}", flush=True)
            last[0] = msg

    try:
        session = device.poll_device_login(
            cfg["server_url"], code, start["device_secret"],
            interval=start.get("interval") or device.DEFAULT_INTERVAL,
            expires_in=start.get("expires_in") or device.DEFAULT_EXPIRES_IN,
            on_wait=on_wait,
        )
    except KeyboardInterrupt:
        # Ctrl-C is "this isn't working", not "quit" — offer the other door.
        print()
        onboard.warn("stopped waiting for the browser.")
        if onboard.confirm("sign in with a password instead?", True):
            return None
        raise SystemExit("aborted — nothing was written.")
    except device.DeviceFlowError as exc:
        onboard.bad(str(exc))
        if onboard.confirm("sign in with a password instead?", False):
            return None
        raise SystemExit("sign-in failed — nothing was written.")

    username = (session.get("username") or "").strip()
    if username:
        if cfg.get("username") and cfg["username"].lower() != username.lower():
            # The approved account is authoritative — the daemon polls as this
            # username, so a mismatch here would 401 forever.
            onboard.warn(f"approved as '{username}', not '{cfg['username']}' — "
                         "using the account that approved it.")
        cfg["username"] = username
    onboard.ok(f"signed in as {username or 'you'} — no password typed.")
    return session["token"]


def _register_and_store(cfg: dict, use_password: bool = False) -> str | None:
    """Sign in (browser device flow by default, password with --password or as
    the fallback), register with the broker NOW, persist the issued secret into
    the saved config (chmod 600), and return the session JWT (used to mint the
    sender key and to watch for the first poll). Exits via SystemExit on
    failure."""
    from .register import register_daemon

    token = None if use_password else _device_token(cfg)
    if token is None:
        token = _password_token(cfg)

    print(f"  registering with {cfg['server_url']} as '{cfg['username']}' "
          f"(transport pull — outbound only, no ports opened) …")
    try:
        secret = register_daemon(
            cfg["server_url"], token, "", cfg.get("transport", "pull"))
    except RuntimeError as exc:
        raise SystemExit(f"registration failed: {exc}")
    cfg["secret"] = secret
    onboard.save_config(cfg)
    onboard.ok("registered — secret stored in ~/.hop/config.json (0600).")
    return token


# The env var Codex reads the sender key from. Codex's MCP config takes the
# NAME of a variable (--bearer-token-env-var), never the value — so the key
# lives in ~/.hop/sender.env (0600) and the shell profile sources it.
SENDER_ENV_VAR = "HOP_API_KEY"
SENDER_ENV_FILE = os.path.join(onboard.HOP_HOME, "sender.env")
_PROFILE_BEGIN = "# >>> hop sender key >>>"
_PROFILE_END = "# <<< hop sender key <<<"


def _sender_add_args(claude_bin: str, server_url: str, key: str) -> list[str]:
    """The exact `claude mcp add` invocation for the sender half: hop's remote
    MCP server in the USER scope (global — every project), authenticated by a
    per-user hop_ API key."""
    return [claude_bin, "mcp", "add", "--transport", "http", "--scope", "user",
            "hop", f"{server_url}/mcp", "--header", f"Authorization: Bearer {key}"]


def _codex_add_args(codex_bin: str, server_url: str) -> list[str]:
    """The `codex mcp add` invocation. Codex has no --header for HTTP servers;
    it reads the bearer token from an environment variable at run time, so the
    key itself never enters ~/.codex/config.toml. (Codex also supports OAuth
    via `codex mcp login` — hop is a full AS/RS — but that needs a browser
    round-trip, so the key path is what onboarding automates.)"""
    return [codex_bin, "mcp", "add", "hop", "--url", f"{server_url}/mcp",
            "--bearer-token-env-var", SENDER_ENV_VAR]


def _shell_profile() -> str | None:
    """The login profile to source ~/.hop/sender.env from, per $SHELL.
    None for shells we don't know how to write (fish et al) — the caller
    prints the manual line instead."""
    shell = os.path.basename(os.environ.get("SHELL", ""))
    home = os.path.expanduser("~")
    if shell == "zsh":
        return os.path.join(home, ".zshrc")
    if shell == "bash":
        bash_profile = os.path.join(home, ".bash_profile")
        return bash_profile if os.path.exists(bash_profile) else os.path.join(home, ".bashrc")
    return None


def _write_sender_env(key: str) -> str | None:
    """Persist the sender key for Codex: the secret goes to ~/.hop/sender.env
    at 0600 (never into the shell profile itself, which is world-readable),
    and the profile gets a marked one-line source. Idempotent — re-running
    replaces the block. Returns the profile path, or None when we couldn't
    wire it automatically."""
    os.makedirs(onboard.HOP_HOME, exist_ok=True)
    with open(SENDER_ENV_FILE, "w") as f:
        f.write(f'export {SENDER_ENV_VAR}="{key}"\n')
    os.chmod(SENDER_ENV_FILE, 0o600)

    profile = _shell_profile()
    if not profile:
        return None
    block = (f"{_PROFILE_BEGIN}\n"
             f'[ -f "{SENDER_ENV_FILE}" ] && . "{SENDER_ENV_FILE}"\n'
             f"{_PROFILE_END}\n")
    try:
        existing = ""
        if os.path.exists(profile):
            with open(profile) as f:
                existing = f.read()
        if _PROFILE_BEGIN in existing:
            head, _, rest = existing.partition(_PROFILE_BEGIN)
            _, _, tail = rest.partition(_PROFILE_END)
            existing = head + tail.lstrip("\n")
        if existing and not existing.endswith("\n"):
            existing += "\n"
        with open(profile, "w") as f:
            f.write(existing + block)
        return profile
    except OSError:
        return None


def _mint_sender_key(server: str, token: str) -> str:
    """Mint one hop_ API key with the registration JWT — the same password the
    user already typed, no second auth. Raises on failure."""
    req = urllib.request.Request(
        f"{server}/api/v1/keys",
        data=json.dumps({"label": "sender (hop init)"}).encode("utf-8"),
        method="POST",
        headers={"Authorization": f"Bearer {token}", "Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=15) as resp:
        key = json.loads(resp.read().decode("utf-8")).get("key", "")
    # The key goes into a file the shell sources: take only the server's format.
    if not isinstance(key, str) or not re.fullmatch(r"hop_[0-9a-f]{64}", key):
        raise RuntimeError("broker returned no valid key")
    return key


def _wire_claude(claude_bin: str, server: str, key: str) -> tuple[bool, str]:
    import subprocess
    # Idempotent re-init: drop any previous hop entry, then add fresh.
    subprocess.run([claude_bin, "mcp", "remove", "--scope", "user", "hop"],
                   capture_output=True, text=True)
    res = subprocess.run(_sender_add_args(claude_bin, server, key),
                         capture_output=True, text=True)
    if res.returncode != 0:
        return False, (res.stderr or res.stdout).strip()[:200]
    return True, "global (--scope user), so it works in every project"


def _wire_codex(codex_bin: str, server: str, key: str) -> tuple[bool, str]:
    import subprocess
    subprocess.run([codex_bin, "mcp", "remove", "hop"], capture_output=True, text=True)
    res = subprocess.run(_codex_add_args(codex_bin, server),
                         capture_output=True, text=True)
    if res.returncode != 0:
        return False, (res.stderr or res.stdout).strip()[:200]
    profile = _write_sender_env(key)
    if profile:
        return True, f"key in {SENDER_ENV_FILE} (0600), sourced from {profile} — open a new shell"
    return True, (f"key in {SENDER_ENV_FILE} (0600) — add "
                  f'`. {SENDER_ENV_FILE}` to your shell profile')


# Sender clients we know how to wire, in report order.
_SENDER_CLIENTS = (
    ("Claude Code", "HOP_CLAUDE_BIN", "claude", _wire_claude),
    ("Codex", "HOP_CODEX_BIN", "codex", _wire_codex),
)


def _wire_senders(cfg: dict, token: str) -> None:
    """Connect every installed agent CLI as a SENDER — the other half of "one
    connection does both jobs". One key, minted with the registration JWT, is
    shared by all of them.

    Not a question: someone installing the receiver wants to hop as well, and an
    extra prompt only invites a "no" that leaves them half-connected. `hop init
    --no-sender` opts out. Best-effort throughout — every failure says so out
    loud and prints the manual command, and none of it blocks onboarding."""
    import shutil

    server = cfg["server_url"]
    found = [(name, shutil.which(os.environ.get(env, default)) or "", wire)
             for name, env, default, wire in _SENDER_CLIENTS]
    found = [(name, path, wire) for name, path, wire in found if path]
    if not found:
        # Silence here used to hide the whole sender half — say it out loud.
        onboard.warn("no agent CLI found on PATH (looked for: claude, codex) — "
                     "the receiver is connected, but nothing can SEND yet.")
        onboard.info("install one, then re-run `hop init`, or wire it by hand:")
        print(f"  claude mcp add --transport http --scope user hop {server}/mcp "
              f'--header "Authorization: Bearer <key from the dashboard>"')
        print(f"  codex  mcp add hop --url {server}/mcp "
              f"--bearer-token-env-var {SENDER_ENV_VAR}")
        return

    try:
        key = _mint_sender_key(server, token)
    except Exception as exc:  # noqa: BLE001 — onboarding must not die here
        onboard.warn(f"couldn't mint a sender key ({exc}) — mint one on the "
                     "dashboard and wire it manually:")
        print(f"  claude mcp add --transport http --scope user hop {server}/mcp "
              f'--header "Authorization: Bearer <key>"')
        return

    connected = []
    for name, path, wire in found:
        try:
            ok, detail = wire(path, server, key)
        except Exception as exc:  # noqa: BLE001
            ok, detail = False, f"{type(exc).__name__}: {exc}"
        if ok:
            connected.append(name)
            onboard.ok(f"{name} connected as a sender — {detail}")
        else:
            onboard.warn(f"{name}: wiring failed — {detail}")
    if connected:
        onboard.info('try "hey hop, ask …" in a new '
                     f'{connected[0].split()[0].lower()} session.')


def _wait_for_first_poll(server_url: str, token: str, timeout: float = 30.0) -> bool:
    """Watch GET /api/v1/daemon until last_seen is set (the service's first
    poll landed). Best-effort — False just means 'not seen yet'."""
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            req = urllib.request.Request(
                f"{server_url.rstrip('/')}/api/v1/daemon",
                headers={"Authorization": f"Bearer {token}"})
            with urllib.request.urlopen(req, timeout=10) as resp:
                data = json.loads(resp.read().decode("utf-8"))
            if data.get("last_seen"):
                return True
        except (urllib.error.URLError, OSError, ValueError):
            pass
        time.sleep(2.0)
    return False


def cmd_init(argv: list[str]) -> int:
    no_sender = "--no-sender" in argv
    # --password forces the classic prompt. Kept for scripted installs and for
    # anyone on a machine with no browser to approve from.
    use_password = "--password" in argv
    cfg = onboard.run_onboarding()
    if cfg is None:
        return 0

    # Push transport keeps the classic foreground flow (register-at-serve):
    # backgrounding is designed around the pull loop's stored secret.
    if cfg.get("transport", "pull") != "pull":
        onboard.save_config(cfg)
        print(f"  connecting to {cfg['server_url']} as {cfg['username']} …")
        return _serve(cfg)

    # Saves the config only once registering worked: a failed sign-in keeps
    # the old config and its still valid secret.
    token = _register_and_store(cfg, use_password=use_password)
    if token and not no_sender:
        _wire_senders(cfg, token)

    print()
    if onboard.confirm("run in the background and start at login?", True):
        from . import service
        try:
            print("  " + service.install())
        except RuntimeError as exc:
            onboard.warn(f"{exc}")
            onboard.warn("falling back to foreground — Ctrl-C stops it.")
            return _serve(cfg)
        if token and _wait_for_first_poll(cfg["server_url"], token):
            onboard.ok("connected ✓ — it'll keep running after you close this window.")
        else:
            onboard.warn("service started but no poll seen yet — `hop logs` to inspect.")
        print("  manage it with:  hop status · hop logs · hop stop")
        return 0

    print(f"  connecting to {cfg['server_url']} as {cfg['username']} …")
    return _serve(cfg)


def cmd_run(_argv: list[str]) -> int:
    cfg = onboard.load_saved_config()
    if cfg is None:
        print("no saved config found. run `hop init` first.", file=sys.stderr)
        return 1
    if not cfg.get("secret"):
        print("(config predates stored secrets — this will ask for your password and "
              "rotate the secret; re-run `hop init` once to fix that for good)")
    print(f"starting hop receiver for '{cfg['username']}' …")
    return _serve(cfg)


def cmd_start(_argv: list[str]) -> int:
    cfg = onboard.load_saved_config()
    if cfg is None:
        print("no saved config found. run `hop init` first.", file=sys.stderr)
        return 1
    if not cfg.get("secret"):
        print("config has no stored secret (it predates background mode) — "
              "re-run `hop init` once, then `hop start` works.", file=sys.stderr)
        return 1
    from . import service
    try:
        print(service.install())
    except RuntimeError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1
    print("manage it with:  hop status · hop logs · hop stop")
    return 0


def cmd_stop(_argv: list[str]) -> int:
    from . import service
    print(service.uninstall())
    return 0


def cmd_status(_argv: list[str]) -> int:
    from . import service
    running, line = service.status()
    dot = f"{onboard.GREEN}●{onboard.RESET}" if running else f"{onboard.RED}●{onboard.RESET}"
    print(f"{dot} {line}")
    cfg = onboard.load_saved_config() or {}
    if cfg:
        print(f"  broker    {cfg.get('server_url', '?')}")
        print(f"  username  {cfg.get('username', '?')}")
        print(f"  transport {cfg.get('transport', 'pull')}   engine {cfg.get('engine', '?')}")
        for rtype, paths in sorted((cfg.get("dirs") or {}).items()):
            print(f"  {rtype:<9} {', '.join(paths)}")
    print(f"  log       {service.LOG_PATH}")
    if os.path.isfile(service.LOG_PATH):
        print("  — recent log —")
        service.tail_log(5)
    return 0 if running else 1


def cmd_folders(argv: list[str]) -> int:
    """Show or change the folders each file scope may touch.

        hop folders                       list them
        hop folders add notes ~/notes     share one more
        hop folders remove notes ~/notes  stop sharing it

    The config is the source of truth and `hop run` re-reads it at start, so a
    change only needs the service bounced — never a reinstall.
    """
    from . import folders as F

    cfg = onboard.load_saved_config()
    if cfg is None:
        print("no saved config found. run `hop init` first.", file=sys.stderr)
        return 1
    dirs: dict = cfg.get("dirs") or {}

    def show() -> int:
        if not dirs:
            print("no per-scope folders set — using the hop data dir "
                  f"({cfg.get('data_dir', '?')}) for every file scope.")
            return 0
        for rtype, paths in sorted(dirs.items()):
            print(f"  {rtype:<10} {', '.join(paths)}")
        return 0

    if not argv:
        return show()

    action = argv[0]
    if action not in ("add", "remove") or len(argv) < 3:
        print("usage: hop folders [add|remove <scope> <path>]", file=sys.stderr)
        return 1
    rtype, raw = argv[1], argv[2]
    known = [rt for rt, _l, _s in onboard._FOLDER_SCOPES]
    if rtype not in known:
        print(f"unknown scope {rtype!r} (one of {', '.join(known)})", file=sys.stderr)
        return 1

    if action == "add":
        resolved, error, warning = F.validate(raw)
        if error:
            onboard.bad(f"{resolved or raw}: {error}")
            return 1
        if warning:
            onboard.warn(f"{resolved}: {warning}")
            if not onboard.confirm("share it anyway?", False):
                return 1
        bucket = dirs.setdefault(rtype, [])
        if resolved in bucket:
            onboard.info("already shared — nothing to do.")
            return 0
        bucket.append(resolved)
        onboard.ok(f"{rtype} += {resolved}")
    else:
        resolved = F.resolve(raw)
        bucket = dirs.get(rtype, [])
        if resolved not in bucket:
            onboard.warn(f"{rtype} isn't sharing {resolved} — nothing to do.")
            return 1
        bucket.remove(resolved)
        # An empty list would silently fall back to the data-dir default, which
        # is not what "remove the last folder" means. Drop the key instead and
        # say so: the scope keeps working, on hop's own folder.
        if not bucket:
            del dirs[rtype]
            onboard.warn(f"{rtype} has no folder of its own now — it falls back to "
                         f"{cfg.get('data_dir', '?')}/…")
        else:
            onboard.ok(f"{rtype} -= {resolved}")

    cfg["dirs"] = dirs
    onboard.save_config(cfg)
    onboard.ok(f"saved {onboard.CONFIG_PATH}")

    from . import service
    running, _ = service.status()
    if running:
        try:
            service.uninstall()
            print("  " + service.install())
            onboard.ok("background service restarted with the new folders.")
        except RuntimeError as exc:
            onboard.warn(f"couldn't restart the service ({exc}) — `hop stop && hop start`.")
    else:
        onboard.info("not running in the background — the change applies on next start.")
    return 0


def cmd_logs(argv: list[str]) -> int:
    from . import service
    follow = any(a in ("-f", "--follow") for a in argv)
    lines = 40
    for i, a in enumerate(argv):
        if a in ("-n", "--lines") and i + 1 < len(argv) and argv[i + 1].isdigit():
            lines = int(argv[i + 1])
    service.tail_log(lines, follow)
    return 0


def print_help() -> None:
    print(
        "hop — receiver daemon for the hop delegation broker\n\n"
        "usage: hop <command>\n\n"
        "commands:\n"
        "  init       set up this receiver (wizard), register, then run in the\n"
        "             background (default) or foreground. Signs in through your\n"
        "             browser — no password typed here.\n"
        "             --password  use the old password prompt instead\n"
        "             --no-sender skips wiring Claude Code as a sender\n"
        "  folders    show / add / remove the folders each file scope may touch\n"
        "  start      install + start the background service (login start, crash restart)\n"
        "  stop       stop the background service and remove it\n"
        "  status     service state + config summary + recent log lines\n"
        "  logs       show the daemon log (-f follows, -n N lines)\n"
        "  run        serve in the foreground (debug mode)\n"
        "  version    print the version\n"
        "  help       show this help\n\n"
        "with no command, hop runs if configured, otherwise it inits.\n"
    )


def main(argv: list[str] | None = None) -> int:
    argv = list(sys.argv[1:] if argv is None else argv)
    cmd = argv[0] if argv else ("run" if onboard.config_exists() else "init")
    rest = argv[1:]

    if cmd in ("-h", "--help", "help"):
        print_help()
        return 0
    if cmd in ("-V", "--version", "version"):
        print(f"hop-daemon {VERSION}")
        return 0
    if cmd == "init":
        return cmd_init(rest)
    if cmd in ("run", "serve"):
        return cmd_run(rest)
    if cmd == "folders":
        return cmd_folders(rest)
    if cmd == "start":
        return cmd_start(rest)
    if cmd == "stop":
        return cmd_stop(rest)
    if cmd == "status":
        return cmd_status(rest)
    if cmd == "logs":
        return cmd_logs(rest)

    print(f"unknown command: {cmd!r}\n", file=sys.stderr)
    print_help()
    return 2


if __name__ == "__main__":
    raise SystemExit(main())
