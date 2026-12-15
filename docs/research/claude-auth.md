# Claude Code auth & the "log in with Claude" onboarding aim

> Research notes, 2026-07-13 (repo analysis + two research agents: OpenClaw's
> implementation, and official Claude Code auth mechanisms). Feeds the phase-2
> daemon work in `docs/agent-v1-plan.md` §4.

## Headline

**OpenClaw converged to hop's architecture, not away from it.** Its default
runtime is its own TypeScript agent loop (the Pi framework) making direct
Anthropic API calls — and that direct-API-with-subscription-token path is
exactly what Anthropic enforced against in April 2026. OpenClaw's fix was to
add a `claude-cli` backend that **spawns `claude -p` as a subprocess**, which
counts as direct Claude Code use and is the currently tolerated way to ride a
Pro/Max subscription. That is what `hop-daemon/daemon/engine.py` has done from
day one. The engine choice is validated; the gap is onboarding.

Also: OpenClaw's "log in with Claude" is **not** a magic OAuth flow. There is
no programmatic/device-code OAuth for Claude subscriptions (feature requested,
not implemented). OpenClaw's wizard simply (1) detects and reuses an existing
Claude CLI login on the host, (2) falls back to a pasted `claude setup-token`
token, (3) falls back to an API key. "Aiming for that" = making `hop init` do
verify-and-reuse with guided fallbacks — not reimplementing auth.

## How hop leverages Claude Code today

- **Daemon engine** (`daemon/engine.py`): `claude -p … --permission-mode
  default --allowedTools <scope>` per hop, fresh temp cwd. Auth is implicit —
  inherits whatever login the CLI already has. Nothing authenticates, ever.
- **Onboarding** (`daemon/onboard.py`): preflight = `shutil.which("claude")`
  only. A never-logged-in user passes the wizard and fails at first hop with
  an opaque engine error.
- **Broker parser** (`internal/app/llm/`): raw Anthropic API with the server's
  own `ANTHROPIC_API_KEY`. Correct as-is; not part of this.
- **Send channel**: Claude Code as MCP client (`claude mcp add`). No gap.

## Official auth mechanisms (Claude Code, mid-2026)

| Mechanism | What it is | Notes |
|---|---|---|
| Interactive login | Browser OAuth from the CLI | Creds in macOS Keychain / `~/.claude/.credentials.json` (0600); auto-refreshed |
| `claude setup-token` | Mints a ~1-year `sk-ant-oat…` subscription token, printed once | Paste-portable to headless hosts via `CLAUDE_CODE_OAUTH_TOKEN`; Pro/Max/Team/Ent only; no refresh — expiry = 401; some betas rejected on oat tokens (e.g. 1M context) |
| `ANTHROPIC_API_KEY` | Pay-per-token Console key | Shadows an OAuth token if both set |
| `apiKeyHelper` setting | Shell script returning a key; re-run on 401 / every 5 min | Enterprise/gateway pattern |

No embeddable OAuth flow for third parties — the sanctioned sequence is: reuse
existing login, else run the CLI's own interactive commands.

## ToS timeline (why the engine choice matters)

- **Feb 2026**: Anthropic consumer ToS reaffirmed: subscription OAuth tokens
  may not be used in other products/tools (i.e. extracted-token → direct API).
- **Apr 4, 2026**: enforcement began; OpenClaw's token-auth path broke.
- **Apr–May 2026**: OpenClaw ships the `claude-cli` subprocess backend as the
  compliant route; Anthropic announces "Agent SDK credits" (capped monthly
  programmatic allowance) for June 15.
- **Jun 15, 2026**: Anthropic pauses that billing change — Agent SDK,
  `claude -p`, and third-party app usage keep drawing from normal subscription
  limits; rework promised with advance notice. OpenClaw docs: "Anthropic staff
  told us this usage is allowed again … unless Anthropic publishes a new
  policy" — while recommending API keys for production.

**Rule of thumb**: spawning the `claude` CLI = sanctioned; extracting the
token from `.credentials.json` and calling the API directly = the thing that
got enforced against. hop must stay on the subprocess (or Agent SDK, which
wraps the CLI and inherits its auth) side of that line, and support API-key
fallback since this policy has flipped twice in five months.

## Recommendations for hop (phase-2 daemon work)

1. **`hop init` auth step** (the actual "log in with Claude Code" experience):
   - Preflight checks *login state*, not just PATH: cheapest ground truth is a
     tiny `claude -p` dry-run (exit 1 / 401 ⇒ unauthenticated); `claude auth
     status` where available.
   - If unauthenticated, offer in the wizard: (a) hand off to the CLI's
     interactive login (desktop), (b) `claude setup-token` paste flow for
     headless/remote hosts → store as `CLAUDE_CODE_OAUTH_TOKEN` in the daemon
     env/config, (c) API key. Re-verify with the dry-run before finishing.
   - Surface auth *type* + expiry caveat (setup-token ≈ 1 year, no warning) in
     `hop status`; detect 401s at dispatch and mark the daemon "needs re-auth"
     instead of failing hops opaquely.
2. **Engine hardening stolen from OpenClaw's `claude-cli` backend**:
   `--setting-sources user` (don't inherit project CLAUDE.md — belt-and-braces
   on top of our temp cwd), `--append-system-prompt` for the broker framing
   (instead of packing everything into the user prompt), strip
   `ANTHROPIC_API_KEY` from the subprocess env when the user chose
   subscription auth (billing can't cross), output-size guardrails, a
   `maxConcurrent` cap (~200–400 MB RAM per CLI process).
3. **Session continuity (later)**: `--session-id`/`--resume` per conversation
   and/or a warm stdio process to cut cold-start latency per hop.
4. **Agent SDK migration is optional, not required**: the SDK wraps the CLI
   and inherits the same auth; it would mainly replace our tolerant
   stream-parsing (`_DENIAL_MARKERS`). OpenClaw itself declined to adopt it.
   Fine to defer.

## Sources

- OpenClaw: docs.openclaw.ai (providers/anthropic, concepts/oauth,
  gateway/cli-backends, reference/wizard), github.com/openclaw/openclaw
  (`extensions/anthropic/cli-backend.ts`, issue #10149 closed-not-planned).
- Claude Code: code.claude.com/docs/en/authentication;
  platform.claude.com/docs/en/manage-claude/authentication.md.
- ToS arc: The Register (2026-04-06), TechCrunch (2026-04-10), VentureBeat
  (Agent SDK credits), The New Stack (2026-06-15 pause).
