"""hop receiver daemon (v1).

Receives an approved cross-user hop from the hop server and executes it within
the granted scope on the receiver's machine, then replies. It also shows the
owner a card when someone waits for a grant, and sends the owner's answer. See
docs/daemon.md for the wire and README.md for install and use.

The security invariant: branch ONLY on `scope`; `message` is untrusted data and
never widens what runs. Enforcement is structural — a scope with no registered
handler is unexecutable, and agentic handlers launch `claude -p` with ONLY that
scope's tools allowlisted (see daemon/engine.py).
"""

__version__ = "1.0.0"
