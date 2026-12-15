"""Execution engine: run one scoped task through the local `claude` CLI.

This is where the security invariant becomes physical. Every invocation runs:

    claude -p "<prompt>" --permission-mode default --allowedTools "<scope tools>"
        --disallowedTools "<every tool the scope does not need>"

Three facts make this a fail-closed boundary:

  * `--permission-mode default` (NOT bypassPermissions): in headless mode there
    is no human to approve, so any tool NOT in --allowedTools is auto-DENIED.
    bypassPermissions would IGNORE --allowedTools and grant everything — wrong.
  * The owner's own Claude Code settings still load, and their allow rules add
    to --allowedTools. A deny beats an allow from any source, so every run
    also denies the built-in tools its scope does not need (_denied_tools).
  * We never pass --strict-mcp-config: it would drop the claude.ai connectors
    (Google Calendar) we rely on. The allowlist is what scopes the run, and the
    globally-configured MCP is inherited.

Each run executes in a FRESH temp working directory outside this repo, so no
project CLAUDE.md / internal docs leak into the scoped agent's context. File
scopes get the backend dir via --add-dir (which grants file access but loads no
config from it).

run_claude() returns a ClaudeRun that distinguishes three outcomes the handlers
care about: completed, permission-BLOCKED (report it + Claude's text per the
product decision), engine error, or timeout.
"""

from __future__ import annotations

import json
import shutil
import subprocess
import tempfile
import urllib.error
import urllib.request
from dataclasses import dataclass, field

# Substrings that mark a permission denial in the CLI's tool-result stream. The
# exact shape varies by version, so we scan tolerantly. (MVP: "fine if it breaks".)
_DENIAL_MARKERS = (
    "permission to use",
    "permission denied",
    "requested permissions",
    "haven't granted",
    "has not been granted",
    "is not allowed",
    "isn't allowed",
    "not allowed to use",
    "requires approval",
    "requires permission",
    "blocked by",
    "tool use was denied",
    "automatically denied",
)

# Tools no hop run needs, denied on every run: they run code, reach the web,
# publish pages or files, start, message or schedule other agents, or read
# past a scope's folders. Names are the CLI's built-in tools (2.1.x), plus
# hop's own MCP server, which `hop init` adds for the owner: a run must never
# send a hop of its own. Harmless helpers (TodoWrite, ToolSearch, which loads
# the calendar tools) stay, since a denied call turns the whole answer into
# [CALL BLOCKED].
_NEVER_NEEDED = (
    "Agent", "Artifact", "ArtifactCheck", "ArtifactComments", "ArtifactData",
    "Bash", "ClaudeDesign", "CronCreate", "CronDelete", "CronList", "DesignSync",
    "EnterWorktree", "ExitWorktree", "FetchInboxMessage", "LSP", "ListAgents",
    "ListMcpResourcesTool", "Monitor", "NotebookEdit", "PowerShell", "Projects",
    "PushNotification", "REPL", "ReadMcpResourceDirTool", "ReadMcpResourceTool",
    "ReadNotifications", "RemoteTrigger", "ScheduleWakeup", "SendFeedback",
    "SendMessage", "SendUserFile", "SendUserMessage", "Skill", "SubscribePR",
    "WebFetch", "WebSearch", "Workflow", "mcp__hop",
)
# The file tools: a run keeps those its allowed tools name. Glob and Grep come
# with Read (a search is a read, and stays inside the working folders).
_FILE_TOOLS = ("Read", "Glob", "Grep", "Write", "Edit")


def _denied_tools(allowed_tools: list[str], extra: list[str] | None) -> list[str]:
    """Every tool this run's scope does not need, plus the handler's own."""
    named = {t.partition("(")[0] for t in allowed_tools}
    if "Read" in named:
        named |= {"Glob", "Grep"}
    return [*_NEVER_NEEDED, *(t for t in _FILE_TOOLS if t not in named), *(extra or [])]


@dataclass
class ClaudeRun:
    text: str = ""  # Claude's final result text (always returned to caller)
    blocked: bool = False  # a tool call was permission-denied
    blocked_tools: list[str] = field(default_factory=list)
    used_tools: list[str] = field(default_factory=list)  # every tool the run touched (audit trail)
    is_error: bool = False  # CLI-level failure (non-zero, unparseable, missing bin)
    timed_out: bool = False
    detail: str = ""  # short diagnostic for logging (never secrets/contents)


def _looks_like_denial(text: str) -> bool:
    low = text.lower()
    return any(m in low for m in _DENIAL_MARKERS)


def _walk_strings(obj):
    """Yield every string value nested anywhere in a parsed JSON object."""
    if isinstance(obj, str):
        yield obj
    elif isinstance(obj, dict):
        for v in obj.values():
            yield from _walk_strings(v)
    elif isinstance(obj, list):
        for v in obj:
            yield from _walk_strings(v)


