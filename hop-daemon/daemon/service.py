"""Background service management: run the daemon under the OS service manager.

"Laptop open ⇒ daemon up": a macOS LaunchAgent (~/Library/LaunchAgents/
me.hop.daemon.plist) or a systemd user unit (~/.config/systemd/user/
hop-daemon.service) runs `hop run` at login and restarts it on crash. A closed
lid is fine by design — the broker queues hops and fails them honestly
(docs/daemon.md §3.5); the service manager's job is only terminal-independence,
login start, and crash restart.

Prerequisite (done by `hop init`): the registration secret persisted in
~/.hop/config.json, so `hop run` connects with no password prompt — a service
has no TTY.

Notes baked into the units:
  * PATH is snapshotted at install time — launchd/systemd give services a
    minimal PATH, and the claude-code engine needs the `claude` CLI.
  * PYTHONUNBUFFERED=1 so prints land in the log as they happen.
  * KeepAlive/Restart only on FAILURE: a clean exit 0 (e.g. the broker
    rejected a rotated secret — re-init is the only fix) must not thrash.
  * HOP_HOME is propagated when overridden (tests, multi-profile setups).

Pure standard library, like the rest of the package.
"""

from __future__ import annotations

import os
import subprocess
import sys
import time
from xml.sax.saxutils import escape

HOP_HOME = os.environ.get("HOP_HOME", os.path.expanduser("~/.hop"))
LOG_DIR = os.path.join(HOP_HOME, "logs")
LOG_PATH = os.path.join(LOG_DIR, "daemon.log")

LAUNCHD_LABEL = "me.hop.daemon"
PLIST_PATH = os.path.expanduser(f"~/Library/LaunchAgents/{LAUNCHD_LABEL}.plist")
SYSTEMD_UNIT = "hop-daemon.service"
SYSTEMD_PATH = os.path.expanduser(f"~/.config/systemd/user/{SYSTEMD_UNIT}")


def hop_command() -> list[str]:
    """The command the service runs: the `hop` entry script next to this
    interpreter (venv/pipx layout), falling back to `python -m daemon.cli`."""
    exe = os.path.join(os.path.dirname(sys.executable), "hop")
    if os.path.isfile(exe):
        return [exe, "run"]
    return [sys.executable, "-m", "daemon.cli", "run"]


def _service_env() -> dict[str, str]:
    env = {"PATH": os.environ.get("PATH", "/usr/bin:/bin"), "PYTHONUNBUFFERED": "1"}
    if os.environ.get("HOP_HOME"):
        env["HOP_HOME"] = os.environ["HOP_HOME"]
    return env


def render_plist(cmd: list[str] | None = None) -> str:
    cmd = cmd or hop_command()
    args = "\n".join(f"    <string>{escape(a)}</string>" for a in cmd)
    envs = "\n".join(
        f"    <key>{escape(k)}</key><string>{escape(v)}</string>"
        for k, v in _service_env().items()
    )
    return f"""<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>{LAUNCHD_LABEL}</string>
  <key>ProgramArguments</key>
  <array>
{args}
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
  <key>ThrottleInterval</key><integer>15</integer>
  <key>StandardOutPath</key><string>{escape(LOG_PATH)}</string>
  <key>StandardErrorPath</key><string>{escape(LOG_PATH)}</string>
  <key>EnvironmentVariables</key>
  <dict>
{envs}
  </dict>
</dict>
</plist>
"""


def render_systemd_unit(cmd: list[str] | None = None) -> str:
    cmd = cmd or hop_command()
    exec_start = " ".join(cmd)
    env_lines = "\n".join(f'Environment="{k}={v}"' for k, v in _service_env().items())
    return f"""[Unit]
Description=hop receiver daemon (outbound long-poll)
After=network-online.target

[Service]
ExecStart={exec_start}
Restart=on-failure
RestartSec=15
{env_lines}
StandardOutput=append:{LOG_PATH}
StandardError=append:{LOG_PATH}

[Install]
WantedBy=default.target
"""


def _run(cmd: list[str]) -> subprocess.CompletedProcess:
    return subprocess.run(cmd, capture_output=True, text=True)


# ------------------------------------------------------------------ install --

def install() -> str:
    """Install + start the background service. Returns a human summary line.
    Raises RuntimeError on unsupported platforms or manager failures."""
    os.makedirs(LOG_DIR, exist_ok=True)
    if sys.platform == "darwin":
        return _install_launchd()
    if sys.platform.startswith("linux"):
        return _install_systemd()
    raise RuntimeError(
        f"background mode isn't supported on {sys.platform} yet — use `hop run` in a terminal")


