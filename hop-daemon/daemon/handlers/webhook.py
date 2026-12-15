"""Webhook engine handlers — forward a scoped hop to an external agent (OpenClaw
or a custom trigger URL) instead of running Claude Code locally.

hop cannot scope tools *inside* someone else's agent, so with this engine the
owner's own agent decides what it does. Which scopes are forwarded is still
bounded by the receiver's --scopes selection.
"""

from __future__ import annotations

from ..config import Config
from ..context import HopContext, HopResult
from ..engine import forward_to_agent

# The scopes hop knows how to forward. When --scopes is unset, all are forwarded.
_FORWARDABLE_SCOPES = [
    ("calendar", "read"), ("calendar", "write"),
    ("documents", "read"), ("documents", "write"),
    ("notes", "read"), ("notes", "write"),
    ("reminder", "read"), ("reminder", "write"),
    ("contacts", "read"),
]


class AgentWebhookHandler:
    """Forwards one (resource_type, action) to the configured agent webhook."""

    def __init__(self, resource_type: str, action: str, config: Config) -> None:
        self.resource_type = resource_type
        self.action = action
        self.config = config

    def execute(self, ctx: HopContext) -> HopResult:
        trail = [f"webhook:{self.resource_type}/{self.action}"]
        reply = forward_to_agent(
            self.config.agent_url, self.config.agent_secret, ctx, self.config.claude_timeout
        )
        if not reply.ok:
            return HopResult("error", f"[AGENT ERROR] {reply.detail}", tools_used=trail)
        return HopResult("ok", reply.text, tools_used=trail)


def webhook_handlers(config: Config) -> list[AgentWebhookHandler]:
    """One forwarder per enabled scope (bounded by --scopes)."""
    return [
        AgentWebhookHandler(rt, ac, config)
        for (rt, ac) in _FORWARDABLE_SCOPES
        if config.scope_enabled(rt, ac)
    ]
