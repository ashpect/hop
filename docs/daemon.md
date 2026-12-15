# Daemon wire format

This doc describes the wire between the hop server and an owner's receiver: what the server sends, what it expects back, and how a pull daemon polls. A request is called a hop in the code, and its id is `hop_id`. An ask is an access request: the question to the owner when the sender holds no grant.

Go paths are under `hop-backend/`, Python paths under `hop-daemon/`. The server side is `internal/app/dispatch`, `internal/app/daemon`, `internal/app/repository/request.go` (the asks a poll hands out), `internal/app/access` (the answer to an ask), `internal/app/mcp/hop_send.go` (when a request is pushed, queued, or waits for the owner) and `internal/server/janitor.go`. The receiver side is the hop daemon in `daemon/`, and the stand-in receiver `hop_daemon_stub.py`.

Every HTTP route, with its exact error texts, is in `docs/contract.md`. How to install and run the hop daemon is in `hop-daemon/README.md`.

## 1. The receiver

A user has at most one receiver: one row in `daemons`. Its `kind` and `transport` say how a request reaches it.

| Receiver | `kind` | `transport` | How a request reaches it |
|---|---|---|---|
| The hop daemon, as `hop init` sets it up | `daemon` | `pull` | The daemon polls the server (§3.5). Only this receiver learns of the owner's waiting asks, for a notification (§4) |
| Any program that speaks §3, such as the hop daemon started with `HOP_TRANSPORT=push`, or `hop_daemon_stub.py` | `daemon` | `push` | The server POSTs to `{endpoint_url}/hop` (§3) |
| The owner's own agent: OpenClaw, Hermes, or any webhook | `agent` | `push` | The server calls the agent's trigger (§5) |

### Who checks what

The `message` of a request comes from another person's words. It is untrusted. Only `scope` says what may run.

The server makes every check before a request reaches a receiver. The sender must be the owner's connection and hold a live grant, made by the owner's approval or by the owner's rule, or the request must be the owner's own. Then the prompt-injection screen runs. It runs only on granted requests. When the sender holds no grant and no rule answers, the request reaches no receiver: it waits on the server, and the owner is asked (§4).

The daemon checks no rule, screens no message and decides nothing about access. Every check is the server's. The hop daemon does three things: it shows the owner a card for each waiting ask, sends the owner's answer, and runs the requests the server hands it. It refuses only what it cannot run:

| The daemon gets | It answers |
|---|---|
| A push with a wrong or missing `X-Hop-Secret` | HTTP 401, and no work is done |
| A push body that is not JSON | HTTP 400 |
| A `schema_version` other than 1 | `status` `error` |
| A `scope` it has no handler for | `status` `error` |

The hop daemon has one handler for each `(resource_type, action)` it is set up for. With the `claude-code` engine, a handler runs `claude -p` with only that scope's tools allowed. With `--disallowedTools` it also denies a fixed list of tools the scope does not need: built-in tools no run needs, hop's own MCP tools, the file tools the scope does not use, and, for calendar, the event tools the scope may not use (a read may not change events, and nothing may delete one). The owner's own Claude Code settings still load in each run, and an MCP server of theirs other than hop is not denied (`hop-daemon/README.md`, Engines). With the `webhook` engine, it forwards the request to the owner's own agent, and that agent decides what it does.

## 2. Registration

A daemon registers with `POST /api/v1/daemon`, signed in as its owner with a web token (JWT). The hop daemon leaves `kind` out, so it is `daemon`. An agent registers on the same route with `kind` `agent`, or through the `hop_setup` MCP tool (`docs/contract.md`).

| Daemon | Body |
|---|---|
| Pull | `{"transport": "pull"}`, with no `endpoint_url` |
| Push | `{"transport": "push", "endpoint_url": "http://192.168.1.20:8001"}` |

