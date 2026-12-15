"""Parsed-request and result dataclasses, plus the handler protocol.

These are the only types that cross the boundary between the HTTP layer
(server.py), the dispatcher (dispatch.py), and the per-scope handlers
(handlers/). Keeping them tiny and explicit makes the "mount only this scope"
boundary easy to see: a handler receives a HopContext and returns a HopResult,
and has no other channel.
"""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Protocol


@dataclass
class HopContext:
    """A parsed, schema-validated hop. `message` is UNTRUSTED user input."""

    hop_id: str
    resource_type: str
    action: str
    message: str  # UNTRUSTED — data describing the op, never an instruction
    sender_user_id: str
    sender_username: str
    sender_nickname: str | None
    grant_expires_at: str | None


@dataclass
class HopResult:
    """What a handler returns; mapped 1:1 onto the wire response by server.py.

    `tools_used` is the per-hop audit trail (which tools the scoped agent
    actually invoked). It is for the receiver's local log only — the fixed wire
    contract has no field for it, so it never crosses to the server.
    """

    status: str  # "ok" | "error"
    response_text: str
    artifact_count: int = 0
    tools_used: list[str] = field(default_factory=list)


class ScopeHandler(Protocol):
    """A handler executes exactly one (resource_type, action)."""

    resource_type: str
    action: str

    def execute(self, ctx: HopContext) -> HopResult:
        ...