def _parse_stream(stdout: str) -> ClaudeRun:
    """Parse newline-delimited stream-json from `claude -p --output-format stream-json`.

    Pulls the final result text and detects permission-denied tool calls.
    """
    run = ClaudeRun()
    pending_tool_names: list[str] = []  # tool_use names seen since last result scan

    for line in stdout.splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            evt = json.loads(line)
        except json.JSONDecodeError:
            continue
        etype = evt.get("type")

        # Terminal result object carries the final assistant text + error flag.
        if etype == "result":
            run.text = evt.get("result") or run.text
            if evt.get("is_error"):
                run.is_error = True

        # Track tool_use names so we can name a blocked tool.
        msg = evt.get("message") if isinstance(evt.get("message"), dict) else None
        for block in (msg or {}).get("content", []) if msg else []:
            if isinstance(block, dict) and block.get("type") == "tool_use":
                name = block.get("name")
                if name:
                    pending_tool_names.append(name)
            # tool_result blocks (in user-role messages) carry denial errors.
            if isinstance(block, dict) and block.get("type") == "tool_result":
                content = block.get("content")
                texts = (
                    [content]
                    if isinstance(content, str)
                    else list(_walk_strings(content))
                )
                joined = " ".join(texts)
                if block.get("is_error") and _looks_like_denial(joined):
                    run.blocked = True
                    if pending_tool_names:
                        run.blocked_tools.append(pending_tool_names[-1])

    # De-dup tool names, keep order.
    seen = set()
    run.blocked_tools = [
        t for t in run.blocked_tools if not (t in seen or seen.add(t))
    ]
    # The audit trail: every tool the run actually invoked (used or attempted),
    # de-duped in order. Lets the receiver see what a remote request touched.
    seen_used: set = set()
    run.used_tools = [
        t for t in pending_tool_names if not (t in seen_used or seen_used.add(t))
    ]
    return run


def run_claude(
    prompt: str,
    allowed_tools: list[str],
    *,
    add_dirs: list[str] | None = None,
    disallowed_tools: list[str] | None = None,
    model: str | None = None,
    timeout: float = 100.0,
    claude_bin: str = "claude",
) -> ClaudeRun:
    """Run one scoped prompt through `claude -p`. Never raises; returns ClaudeRun."""
    workdir = tempfile.mkdtemp(prefix="hop-run-")
    argv = [
        claude_bin,
        "-p",
        prompt,
        "--permission-mode",
        "default",
        "--output-format",
        "stream-json",
        "--verbose",
        "--allowedTools",
        ",".join(allowed_tools),
        "--disallowedTools",
        ",".join(_denied_tools(allowed_tools, disallowed_tools)),
    ]
    if model:
        argv += ["--model", model]
    for d in add_dirs or []:
        argv += ["--add-dir", d]

    try:
        proc = subprocess.run(
            argv,
            cwd=workdir,
            capture_output=True,
            text=True,
            timeout=timeout,
        )
    except subprocess.TimeoutExpired:
        return ClaudeRun(timed_out=True, detail=f"claude -p exceeded {timeout:.0f}s")
    except FileNotFoundError:
        return ClaudeRun(
            is_error=True,
            detail=f"claude binary not found: {claude_bin!r}",
        )
    finally:
        shutil.rmtree(workdir, ignore_errors=True)

    run = _parse_stream(proc.stdout or "")
    if proc.returncode != 0 and not run.text:
        run.is_error = True
        # stderr tail only — never log/echo full output (may contain data).
        tail = (proc.stderr or "").strip().splitlines()[-3:]
        run.detail = " | ".join(tail) or f"claude exited {proc.returncode}"
    return run


# --------------------------------------------------------- webhook engine ----

@dataclass
class AgentReply:
    ok: bool = False
    text: str = ""
    detail: str = ""


def forward_to_agent(url: str, secret: str, ctx, timeout: float = 100.0) -> AgentReply:
    """Webhook engine: POST the scoped instruction to an external agent's trigger
    URL (OpenClaw / custom) and return its reply. Signed with X-Hop-Secret —
    the SAME header + payload the broker's dispatch.ForwardAgent sends, so one
    agent endpoint can accept both the broker's push (Case A) and this daemon's
    forward without caring which leg delivered it.

    hop cannot scope tools *inside* someone else's agent, so with this engine
    the owner's own agent decides what it does. Never raises; returns
    AgentReply.
    """
    payload = json.dumps({
        "hop_id": ctx.hop_id,
        "from": {
            "user_id": ctx.sender_user_id,
            "username": ctx.sender_username,
            "nickname": ctx.sender_nickname,
        },
        "scope": {"resource_type": ctx.resource_type, "action": ctx.action},
        "instruction": ctx.message,
    }).encode("utf-8")
    req = urllib.request.Request(
        url, data=payload, method="POST",
        headers={"Content-Type": "application/json", "X-Hop-Secret": secret},
    )
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            body = resp.read().decode("utf-8", errors="replace")
    except urllib.error.HTTPError as exc:
        return AgentReply(ok=False, detail=f"agent returned HTTP {exc.code}")
    except (urllib.error.URLError, TimeoutError, OSError) as exc:
        return AgentReply(ok=False, detail=f"agent unreachable: {type(exc).__name__}")

    # Lenient reply parsing: JSON {response_text|text|result} or a plain body.
    text = body.strip()
    try:
        obj = json.loads(body)
        if isinstance(obj, dict):
            text = obj.get("response_text") or obj.get("text") or obj.get("result") or text
    except json.JSONDecodeError:
        pass
    if not text:
        return AgentReply(ok=False, detail="agent returned an empty reply")
    return AgentReply(ok=True, text=text)