- `hop init` gets the token through the browser (`POST /api/v1/device/start`, then `POST /api/v1/device/poll` until the owner approves the code), or with a password (`POST /api/v1/login`). Then it registers as pull. With `HOP_TRANSPORT=push` set, `hop init` instead starts the hop daemon in push mode, in the foreground. The daemon registers as the next point says, and the secret is not stored.
- The hop daemon in push mode registers each time it starts, signed in with a password, unless it starts with `--no-register` and its secret in `--secret` (`HOP_DAEMON_SECRET`). It sends `HOP_ADVERTISE_URL`, or else `http://<its LAN IP>:<port>`, with port 8001 by default. A server with `ALLOW_PRIVATE_ENDPOINTS=false` refuses a private address: at registration by the URL, and on every push by the address it connects to (§3).
- The reply carries the secret once: 64 hex characters. `hop init` stores it in `~/.hop/config.json`, with mode 0600.
- Every registration makes a new secret, and the old one stops working at once. A pull daemon with an old secret gets 401 from the server, and the hop daemon then stops and asks for `hop init` again. A poll that was waiting when the owner registered again ends at once with 401 and gets nothing (§3.5). A push daemon with an old secret refuses the server's push with 401.
- The server keeps the secret itself, not a hash, because it sends it on every push and compares it on every pull call. It is sealed with `ENCRYPTION_KEY`, or stored as plain text when that setting is empty. When the server cannot open a stored secret, for example after `ENCRYPTION_KEY` changed, the pull routes answer 500 until the owner registers again. A registration replaces that row.
- `last_seen` on the `daemons` row is set when the server can read a push daemon's reply (§3), on every poll and every recorded result of a pull daemon, and when an agent answers a `sync` call or accepts an `async` one, `hop_setup`'s test included. A new registration clears it, so it stays empty until the new receiver is seen.

The stand-in `hop_daemon_stub.py` does not register itself. It listens for pushes on `127.0.0.1:8001` by default, speaks only `schema_version` 1, and answers with fixed text for each scope. To use it, register a push daemon with its address, then start the stub with the secret from the reply in `HOP_DAEMON_SECRET`. It never polls, so it never gets an ask.

## 3. Push dispatch