def _install_launchd() -> str:
    os.makedirs(os.path.dirname(PLIST_PATH), exist_ok=True)
    with open(PLIST_PATH, "w") as f:
        f.write(render_plist())
    uid = os.getuid()
    _run(["launchctl", "bootout", f"gui/{uid}/{LAUNCHD_LABEL}"])  # idempotent re-install
    res = _run(["launchctl", "bootstrap", f"gui/{uid}", PLIST_PATH])
    if res.returncode != 0:
        # Older macOS fallback.
        res = _run(["launchctl", "load", "-w", PLIST_PATH])
        if res.returncode != 0:
            raise RuntimeError(f"launchctl failed: {res.stderr.strip() or res.stdout.strip()}")
    return f"LaunchAgent installed ({PLIST_PATH}) — starts at login, restarts on crash"


def _install_systemd() -> str:
    os.makedirs(os.path.dirname(SYSTEMD_PATH), exist_ok=True)
    with open(SYSTEMD_PATH, "w") as f:
        f.write(render_systemd_unit())
    for cmd in (["systemctl", "--user", "daemon-reload"],
                ["systemctl", "--user", "enable", "--now", SYSTEMD_UNIT]):
        res = _run(cmd)
        if res.returncode != 0:
            raise RuntimeError(f"systemctl failed: {res.stderr.strip()}")
    return (f"systemd user unit installed ({SYSTEMD_PATH}) — starts at login, restarts on "
            f"crash. Tip: `loginctl enable-linger` keeps it up with no session open.")


# --------------------------------------------------------------------- stop --

def uninstall() -> str:
    """Stop the service and remove the unit (fully off until `hop start`)."""
    if sys.platform == "darwin":
        _run(["launchctl", "bootout", f"gui/{os.getuid()}/{LAUNCHD_LABEL}"])
        if os.path.isfile(PLIST_PATH):
            os.remove(PLIST_PATH)
        return "stopped and removed the LaunchAgent — `hop start` turns it back on"
    if sys.platform.startswith("linux"):
        _run(["systemctl", "--user", "disable", "--now", SYSTEMD_UNIT])
        if os.path.isfile(SYSTEMD_PATH):
            os.remove(SYSTEMD_PATH)
        _run(["systemctl", "--user", "daemon-reload"])
        return "stopped and removed the systemd unit — `hop start` turns it back on"
    return "nothing to stop on this platform"


# ------------------------------------------------------------------- status --

def status() -> tuple[bool, str]:
    """(running, human summary). Never raises."""
    if sys.platform == "darwin":
        if not os.path.isfile(PLIST_PATH):
            return False, "background service not installed (`hop start` or re-run `hop init`)"
        res = _run(["launchctl", "print", f"gui/{os.getuid()}/{LAUNCHD_LABEL}"])
        if res.returncode != 0:
            return False, "LaunchAgent installed but not loaded (`hop start`)"
        state = pid = ""
        for line in res.stdout.splitlines():
            line = line.strip()
            if line.startswith("state = "):
                state = line.removeprefix("state = ")
            elif line.startswith("pid = "):
                pid = line.removeprefix("pid = ")
        # macOS versions differ: "running" vs "active" both mean alive.
        running = state in ("running", "active")
        return running, f"launchd state={state or '?'}" + (f" pid={pid}" if pid else "")
    if sys.platform.startswith("linux"):
        res = _run(["systemctl", "--user", "is-active", SYSTEMD_UNIT])
        active = res.stdout.strip() == "active"
        return active, f"systemd --user: {res.stdout.strip() or 'unknown'}"
    return False, f"unsupported platform {sys.platform}"


def tail_log(lines: int = 40, follow: bool = False) -> None:
    """Print the last `lines` of the daemon log; with follow=True keep
    streaming appended output until Ctrl-C."""
    if not os.path.isfile(LOG_PATH):
        print(f"no log yet at {LOG_PATH}")
        return
    with open(LOG_PATH, "r", errors="replace") as f:
        content = f.readlines()
        for line in content[-lines:]:
            print(line.rstrip("\n"))
        if not follow:
            return
        try:
            while True:
                line = f.readline()
                if line:
                    print(line.rstrip("\n"))
                else:
                    time.sleep(1.0)
        except KeyboardInterrupt:
            pass
