# hop

**hop** is a cross-user agent delegation broker. One person's AI agent uses
another person's resources (calendar, documents, reminders, notes, contacts),
and the owner decides who can do what.

- **A grant** is the only thing that lets a request through. Someone asks, the
  owner gets a prompt and approves, and that makes a grant for a time.
- **A rule** is the owner's answer given in advance, so they do not have to
  click every time: this person, this resource, this action, allow or deny,
  for this time span. Rules can be switched off and Hop still works.
- **Creating a rule:** the owner types it in plain English. Hop asks if
  something is unclear, shows a card in fixed wording, and the owner clicks
  Accept. Nothing is saved without that click.
- **Each request:** a live grant lets it through. With no grant, the newest
  rule that covers the moment answers for the owner: allow makes a grant, deny
  refuses the request and logs it. With no rule, the owner gets a prompt:
  approving makes a grant, rejecting refuses and logs it. Approving creates no
  rule.

The server reads each request with a model, and creating a rule uses a model.
Answering a request with a grant or a rule adds no model call.

This is a **monorepo** with three parts:

| Dir | What | Stack |
|---|---|---|
| **`hop-backend/`** | the server: MCP server, request parser, connections, grants, rules and the rule conversation, dispatch | Go 1.25 |
| **`hop-frontend/`** | the web app: the landing page and the signed-in app (Home, People, Discover, Rules, Activity, Sharing, Agent) | React + Vite |
| **`hop-daemon/`** | the receiver daemon: shows the owner's approval card and runs the requests the server hands it | Python 3 (standard library) |

The design of record is the five notes at the repo root, starting with
`00-overview.md`. The build plan is in `impl/`, starting with
`impl/10-plan.md`. Reference docs live in `docs/`. The design source for
`hop-frontend/` is `design/hop-final.dc.html`.

## Run

Prereqs: Go 1.25, MySQL running, and a `hop-backend/.env` (copy
`hop-backend/sample.env`) with a valid `ANTHROPIC_API_KEY`. The web app needs
Node 20.19+ or 22.12+.

Start the server:
```bash
mysql -uroot -e "CREATE DATABASE IF NOT EXISTS netlayer"
cd hop-backend && go run cmd/server/main.go    # on :3000 with sample.env (prints its LAN address on boot)
```

Then open the **web app**:
```bash
cd hop-frontend && npm install && npm run dev   # http://localhost:5173
```

Sign up on the sign-in page with **Create your world**. To receive requests,
install the daemon: see `hop-daemon/README.md`.

To run the server, the web app, a database and Phoenix in containers instead,
see `deploy/docker/README.md`. Every server setting, the tests and the database
reset are in `docs/startup.md`.

## Connecting from Claude Code

Hop has four MCP tools: **`hop`** (send a request), **`hop_status`** (the
outcome of a request sent earlier), and the onboarding pair **`hop_setup`** /
**`hop_sync_capabilities`** (connect an agent as a receiver; see
`GET /connect/{agent}.md`). The **sender** connects their Claude to the server
with a **per-user API key**. Make one on the web app's Agent page, or hand the
agent a single-use **pairing code** instead: the web app makes `HOP-` and 16
characters, the agent claims its own key at `POST /api/v1/pair/claim`, and
the raw key never goes in the prompt. The key carries the sender's identity:

```bash
claude mcp add --transport http --scope user hop https://hop.ashpect.me/mcp --header "Authorization: Bearer hop_…"
claude mcp list      # expect: hop … ✔ Connected
```

(For a quick local test you can instead set `DEV_TRUST_HEADER=true` on the
server and use `--header "X-Hop-Sender: YOUR_NAME"`. Anyone can claim any name
this way, so use it locally only. Hosted UIs that cannot set headers, such as
claude.ai connectors and ChatGPT, sign in to `/mcp` with OAuth 2.1 instead.)

Then talk naturally: *"hop over to dana and grab her notes on the launch"*.
Hop works out who you mean (a username, or one of your connections by name)
and what you ask for. Only a connection can ask: anyone else gets "You are not
connected to this person." Then the grant, the owner's rules or the owner
decide, as above. A deny, by a rule or by the owner, says "Denied by the
owner." While the owner has not answered, the reply says "Access request not
approved yet." The owner's prompt is in the web app and, when they run the hop
daemon on its default pull transport, also a card on their computer. The
request itself waits on the server and never runs: after an approval, in the
web app or on the card, send it again. Being connected grants nothing on its
own.

## Docs

- `00-overview.md`: the Version 1 design. Start here, then `01` to `04`.
- `docs/contract.md`: the HTTP API. `docs/db.md`: the schema.
  `docs/daemon.md`: the server to daemon wire format. `docs/startup.md`:
  settings, running and tests.
- `hop-daemon/README.md`: running and configuring the daemon.
- `docs/research/`: older research notes.