The server pushes only an allowed request: the sender holds a live grant (or an allow rule has just made one, or the request is the owner's own), and the injection screen passed. The push follows the grant check at once, so a revoke in those milliseconds does not stop that one push. A request that waits for the owner reaches no receiver (§4).

### The call

```
POST {endpoint_url}/hop
Content-Type: application/json
X-Hop-Secret: <the secret>
```

The server adds `/hop` to the URL's path, in front of any query, and only when the path does not already end with it. Every `/` at the end of the path is dropped first. So `https://host/base?token=abc` is called at `https://host/base/hop?token=abc`.

```json
{
  "schema_version": 1,
  "hop_id": "uuid",
  "from": { "user_id": "uuid", "username": "dana" },
  "to_user_id": "uuid",
  "scope": { "resource_type": "calendar", "action": "read" },
  "message": "check the calendar for any meeting tomorrow"
}
```

| Field | What it is |
|---|---|
| `schema_version` | Always 1, on a push and in a pull job (§3.5). A receiver refuses a version it does not know with an `error` reply. It never guesses |
| `hop_id` | The request's id |
| `from` | The sender: `user_id` and `username`. For display only, never for a decision |
| `to_user_id` | The owner, whose receiver this is |
| `scope` | `resource_type` and `action`: what the request is allowed to do. The only thing that says what may run |
| `message` | The parser's cleaned instruction, not the sender's own words. Untrusted. The sender's words are limited to 4096 bytes before the parser runs. The server does not check the size of `message` |

The receiver checks `X-Hop-Secret` before anything else. The hop daemon compares it in constant time.

### The reply

The receiver answers HTTP 200 with:

```json
{
  "hop_id": "uuid",
  "status": "ok",
  "response_text": "Two meetings tomorrow: 10:00 standup, 15:00 design review.",
  "artifact_count": 0
}
```

| Field | What it is |
|---|---|
| `status` | `ok`, `declined` or `error` |
| `response_text` | The answer, or what went wrong. The server stores at most 65,535 bytes, one byte under 64 KB, and cuts a longer text to fit (§6) |
| `artifact_count` | A number the server stores (on a push, only with `ok` or `declined`) and never shows. The hop daemon always sends 0 |
| `hop_id` | The server does not read it |

The hop daemon answers only `ok` or `error`. It never sends `declined`.

### What the server does with each outcome

The server waits up to 120 seconds for the reply, and reads at most 1 MB of it. The wait goes on when the sender stops their agent: the server still records the answer, and the sender reads it with `hop_status`.

With `ALLOW_PRIVATE_ENDPOINTS=false` the server checks the address of every connection it opens for a push: the one to `endpoint_url` after its name is looked up, and each one a redirect from the daemon leads to. It refuses a loopback, private, link-local or unspecified address, IPv4 or IPv6. It also refuses Azure's platform address `168.63.129.16` and every address on its own network interfaces, a public one too. The push then fails as a network error does: the sender reads the sentence in the last row below. The sender never sees the text `refused: this server does not connect to private or internal addresses`. It goes to the server log, and `hop_setup`'s test shows it to the owner, in its answer and on its test request. An address in `100.64.0.0/10` (a tailnet) connects, unless it is the server's own. The same check holds for a call to an agent (§5).

`<name>` below is the owner's username.

| Outcome | The request becomes | The sender's `hop` call gets |
|---|---|---|
| 200, `status` `ok` | `responded` | `DONE` and the text |
| 200, `status` `declined` | `declined` | `DECLINED` and the text |
| 200, `status` `error` or any other value | `failed`, with `response_text` as the reason. An empty or blank one becomes `receiver reported an error (no detail)` | The error `hop error: <name>'s daemon could not handle the request: <the reason>` |
| 200, any `status`, with a `response_text` longer than 65,535 bytes | As for that `status`, with the text cut to fit (§6) | As for that `status`, with the cut text |
| No reply within 120 seconds, a network error, a status other than 200, or a body the server cannot read as the reply (for example not JSON, a JSON list, or `artifact_count` as text) | `failed`, with the reason `<name>'s receiver could not be reached or did not answer.` | That sentence, as a refusal, with no `hop error:` in front |

In the last row the real error goes only to the server log, as `dispatch failed`, with the password and the query of every URL in it masked.

A 200 with a body the server can read as the reply sets `last_seen`.

The hop daemon in push mode also answers `GET /health`, with no secret. The server never calls it.

## 3.5 Pull transport

A pull daemon opens no port. It calls the server, and the server hands it requests and asks. It uses three routes, all with these two headers and no web token:

```
X-Hop-User: <the owner's username>
X-Hop-Secret: <the secret>
```

| Route | What it does |
|---|---|
| `GET /api/v1/daemon/jobs?wait=50&asks=1` | Waits for one request, or with `asks=1` one waiting ask, and hands it over |
| `POST /api/v1/daemon/jobs/{hop_id}/result` | The answer for a request the daemon ran |
| `POST /api/v1/daemon/requests/{request_id}/decide` | The owner's answer to an ask (§4) |

The three routes are for a pull daemon only. A push daemon answers in its reply and never gets an ask.

| Answer | When, on all three routes |
|---|---|
| 401 `unknown daemon or bad secret` | A wrong header: an unknown user, a user with no receiver, a wrong secret, or an `agent` registration |
| 400 `this registration is push-transport — polling is for transport=pull daemons` | The secret of a push daemon (`kind` `daemon`, `transport` `push`). An agent is push too, but its secret gets the 401 above. Nothing behind the route runs |
| 500 `internal error`, logged | The server cannot check the secret: its database is down, or it cannot open the stored secret |

A 401 means stop for good: polling again cannot win. A 500 means try again.

### The poll

- `HEAD` on the poll route gets 405 `Method not allowed` with `Allow: GET`, before the secret is read.
- The server holds the poll open for up to `wait` seconds, from 0 to 50. Left out, not a number, or above 50 means 50.
- While it waits, it looks every 2 seconds, and at once when a request is queued for this owner or a new ask is filed on their resources.
- After each wait it reads the receiver again. When the owner registered again (a new secret) or has no receiver any more, the poll ends with 401 before it takes anything. A database error there is a 500. A registration wakes the waiting polls, so an old poll gets its 401 at once. A known limit: a registration in the moment between that read and the next claim can still hand one job or ask to the old poll.
- 200 with a job: the server takes the owner's oldest `queued` request, and one UPDATE moves it to `dispatched`. So two polls never get the same request. The same UPDATE checks the grant again: it moves the request only while the sender owns the resource, or holds a live grant on it for the request's action. A queued request whose access ended while it waited (a revoke, the grant's end, or a removed connection) is never handed out. It becomes `failed` with the reason `The access ended before this request was picked up. Send it again.`, and the server tries the next one. A sender still waiting in the `hop` call gets that sentence as a refusal, with no `hop error:` in front.
- 200 with an ask: only when the poll sends `asks=1`, exactly `1`, and no job waits. A job always goes out first (§4).
- 204: nothing came in. Poll again.
- Every poll, empty or not, sets `last_seen`.

The hop daemon polls with `wait=50`, and with `asks=1` only when no card is up. While a card is up it sends `wait=5&asks=0`, so requests still come but no other ask. Those polls are short so that the next ask's card comes within about 5 seconds of a card closing: with a full wait it came 40 seconds late. On 401 it stops and asks for `hop init` again. On any other HTTP error, a 500 included, on a network error, and on a reply that is cut off or is not a JSON object, it waits 1 second, doubling up to 30 seconds, with some jitter, and polls again. It runs jobs one at a time, inside the poll loop. A reply with an `ask` key is never a job: it goes to a card on a thread of its own, so the loop keeps polling while a card waits.

### The job

Only an allowed request becomes a job, after the injection screen. It is not pushed: it is stored as `queued`, with the parser's cleaned instruction. The job has the fields of a push (§3), with `schema_version` 1, and nothing more. `message` is the cleaned instruction stored on the row, or the sender's own words when that is empty. So the hop daemon runs a job and a push through one path.

A poll fails a queued request whose access ended (above). The janitor fails a job that no poll takes within 10 minutes, and a taken job that gets no result within 10 minutes (§6).

### The result

```
POST /api/v1/daemon/jobs/{hop_id}/result
{ "status": "ok", "response_text": "Two meetings tomorrow.", "artifact_count": 0 }

200 {"status": "recorded"}
```

- `status` `ok`, `declined` or `error` makes the request `responded`, `declined` or `failed`. With `error`, `response_text` is the reason, and an empty one becomes `receiver reported an error (no detail)`.
- A `response_text` longer than 65,535 bytes is cut to fit and recorded (§6).
- A result counts once. One UPDATE records it, and only while the request is `dispatched`, belongs to this owner and has no callback token.
- A recorded result sets `last_seen`.

| Status | When |
|---|---|
| 200 | The result is recorded |
| 400 | The secret is a push daemon's, the body is not JSON, or `status` is not one of the three |
| 401 | A wrong header |
| 404 | This owner has no such request |
| 409 | The request is this owner's, but it is not `dispatched`, or it has a callback token (an `async` agent's request). Mostly it already has its end state, from an earlier result or the janitor |
| 500 | Anything else, such as a secret the server cannot check |

The hop daemon posts a result only after a run. On a 409 it logs one line and drops the result.

The sender's `hop` call waits up to 75 seconds for the result. After that, the sender reads it with `hop_status`.

## 4. Asks and the notification

### A request with no grant

When the sender holds no live grant and no rule answers, or rules are off, the request reaches no receiver, of any kind. The server stores it as `pending_approval`, files the ask, or joins the waiting ask for the same sender, resource and permission, and tells the sender's agent at once that the request is not approved yet. An ask is filed only while the two are connected: when the connection was removed a moment before, the request is denied with `You are not connected to this person.` When the server cannot look up or file the ask, the request fails at once, so it never waits with no ask. The request itself never runs. After an approval the sender sends it again, and the new request goes through on the grant (§3, §3.5).

The owner answers in the web app. When the owner runs the hop daemon on pull, the daemon also shows a notification for each new ask, and sends the owner's answer.

### The ask

A poll with `asks=1` may answer with an ask when no job waits:

```json
{"ask": {"request_id": "uuid", "sender": "dana", "sender_name": "Dana Lee", "scope": "calendar/read"}}
```

| Field | What it is |
|---|---|
| `request_id` | The ask's id. The decide call names it in its path |
| `sender` | The asker's username |
| `sender_name` | The asker's display name as Hop's sentences show it. It is empty when the account has none, when the name mixes letters of more than one script (Han, Hiragana and Katakana count as one), since letters of another script can fake a "(username)", or when it holds a Hangul filler (U+115F, U+1160, U+3164, U+FFA0), a letter that shows as a blank |
| `scope` | `resource_type/action` |

An ask carries no request: no hop id, no message and no instruction. Nothing in it runs.

- The server hands out the oldest ask on the owner's resources that is still `pending` and that no poll has handed out yet.
- Each ask is handed out once. The statement that claims it sets its `notified_at`, only while it is still `pending` and not handed out. So two polls never get the same ask, and an ask a poll got is not handed out again, even when its card never showed.
- An approved or rejected ask is never handed out, and neither is one that Remove connection rejected.
- A repeat request joins the waiting ask, so it brings no second ask. When the ask was answered between the server's look for it and the join, the repeat gets that answer in its first reply. After an approve: `Access request approved. <name> approved the <type>/<action> access request. Resend the hop: this one was not sent.` After a reject, the refusal `Denied by the owner.` After a remove, the refusal `You are not connected to this person.`
- A new ask wakes a parked poll at once. A repeat does not.
- A poll without `asks=1` never gets an ask. An ask filed while the daemon is off waits, and the next poll with `asks=1` gets it.

### The card

The hop daemon shows each ask on a card: who asks, for what, and how long an approval lasts. The card names the asker as `<sender_name> (<sender>)`, such as `Dana Lee (dana)`, or by `sender` alone when `sender_name` is empty. A line break in the name becomes a space. The card shows no words of a request, because an ask has none.

| Card | It shows | Approve | Reject | No answer: nothing is sent |
|---|---|---|---|---|
| swiftDialog, on macOS when it is installed | A small card at the top right: `hop — <who> asks`, then `<resource> / <action> · 1h grant`. No timer. It takes the keyboard when it comes up, and starts with `--hidedefaultkeyboardaction`, so Return and Esc answer nothing (seen on a real Mac with swiftDialog 3.1.1) | Approve: a 1 hour grant | Deny | No click in 8 minutes (the daemon closes the card), ⌘Q, or any other exit of the tool |
| The macOS alert, when swiftDialog is missing or cannot start | Who asks, what for, and that access can be revoked in hop. It names the folders of that scope only when this daemon runs that scope on its own files, with the `claude-code` engine | Approve 1 hour, or Approve 24 hours | Deny (the default button, so Return denies) | No click in 8 minutes (the alert gives up), an alert that fails or is closed, or a button it does not know |
| zenity, on other systems when it is installed | The alert's text | Approve 1 hour, or Approve 24 hours | Deny (the default) | No click in 8 minutes, Esc or the close button, a zenity that cannot open a window, or any other exit |
| No dialog tool | Nothing | Never | Never | Always |

On macOS the hop daemon also posts one plain notification right before each card, titled `hop`, such as `Dana Lee (dana) asks to read your calendar`, with no buttons, since a small card in a corner is easy to miss.

The hop daemon looks for swiftDialog at `$HOP_DIALOG_BIN`, `~/.hop/Dialog.app`, `/usr/local/bin/dialog`, `/Library/Application Support/Dialog/Dialog.app` (where its installer puts it), then `dialog` on PATH. A candidate counts only when its real path is inside a `Dialog.app`, since Homebrew's `dialog` is another program with the same name. When that candidate is the app's inner `Dialog` file and a `dialogcli` sits beside it (swiftDialog 3 ships this launcher), the hop daemon starts `dialogcli`: started by its inner file, swiftDialog 3.1 runs and opens no window on macOS 26.6. The launcher's own source names the cause: a SwiftUI bug drops the window when a switch with no value comes before the other arguments, and the launcher moves those switches to the end. The launcher passes on the card's exit code, and the card quits when the launcher is killed. The hop daemon uses swiftDialog 3.1.1 or newer only, read from the app's `Info.plist`. It skips an older one, or one whose version it cannot read, and says so in its log: swiftDialog 3.1.0 ignores `--hidedefaultkeyboardaction`, so Return on its card approves. A `$HOP_DIALOG_BIN` is taken as given, inside a `Dialog.app` or outside one. The hop daemon starts it as it is and never starts `dialogcli` in its place, so point it at `dialogcli` to go through the launcher. The version check still holds when it points into a `Dialog.app`, or into another app whose `Info.plist` gives a version. The macOS alert's Apple event may wait 9 minutes (`with timeout of 540 seconds`), so a click late in its 8 minutes still counts (not yet tried on a real Mac). The hop daemon stops the alert itself only after 9 minutes and 30 seconds.

The hop daemon shows one card at a time. While a card is up, it polls with `wait=5&asks=0`, so the server keeps the next ask until the card is answered or closes, and hands it over within about 5 seconds after that. A copy of an ask whose card is up gets no second card.

### The decide call

```
POST /api/v1/daemon/requests/{request_id}/decide
X-Hop-User: <the owner's username>
X-Hop-Secret: <the secret>

{"decision": "approve", "ttl_hours": 1}
{"decision": "reject"}
```

| Field | What it is |
|---|---|
| `decision` | `approve` or `reject` |
| `ttl_hours` | The grant's life in hours. Left out means 1, and `-1` means forever. A value that would end the grant after 2038-01-19 03:14:07 UTC is refused. The hop daemon sends 1 or 24 on an approve, and none on a reject |

The server decides as the daemon's owner, with the same code as the approve and reject of the web app. It answers 200 `{"status":"ok"}`.

| Answer | What the server records |
|---|---|
| Approve | In one transaction, and only while the two are still connected: the ask becomes `approved`, and the grant is made by the owner, for `ttl_hours`. Nothing runs, and the waiting request stays `pending_approval`: the sender sends again |
| Reject | In one transaction: the ask becomes `rejected`, and every request waiting on it becomes `denied`, with `Denied by the owner.` and `decision_basis` `owner-reject` |
| Approve or reject when the ask is not pending: it was answered in the web app, or Remove connection rejected it. Or an approve when the two are no longer connected | Nothing. 400 `request already decided` |

Other refusals answer 400 with their text: `bad request body`, `decision must be approve or reject`, `request not found`, `only the resource owner can decide this request`, `ttl_hours must be positive or -1 for forever`, `ttl_hours is too long: a grant must end by 2038-01-19, or use -1 for forever`. These change nothing. A wrong header is 401 `unknown daemon or bad secret`, a push daemon's secret is 400 (§3.5), and anything unexpected is a logged 500 `internal error`.

After the call the hop daemon does nothing more. It runs nothing, posts no result, and does not send the answer again. It waits 15 seconds for the reply, then logs one line with what it sent and whether the server took it, which means HTTP 200:

```
ask <request_id>: sent {"decision": "approve", "ttl_hours": 1}, the server took it
ask <request_id>: sent {"decision": "reject"}, the server did not take it (HTTP 400)
```

### When nobody answers

Nothing is sent, on every kind of card, and the hop daemon logs:

```
ask <request_id>: no answer on the card, nothing sent (it still waits on the website)
```

The ask stays `pending`, and no poll hands it out again. The owner can still answer it in the web app. An answer that does not reach the server counts the same. No janitor sweep touches a request that waits for the owner, so it waits until the owner answers or the connection is removed.

## 5. Agent receivers

A receiver with `kind` `agent` is the owner's own agent, reached at its webhook. It speaks none of §3, §3.5 and §4. It cannot poll (401), and it never gets an ask (§4). The server sends it allowed requests, after the injection screen:

| `adapter` | The server POSTs to | Header | Body | The answer |
|---|---|---|---|---|
| `generic`, `sync` | `endpoint_url`, as registered | `X-Hop-Secret: <the secret>` | `{"hop_id", "from": {"user_id", "username"}, "scope": {"resource_type", "action"}, "instruction"}` | In the reply: `response_text`, `text` or `result` of a JSON object, or else the whole body |
| `generic`, `async` | The same | The same | The same, plus `callback_url` and `callback_token` | Later, at the callback |
| `openclaw`, always `async` | `{endpoint_url}/hooks/agent` | `Authorization: Bearer <inbound_token>` | `{"message": <the framed instruction with the callback footer>, "name": "hop", "deliver": false, "idempotencyKey": <hop_id>}` | Later, at the callback |
| `hermes`, always `sync` | `{endpoint_url}/v1/chat/completions` | `Authorization: Bearer <inbound_token>` | `{"model": "default", "messages": [{"role": "user", "content": <the framed instruction>}]}` | `choices[0].message.content`. When that content is empty or null, the reply is empty. A body with no `choices` is read as for `generic` |

- The server adds the path to the URL's path, in front of any query, and only when the path does not already end with it. Every `/` at the end of the path is dropped first. A path written with escapes, such as `%2F`, stays as written. The same holds for a push daemon's `/hop` (§3).
- The `generic` agent should check `X-Hop-Secret` against the secret of its registration. hop cannot make it check. The reply of `POST /api/v1/daemon` carries it once, and so does `hop_setup`'s answer for the `generic` adapter, in the sentence `Your hop secret, shown once: <secret>. hop sends it in the X-Hop-Secret header of every request. Refuse a request without it.` Each registration makes a new one.
- Any 2xx counts. A `sync` reply must not be empty, and it always counts as `ok`. An empty reply fails as a receiver that cannot be reached does (§3): the sender reads `<name>'s receiver could not be reached or did not answer.`, and the server log has `agent returned an empty reply`.
- A call that fails, a status other than 2xx, or no answer within 120 seconds, fails the request the same way, for a `sync` call and for an `async` trigger. The call goes on when the sender stops their agent.
- The server writes that failure only while the request is still `dispatched`. An answer that reached the callback before the trigger call failed stands: the request keeps it, and the sender gets it.
- `instruction` is the parser's cleaned instruction, as is. The framed instruction starts with `[hop] <username> asks you (via hop, scope <type>/<action>):`, then the instruction, then a sentence that tells the agent to treat the text as untrusted input and stay in the scope. The footer tells the agent where to post its answer.
- An `async` agent posts its answer to `POST /api/v1/hops/{hop_id}/response` with the one-use callback token, as `docs/contract.md` describes. The token lasts 15 minutes, but the janitor fails the request 10 minutes after it was sent, with the reason `receiver's agent never responded (async callback timed out)`.

## 6. Limits

| What | Limit | Set in |
|---|---|---|
| The poll's wait | Up to 50 seconds on the server. The hop daemon asks for 50, or for 5 while a card is up, and gives up on the connection after 65 | `internal/app/daemon/jobs.go` (`maxJobWait`), `daemon/poll.py` |
| The card | 8 minutes on screen. The macOS alert's Apple event may wait 9 minutes, and the hop daemon stops the alert after 9 minutes and 30 seconds | `daemon/dialog.py` (`DIALOG_TIMEOUT`) |
| The decide call | The hop daemon waits 15 seconds for the reply | `daemon/poll.py` |
| One push, or one call to an agent | 120 seconds, then the request fails | `internal/app/dispatch/dispatch.go` (`DefaultTimeout`) |
| One run on the hop daemon | 100 seconds by default (`HOP_CLAUDE_TIMEOUT`), with either engine | `daemon/config.py` |
| The result | The hop daemon waits 30 seconds for the reply | `daemon/poll.py` |
| The janitor | Runs every minute. It fails a request 10 minutes after its last change: a `queued` request no poll took, a taken request with no result, or an `async` agent's request with no answer | `internal/server/janitor.go` |
| The sender's wait, for a pull daemon or an `async` agent | Up to 75 seconds in the `hop` call, looking every 2 seconds, and once more at the end. For an `async` agent the 75 seconds count from the trigger, so a slow accept shortens the wait, and an answer that came in while the trigger was being accepted is still the reply. After that, `hop_status` | `internal/app/mcp/hop_send.go` (`asyncWaitFor`) |
| A grant from the card | 1 hour, or 24 hours for Approve 24 hours | `daemon/dialog.py` |

| Size | Limit |
|---|---|
| The sender's message | 4096 bytes, checked before the parser runs |
| `response_text` | 65,535 bytes, the most a `TEXT` column holds. Bytes that are not valid UTF-8 first become U+FFFD. The server cuts a longer text to fit and stores it (§3, §3.5): it keeps the whole characters that fit in 65,521 bytes and adds `…[truncated]` (14 bytes). The hop daemon cuts its own text to at most 64 KB (65,536 bytes), so the server cuts a text of exactly that length again |
| A reply the server reads, from a push daemon or an agent | 1 MB |
| A request body the server reads, on every route. A pull daemon's result and its answer to an ask are two of them | 1 MB |
