"""Shared handler helpers: ClaudeRun -> HopResult mapping and sender labels."""

from __future__ import annotations

import os

from ..context import HopContext, HopResult
from ..engine import ClaudeRun


def who(ctx: HopContext) -> str:
    """Display label for the sender (nickname preferred). Display only."""
    if ctx.sender_nickname:
        return f"{ctx.sender_nickname} ({ctx.sender_username})"
    return ctx.sender_username or "someone"


def list_files(store_dir: str) -> list[str]:
    """Filenames directly inside store_dir (no recursion, no hidden files)."""
    try:
        return sorted(
            name
            for name in os.listdir(store_dir)
            if not name.startswith(".")
            and os.path.isfile(os.path.join(store_dir, name))
        )
    except OSError:
        return []


def describe_dirs(dirs: list[str]) -> str:
    """Directory listing block for a prompt: one line per shared folder.

    Kept textual (not a flat filename list) so the agent addresses files by the
    absolute path of the folder they actually live in — the allowlist is
    per-folder, and a path from the wrong folder is simply denied.
    """
    blocks = []
    for d in dirs:
        files = list_files(d)
        blocks.append(f"  {d}\n    files: {', '.join(files) if files else '(none yet)'}")
    return "\n".join(blocks)


def to_result(run: ClaudeRun) -> HopResult:
    """Map an engine run onto the wire result.

    Per the product decision: a permission-BLOCKED call is reported as such AND
    still carries Claude's own response text, so the server can handle it. The
    fixed contract has no boolean field, so "blocked" rides in status=error + a
    [CALL BLOCKED] prefix.
    """
    if run.timed_out:
        return HopResult("error", f"[TIMEOUT] {run.detail}", tools_used=run.used_tools)
    if run.is_error:
        return HopResult(
            "error",
            f"[ENGINE ERROR] {run.detail or 'claude run failed'}",
            tools_used=run.used_tools,
        )
    if run.blocked:
        tools = ", ".join(run.blocked_tools) if run.blocked_tools else "a tool"
        text = run.text.strip()
        body = f"[CALL BLOCKED] The request needed {tools}, which is outside the granted scope, so it was denied."
        if text:
            body += f"\n\nClaude's response:\n{text}"
        return HopResult("error", body, tools_used=run.used_tools)
    text = run.text.strip()
    if not text:
        return HopResult(
            "error", "[ENGINE ERROR] claude returned no response text",
            tools_used=run.used_tools,
        )
    return HopResult("ok", text, tools_used=run.used_tools)
