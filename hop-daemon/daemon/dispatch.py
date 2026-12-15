"""Scope -> handler registry.

A hop's (resource_type, action) is matched against the registry; only the one
matched handler runs, and nothing else in the daemon is reachable for that
request. A scope with no registered handler (disabled, or not implemented) is
simply not executable — that is "mount only the granted scope", enforced in code.

The engine is selectable per config:
  * "claude-code" — the per-scope Claude handlers (headless, tool-scoped).
  * "webhook"     — forward the scoped instruction to an external agent (OpenClaw
                    / custom). hop can't scope tools inside a remote agent, so
                    with that engine the owner's own agent decides what it does.
"""

from __future__ import annotations

from .config import Config
from .context import HopContext, HopResult
from .handlers.calendar import calendar_handlers
from .handlers.files import file_handlers
from .handlers.webhook import webhook_handlers


class Dispatcher:
    def __init__(self, config: Config) -> None:
        self.config = config
        self.registry: dict[tuple[str, str], object] = {}
        if config.engine == "webhook":
            handlers: tuple = tuple(webhook_handlers(config))
        else:
            handlers = (
                *file_handlers(config),
                *calendar_handlers(config),
            )
        for handler in handlers:
            self.registry[(handler.resource_type, handler.action)] = handler

    def scopes(self) -> list[str]:
        return sorted(f"{rt}/{ac}" for (rt, ac) in self.registry)

    def execute(self, ctx: HopContext) -> HopResult:
        handler = self.registry.get((ctx.resource_type, ctx.action))
        if handler is None:
            return HopResult(
                "error",
                f"scope not handled: (resource_type={ctx.resource_type!r}, "
                f"action={ctx.action!r}). No tools are mounted for it.",
            )

        try:
            return handler.execute(ctx)
        except Exception as exc:  # fail closed — never leak a stack trace outward
            return HopResult("error", f"[ENGINE ERROR] handler failed: {type(exc).__name__}")
