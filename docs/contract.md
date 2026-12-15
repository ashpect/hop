# HTTP contract

Every HTTP endpoint the server registers, in `hop-backend/internal/server/routes.go`. Each section has a curl example, with the replies as comments.

The examples call `http://localhost:3000`, the port `hop-backend/sample.env` sets. With no `PORT` the server listens on 8080. `<jwt>` is the `token` from `POST /api/v1/login`. `PUBLIC_BASE_URL` is the server's public address. With none set it is `http://127.0.0.1:<PORT>`, and the examples show that value where a reply carries it.

Some error texts below contain a long dash. That dash is in the code's text.

## Auth model

| Caller | Credential | Routes |
|---|---|---|
| A signed-in person: the web app, or a CLI after the device flow | `Authorization: Bearer <jwt>` | Every `/api/v1/*` route not named below |
| The owner's hop daemon | `X-Hop-User: <username>` and `X-Hop-Secret: <secret>`, the secret from `POST /api/v1/daemon`. Only a registration with `kind` `daemon` and `transport` `pull` | `GET /api/v1/daemon/jobs`, `POST /api/v1/daemon/jobs/{id}/result`, `POST /api/v1/daemon/requests/{id}/decide` |
| An agent that answers later | `Authorization: Bearer <callback token>`, one token per request | `POST /api/v1/hops/{id}/response` |
| An agent that sends requests | `Authorization: Bearer hop_...` (an API key) or an OAuth access token | `/mcp` |
| Anyone | None, or a credential in the body: a Clerk token, a signup ticket, a pairing code, a device code and its secret | `GET /`, `GET /health`, `POST /api/v1/register`, `POST /api/v1/login`, `POST /api/v1/auth/clerk`, `POST /api/v1/auth/clerk/complete`, `POST /api/v1/pair/claim`, `POST /api/v1/device/start`, `POST /api/v1/device/poll`, `GET /connect/{agent}`, the OAuth routes |

The JWT:

- HS256, signed with `JWT_SECRET`. The server does not start without it: `JWT_SECRET is not set (it signs web sessions; set a long random value)`.
- It lasts `JWT_EXPIRATION` hours (default 2). There is no refresh token: sign in again.
- A protected route takes the caller from the token, never from the body or the query. A caller can only act as themselves.
- No token, or not `Bearer <token>`: 401 `missing or malformed Authorization: Bearer <token>`.
- A bad or expired token, or one with no expiry: 401 `invalid or expired token`. The Clerk signup ticket is signed with the same secret but carries a `purpose` claim, so it gets this 401 too.

`/mcp` checks its credentials its own way: see its section.

### What every route shares

- Errors are plain text ending in a newline. Only the two Clerk routes, `/oauth/register` and `/oauth/token` answer errors as JSON. `/oauth/authorize` answers with HTML pages and redirects.
- Bad JSON reads `Invalid JSON payload` on most routes, `invalid JSON payload` on the callback, Clerk, pairing and device routes, and `bad request body` on the daemon's decide route.
- CORS: most routes send `Access-Control-Allow-Origin: *`, the methods `GET, POST, PUT, OPTIONS` and the headers `Content-Type, Authorization`, and answer `OPTIONS` with 200 and no token. `GET /`, `/mcp`, `/oauth/authorize`, the callback and the three daemon secret routes have no CORS.
- A wrong method gets 405 `Method not allowed`. `HEAD` is not `GET`. On a protected route the token is checked first, so a wrong method with no token is a 401. On `/mcp`, past its 401 gate, the MCP SDK answers a wrong method with 405 `Method Not Allowed`, or with 400 when the `Accept` header does not take both `application/json` and `text/event-stream`.
- Five routes are registered with Go's method patterns: `POST /api/v1/hops/{id}/response`, `GET /api/v1/daemon/jobs`, `POST /api/v1/daemon/jobs/{id}/result`, `POST /api/v1/daemon/requests/{id}/decide` and `GET /connect/{agent}`. On `GET /connect/{agent}`, `HEAD` runs the `GET` handler. On `GET /api/v1/daemon/jobs`, `HEAD` gets 405 `Method not allowed` with `Allow: GET`, before the secret is read. Any other wrong method on the five, `OPTIONS` too, falls to the catch-all `/` and gets 404 `404 page not found`, like any unknown path.
- The server reads at most 1 MB of a request body. A route that needs more of it answers its error for a bad body, like 400 `Invalid JSON payload`. On `/mcp` that is 500 `failed to read body`.
- The server reads a request for at most 15 seconds and writes a reply for at most 150 seconds. That leaves room for a call to a receiver of up to 120 seconds and a rule turn of up to 100 seconds.
- In production, Caddy sends only `/api/*`, `/mcp`, `/mcp/*`, `/oauth/*`, `/connect/*`, `/health` and `/.well-known/*` to the server (`deploy/docker/Caddyfile`). Everything else, `/` too, is the web app.

## `GET /` and `GET /health`

```bash
curl http://localhost:3000/
# 200 Hello, World!

curl http://localhost:3000/health
# 200 OK
```

## `POST /api/v1/register`

```bash
curl -X POST http://localhost:3000/api/v1/register \
  -H "Content-Type: application/json" \
  -d '{
    "username": "sara_k",
    "name": "Sara Khan",
    "email": "sara@example.com",
    "password": "plain-text-pw"
  }'

# 201 Created
# { "id": "uuid", "username": "sara_k", "name": "Sara Khan", "email": "sara@example.com" }
```

Success is 201 Created.

| Field | Rule |
|---|---|
| `username` | Trimmed and lowercased first, so `" Sara_K "` registers as `sara_k`. Then 3 to 32 characters: a letter, then lowercase letters, digits, `-` or `_` (`^[a-z][a-z0-9_-]{2,31}$`). Not one of `no_one`, `no-one`, `user`, `users`, `only`, `group`, `groups`, `admin`, `hop`, `everyone`, `nobody`, `anyone`, `all`, `someone`, `friends`. Unique, case ignored |
| `name` | Required. Trimmed, each run of spaces made one space, a curly apostrophe made straight. Then 1 to 60 characters: letters and their marks (accents, vowel signs), digits, spaces, `.`, `'` and `-`. The cleaned name is stored |
| `email` | Its shape is not checked. At most 255 characters, and unique: a second account with the same email gets 409. An empty one is stored as no email, and any number of accounts can have none |
| `password` | At least 8 characters and at most 72 bytes, the most bcrypt takes. It is not trimmed. Stored as a bcrypt hash |

Errors:

- 400 `Invalid JSON payload`
- 400 `username must be 3-32 characters, start with a letter, and use only lowercase letters, digits, '-' or '_'`
- 400 `that username is reserved — it collides with the words policy sentences are written in`
- 400 `name must be 1-60 characters and use only letters, digits, spaces, dots, apostrophes or hyphens`
- 400 `password must be at least 8 characters`
- 400 `password must be at most 72 bytes (72 plain letters, fewer with accents or emoji)`
- 400 `email must be at most 255 characters`
- 409 `This username is already taken`, `This email is already registered`, `An account with these details already exists`
- 500 `internal error`

The new account gets the five built-in resources (see `GET /api/v1/resources`).

## `POST /api/v1/login`

```bash
curl -X POST http://localhost:3000/api/v1/login \
  -H "Content-Type: application/json" \
  -d '{ "username": "sara_k", "password": "plain-text-pw" }'

# 200 { "id", "username", "name", "email", "token": "<JWT>" }
# 404 User not found
# 401 Invalid password
# 429 Too many wrong passwords. Try again in 15 minutes.
```

Use the `token` as `Authorization: Bearer <token>` on every protected call below. The username is trimmed, as at sign-up. The password is not. An account made through Google sign-in has no password, and login answers it 401 `Invalid password`.

Password tries are counted twice: per account and client address, and per account alone. `/login` and the OAuth consent page share the counts.

| Count | After | Both answer 429 `Too many wrong passwords. Try again in 15 minutes.` |
|---|---|---|
| One account, one client address | 10 wrong passwords in any 15 minutes | to that address, for 15 minutes from the 10th, even to a right password |
| One account, any addresses | 100 wrong passwords in any 15 minutes | to every address, for 15 minutes from the 100th, even to a right password |

So a stranger who knows a username shuts out only their own address, until wrong passwords from many addresses fill the account's count. A right password clears the count of its own address and the account's count. It does not open another address's lock.

The client address is the last address in `X-Forwarded-For` when the server's direct peer is a loopback or private address (the front door). From any other peer the header is ignored, and the peer's own address counts. A last entry that is not an address counts as the peer.

404 `User not found` comes only when no account has the username. Other errors: 400 `Invalid JSON payload`, 500 `internal error`.

## Google sign-in (Clerk): `POST /api/v1/auth/clerk[/complete]`

Clerk runs the Google sign-in and gives the browser a short-lived RS256 session JWT. Hop checks it against the issuer's JWKS (no Clerk SDK, no Clerk API key) and answers with its own session, the same one `/login` gives. Both routes are public: the Clerk token, then the signup ticket, is the credential. Bodies are read up to 16 KB.

Settings: `CLERK_ISSUER`, and optionally `CLERK_JWKS_URL` and `CLERK_AUTHORIZED_PARTIES`. With no `CLERK_ISSUER`, the server warns once at start. Both routes still read the body: bad JSON gets 400 `{"error":"invalid JSON payload"}`, and a JSON object gets 501 `{"error":"clerk auth not configured"}`.

### Step 1: exchange

```bash
curl -X POST http://localhost:3000/api/v1/auth/clerk \
  -H "Content-Type: application/json" \
  -d '{ "clerk_token": "<Clerk session JWT>" }'

# 200, the account exists, the same shape as /login:
# { "id", "username", "name", "email", "token": "<hop JWT>" }

# 200, first time on this server:
# { "needs_username": true, "signup_token": "<5-minute ticket>" }
```

### Step 2: complete (first time only)

```bash
curl -X POST http://localhost:3000/api/v1/auth/clerk/complete \
  -H "Content-Type: application/json" \
  -d '{ "signup_token": "<ticket>", "username": "sara_k", "name": "Sara Khan" }'

# 200, the same shape as /login:
# { "id", "username", "name", "email", "token": "<hop JWT>" }
```

- The Clerk identity and email come from the ticket, never from the body. The body picks the username (the register rules) and, optionally, the name.
- The name is cleaned with the register rule but never refused. A name that breaks the rule is stored empty, and the session then has `"name": ""`. Screens show the username instead.
- The session from these two routes leaves `email` out when it is empty. The Clerk token may carry no email, and the account then has none.
- The account gets the five built-in resources and no password. `/login` and the OAuth consent page refuse it. It signs in through Clerk, and a CLI signs in as it through the device flow.
- The ticket carries `purpose: "clerk-signup"`. It cannot be used as a session, and a session cannot be used as a ticket.

Errors are JSON `{"error": "..."}`:

| Status | `error` |
|---|---|
| 400 | `invalid JSON payload`, or a username rule text |
| 401 | `invalid clerk token`, `invalid or expired signup token`. The reason stays in the server log |
| 409 | `that username is already taken`, `this account is already linked to a hop user` (a ticket used twice), `this email is already registered` (another account has the Google email) |
| 501 | `clerk auth not configured` |
| 500 | `internal error` |

## `POST /api/v1/getUserByUsername`: find a person

```bash
curl -X POST http://localhost:3000/api/v1/getUserByUsername \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "username": "dana" }'

# 200 { "username": "dana", "name": "Dana Lee", "state": "none" }
# 404 User not found
```

An exact username, trimmed, case ignored. The reply has no id and no email. `state` is the caller's connection with that person: `none`, `sent` (the caller asked), `received` (they asked the caller), `connected`, or `self` for the caller's own username. Other errors: 400 `Invalid JSON payload`, 500 `internal error`.

## Connections

Only a connection can send a request to a person. Connecting takes an ask and an accept. The four POSTs take the other person as `{ "username": "..." }` and answer with that person and the state after the action, as `getUserByUsername` does.

Errors all four share: 400 `Invalid JSON payload`, 400 `username is required`, 404 `user not found` (a small u here, a capital U on `getUserByUsername`), 500 `internal error`.

### `GET /api/v1/connections`

```bash
curl http://localhost:3000/api/v1/connections -H "Authorization: Bearer <jwt>"
# 200 { "connections": [ { "username": "dana", "name": "Dana Lee", "state": "connected",
#                          "created_at": "...", "accepted_at": "..." } ] }
```

One row per person, ordered by username. `state` is `connected`, `received` or `sent`. `accepted_at` is null while the ask waits. `[]` when none.

### `POST /api/v1/connections/request`: ask to connect

```bash
curl -X POST http://localhost:3000/api/v1/connections/request \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "username": "dana" }'
# 200 { "username": "dana", "name": "Dana Lee", "state": "sent" }
```

If the other person had already asked the caller, this accepts the pair and answers `connected`. Asking again changes nothing. 400 `you cannot connect with yourself`.

### `POST /api/v1/connections/accept`, `POST /api/v1/connections/decline`, `POST /api/v1/connections/remove`

```bash
curl -X POST http://localhost:3000/api/v1/connections/accept \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "username": "dana" }'
# 200 { "username": "dana", "name": "Dana Lee", "state": "connected" }
# decline and remove take the same body
```

| Route | Does | `state` after | 404 when |
|---|---|---|---|
| `POST /api/v1/connections/accept` | Accepts the ask the named person sent the caller | `connected` | `connection request not found`: no such ask |
| `POST /api/v1/connections/decline` | Declines their ask, or cancels the caller's own | `none` | `connection request not found` |
| `POST /api/v1/connections/remove` | Ends the connection | `none` | `connection not found`: the two are not connected |

Remove works in both directions, in one transaction: each one's rules about the other are revoked, the grants each holds on the other's resources are deleted, the access requests still waiting between them are rejected, and the requests waiting on those become `denied` with `You are not connected to this person.` The connection itself goes first. An access request filed or approved at the same moment either lands first and is cleared with the rest, or finds no connection. A filing that finds none files nothing, and the request is refused with `You are not connected to this person.` An approve that finds none changes nothing and answers `request already decided`. On a MySQL deadlock it tries again, up to three tries in all.

## `/mcp`: the agent's connection

Streamable HTTP MCP: one MCP server named `hop`, version `0.1.0`, with four tools: `hop`, `hop_status`, `hop_setup` and `hop_sync_capabilities`. It is stateless: the server keeps no MCP session between requests, and every tool reads the caller from its own request. The reply to `initialize` still carries an `Mcp-Session-Id` header, but the server does not keep it. The MCP SDK handles the methods on the one path. POST carries JSON-RPC. GET answers 405 `Method Not Allowed` with `Allow: POST`, as there is no event stream, or 400 when its `Accept` header does not take `text/event-stream`. DELETE answers 204 and ends nothing, or 400 with no `Mcp-Session-Id` header. No JWT, no CORS.

```bash
claude mcp add --transport http --scope user hop http://localhost:3000/mcp \
  --header "Authorization: Bearer hop_…"   # a key from /api/v1/keys or a pairing code

curl -i -X POST http://localhost:3000/mcp
# 401 WWW-Authenticate: Bearer resource_metadata="http://127.0.0.1:3000/.well-known/oauth-protected-resource"
# authentication required — connect with a hop API key or authorize via OAuth
```

### Who is calling

A gate in front of `/mcp` checks the credential of every request, whatever its method. Every tool then runs the same check again.

| The request has | Who the caller is |
|---|---|
| `Authorization: Bearer hop_...` | An API key. Its SHA-256 is looked up among keys not revoked. The caller is the key's owner, and the key's `last_used_at` is set |
| `Authorization: Bearer <anything else>` | Checked as an OAuth access token: an HMAC signature with the OAuth signing key (hop signs with HS256, and HS384 and HS512 pass too), audience `<PUBLIC_BASE_URL>/mcp`, a subject, and an expiry that has not passed. The caller is the account the token names |
| Only `X-Hop-Sender: <username>` | That user, but only with `DEV_TRUST_HEADER=true`, for local tests. With an `Authorization` header present it is never read |

A request with no caller gets HTTP 401 with the `WWW-Authenticate` header shown above, and nothing runs. That is so with no credential, and with one that is wrong, revoked or expired. The header points an OAuth client at the OAuth flow. The 401 is also how an OAuth client learns that its access token is no good: it can get a new one with its refresh token (`POST /oauth/token`) and send the request again. The body of the 401 says why:

| Body | When |
|---|---|
| `authentication required — connect with a hop API key or authorize via OAuth` | No `Authorization` header, and no `X-Hop-Sender` header that is trusted |
| `Authorization header must be 'Bearer <credential>'` | An `Authorization` header that is not `Bearer` and a credential |
| `invalid or revoked API key` | A `hop_...` key that is unknown or revoked |
| `invalid credential — present a hop API key (hop_…) or a valid OAuth access token` | Any other credential that is not a valid access token: expired, with no expiry, signed with another key, or made for another audience |
| `api key owner not found`, `token subject not found` | The account of the key or of the token does not exist |
| `unknown sender "<x>"` | `X-Hop-Sender` names no user, with `DEV_TRUST_HEADER=true` |

When the server cannot do the lookup, such as with the database down, the answer is 500 `internal error` with no `WWW-Authenticate` header. A 500 does not tell a client that its credential is bad.

The check inside a tool can fail only when something changes between the two checks, such as a key revoked in that moment. The tool then answers the same text as an error, after `hop error: `. A check that fails on hop's side there, such as a lookup with the database down, answers `hop error: something went wrong on hop's side. Try again in a moment.` in all four tools, and the error goes to the server log only.

### The `hop` tool

Input: `message`, one string that names the person and says what should happen, such as `on dana's calendar, what is on Friday?`.

The tool answers in one of three ways:

- **text**: plain, not marked as an error.
- **refusal**: the bare sentence, marked as an error.
- **error**: `hop error: <text>`, marked as an error.

The checks, in order, once the gate has let the request in: a request with no caller got its 401 before any of them. The first one that stops the request gives the answer.

| # | Check | Stops when | The sender gets |
|---|---|---|---|
| 1 | The message | It is empty, or over 4096 bytes | error `message is empty`, or `message too large: <n> bytes (max 4096)` |
| 2 | Who is calling, checked again | The credential stopped being valid after the gate: see above | error |
| | Then the limit: at most 300 requests from the caller in any 24 hours, counted in the request log, whatever their state. `hop_setup`'s test requests count too. It is a constant, not a setting | 300 already | refusal `You have sent too many requests in the last 24 hours. Try again later.` No row is written |
| | | The count fails | error `the request limit could not be checked. Try again later.` |
| 3 | Who the request is for: the model reads the name (model call 1) | No name | error `invalid request: the message names no recipient — say who you're hopping to (e.g. "on aditya's calendar…")` |
| | | The name is over 255 bytes | error `invalid request: the recipient name is too long` |
| 4 | The name to a person, in this order: the caller's own username, an accepted connection's exact username, the accepted connections whose name, or one word of it, equals the name (case ignored), then a stranger's exact username, which step 5 refuses | Nobody matches | error `invalid request: unknown recipient "<name>" — not a username or one of your connections` |
| | | Several connections match | error `invalid request: recipient "<name>" matches several of your connections: <username> (<Name>), ... — say the username` |
| 5 | Connection. Skipped for the caller's own resources | Not connected | refusal `You are not connected to this person.` |
| 6 | What is asked: the model maps the message onto the person's resources and permissions (model call 2) | Nothing fits | error `invalid request: no catalog resource fits the request` (the model's reason may follow after a colon), `invalid request: resource "<type>" is not in the receiver's catalog`, or `invalid request: resource "<type>" does not offer action "<action>"` |
| 7 | Connection again, in case it was removed during the model call | Not connected | refusal `You are not connected to this person.` |
| 8 | The person has a resource of that type. Only a custom type can be missing | No | error `invalid request: <name> has no "<type>" resource enabled` |
| 9 | Grant: the caller's own resource, or a live grant | Allowed | Go to 11 |
| 10 | Rule, only with no live grant and `RULES_ENABLED` on: the newest active rule about this person, resource and permission that covers this moment | Deny. A deny on `read` also answers `write` | refusal `Denied by the owner.` |
| | | Allow | A grant is made that ends when the rule ends. Go to 11 |
| | | No rule | Go to 12 |
| 11 | Prompt-injection screen: six fixed patterns, on the raw message, then on the model's cleaned instruction | A pattern matches | error `DENIED by <name> — message contains a prompt-injection attempt (instruction-override pattern)` |
| | | Clean | The request is sent: see "Sent" |
| 12 | No grant | | The request waits for the owner: see "Waiting for the owner" |

- From step 5 on, `<name>` in a reply is the username the name resolved to, not the word in the message.
- When the model cannot read the request at step 3 or 6, for example because it is down, the answer is error `the request could not be read right now. Try again in a moment.` The request is stored as `failed` with that sentence, and the error itself goes to the server log only.
- Any other failure on hop's side, such as a database error, answers error `something went wrong on hop's side. Try again in a moment.` The request is stored as `failed` with that sentence, and the error goes to the server log only. A failed rule check answers the same, with no word about rules. When a request that would wait for the owner, be sent or be queued cannot be recorded, the answer is the same and no row is written. When any other request's row cannot be written, such as an invalid, refused, failed or UNDELIVERABLE request, or one the prompt-injection screen stopped, the sender still gets its usual answer. The error goes to the server log only.
- The sender never sees a rule's text or id. A rule's deny and the owner's reject read the same.
- Every call that passes step 2 writes one row in `hops`, the request log. A call stopped at the limit, or whose count fails, writes none. A request to someone who is not a connection is in the sender's log only, and the owner gets no prompt.
- There is no guard against a retried call: a retried write request runs twice (`docs/research/write-concurrency.md`).

**Waiting for the owner (step 12).** The request goes to no receiver, whatever the owner's receiver is. The server stores it as `pending_approval`, files an access request for this sender, resource and permission, or joins the one that is waiting, and answers at once with this text:

```
Access request not approved yet.
You don't hold <type>/<action> on <name> yet. Access request <request id> (filed|already pending). <name> can approve it on their hop dashboard or on the notification on their computer (grants default to a 1h TTL); resend the hop afterwards. hop <hop id> recorded.
```

The reply holds no user id of either person, and not the instruction that hop made of the message.

The owner answers on the dashboard (`POST /api/v1/requests/decide`), or on the notification of their hop daemon on pull (`POST /api/v1/daemon/requests/{id}/decide`). That daemon learns of each new access request at most once, through its poll with `asks=1`, and only while it is still `pending`. A repeat brings no second notification. An approval makes a grant and runs nothing: the sender sends again, and the new request goes through on the grant, after the prompt-injection screen at step 11. A reject refuses the waiting requests with `Denied by the owner.`

- An access request is filed only while the two are connected. If the connection was removed after step 7, nothing is filed, the request is stored as `denied`, and the sender gets the refusal `You are not connected to this person.`
- If the filing fails for another reason, the request is stored as `failed` with `something went wrong on hop's side. Try again in a moment.`, and the sender gets that error.
- A repeat that joins an access request the owner answers at that same moment gets that answer in its first reply. After an approve: text `Access request approved. <name> approved the <type>/<action> access request. Resend the hop: this one was not sent.` After a reject: the refusal `Denied by the owner.` After a removed connection: the refusal `You are not connected to this person.`

**Sent (step 11 passed).** By the owner's receiver:

| Receiver | What happens, and what the sender gets |
|---|---|
| None registered | text `ALLOWED but UNDELIVERABLE — <name> has no daemon registered to receive hops. hop <id> recorded as failed.` |
| Pull daemon | The request is queued for the daemon's next poll, and the tool waits up to 75 seconds. If no answer comes: text `QUEUED — your <type>/<action> request is waiting for <name>'s daemon (it runs the moment the daemon polls in; the hop fails automatically if nothing picks it up within ~10 minutes). Call the hop_status tool with hop_id "<id>" to fetch the result.` A request whose access ends before the poll picks it up (a revoke, the grant's end, a removed connection) is not handed out: it fails with `The access ended before this request was picked up. Send it again.` A sender still waiting gets that sentence as a refusal. |
| Push daemon, Hermes agent, generic agent in `sync` mode | One HTTP call to the receiver, up to 120 seconds. text `DONE — <name>'s agent handled your <type>/<action> request.`, a blank line, then the answer. Or text `DECLINED — <name>'s agent declined the request.`, a blank line, then the answer. Or error `<name>'s daemon could not handle the request: <text>`, where an empty text reads `receiver reported an error (no detail)`. A receiver that cannot be reached or does not answer, or an agent's empty reply: the refusal `<name>'s receiver could not be reached or did not answer.` |
| OpenClaw agent, generic agent in `async` mode | The trigger carries a callback URL and a one-use token (see the callback section), and the tool waits until 75 seconds after the trigger was sent. If no answer comes: text `DELIVERED — <name>'s agent accepted your <type>/<action> request and is still working on it.`, then on a new line `hop <id> stays in flight (it fails automatically if no answer arrives within ~10 minutes). Call the hop_status tool with hop_id "<id>" to fetch the result.` A failed trigger: the refusal `<name>'s receiver could not be reached or did not answer.` An answer that reached the callback before the trigger call failed stands: the request keeps it, and the sender gets it. |

A receiver that could not be reached is stored as `failed` with that same sentence, but only while the request is still `dispatched`. The real error goes only to the server log, as `dispatch failed`, with the password and the query of every URL in it masked.

A request already sent finishes even when the sender stops their call: the receiver's answer is kept, and `hop_status` gives it.

**The wait.** The tool looks at the request every 2 seconds, for up to 75 seconds. For an async agent the 75 seconds count from the trigger, so a slow acknowledgement shortens the wait. At the end the tool looks once more, so an answer that came in during a slow acknowledgement is still the reply. An answer in time gives the `DONE` or `DECLINED` text, or error `<name>'s agent could not handle the request: <reason>` (also for a daemon). The one exception: a queued request whose access ended before the poll picked it up gives the refusal `The access ended before this request was picked up. Send it again.`, with no `hop error: ` and nothing in front. The server fails a request that sits queued or dispatched for 10 minutes with no change.

**Long answers.** The server stores an answer of at most 65,535 bytes, one byte under 64 KB. Each run of bytes that are not valid UTF-8 becomes one U+FFFD (`�`) first. It cuts a longer one, from any receiver: it keeps the whole characters that fit in 65,521 bytes and adds `…[truncated]` (14 bytes). The cut answer is stored, and it is what the sender gets, in the `hop` call or from `hop_status`. A receiver's failure reason is cut the same way. The cut works only on what the server reads: at most 1 MB of a push daemon's or an agent's reply, and 128 KB of a callback body. A push daemon's reply over 1 MB fails the request. A callback body over 128 KB gets 400 `invalid JSON payload` and records nothing. JSON that writes each non-ASCII character as an escape can make a body two or three times the size of its answer.

**Model calls.** The `hop` tool calls the model twice per request: for the recipient (step 3) and for the classification (step 6). Each is retried once when the model's JSON is bad. A request to someone who is not a connection stops after one call. The model is `ANTHROPIC_MODEL`, default `claude-haiku-4-5`. Nothing else on `/mcp` calls a model: not the connection, grant and rule checks, not the injection screen, not the other three tools. With the model down, every request fails at step 3.

### `hop_status`

Input: `hop_id`, from an earlier `hop` reply. It answers only about the caller's own requests: sent by the same account, with any of its keys, an OAuth token or the dev header. An unknown id and someone else's request both answer error `no such hop (or it isn't yours)`. Other errors: `hop_id is empty`, `something went wrong on hop's side. Try again in a moment.` when a lookup fails, and the "who is calling" texts.

Every answer is text, a refusal too. `<name>` is the username of the person the request went to. When the request has no receiver, such as a name that matched nobody, it is the name the model read. The answer starts by the request's state:

| State | The answer starts with |
|---|---|
| `responded` | `DONE — ` and the answer |
| `declined` | `DECLINED — ` and the answer |
| `pending_approval`, its ask waiting | `Access request not approved yet.`, then asks the sender to send again once the owner approves |
| `pending_approval`, its ask approved | `Access request approved.`, then asks the sender to send again: this one was not sent |
| `dispatched` | `IN FLIGHT — ` |
| `queued` | `QUEUED — ` |
| `denied` | The stored sentence alone: `Denied by the owner.` or `You are not connected to this person.` For the injection screen: `DENIED — message contains a prompt-injection attempt (instruction-override pattern)` |
| `failed`, `invalid` | `FAILED — <reason>`, `INVALID — <reason>` |

An approval, on the dashboard or on the notification, does not send the waiting request. From then on `hop_status` answers `Access request approved. <name> approved the <type>/<action> access request. Resend the hop: this one was not sent.` about it, and about each repeat that joined its ask. The sender sends again, and the new request goes through.

### `hop_setup`

Input: `webhook_url` and `adapter` (`openclaw`, `hermes` or `generic`; empty means `generic`), both required, `inbound_token` (needed for `openclaw` and `hermes`) and `mode` (`generic` only: `sync`, the default, or `async`).

- It registers the caller's agent as their receiver (`kind` `agent`, `transport` `push`), with the checks of `POST /api/v1/daemon`. A user has one receiver, so this replaces a daemon they had. A refused registration answers error `registration: <reason>`.
- Then it sends a test request to that agent: a request from the caller to themselves on `calendar`/`read`, asking the agent to reply `READY`. In `sync` mode the reply proves it. In `async` mode the tool waits up to 60 seconds for the callback.
- The answer starts with `CONNECTED ✓` when the round trip works, and with `PARTIALLY VERIFIED — ` when an async trigger was accepted but no callback came in 60 seconds. Otherwise it is an error.
- The registration is saved before the test, and it stays saved when the test fails. Such an error starts with `Registration saved`.
- After the registration is saved, a failure on hop's side answers error `registration saved, but something went wrong on hop's side. Try again in a moment.` In the async test, once the `Registration saved (...)` text is made, it answers that text followed by `But something went wrong on hop's side. Try again in a moment.` The error goes to the server log only. A refused registration still answers `registration: <reason>`. A database error while the registration is saved answers the same way, with the error's own text, because the tool cannot tell it from a refusal.
- With the `generic` adapter, the answer's `Registration saved (...)` part is followed by the registration's new secret, shown this once: `Your hop secret, shown once: <64 hex>. hop sends it in the X-Hop-Secret header of every request. Refuse a request without it.` Each run makes a new secret, so each answer shows its own. `openclaw` and `hermes` get none: hop calls them with their own `inbound_token`.

### `hop_sync_capabilities`

Input: `tools`, a list of `{ "name", "description" }`, at most 200.

- It replaces the caller's stored list and maps the names onto the five built-in resources by fixed word parts. The answer starts with `SYNCED — recorded <n> tools.`
- Names that differ only in case count once, and the first is kept. Names that differ only in accents are stored once too, but `<n>` counts each of them.
- Advisory only: it never changes a grant, and no screen or check reads the list.
- Errors include `too many tools: <n> (max 200)` and `no valid tool names in the manifest`. An empty list is an error too. A save that fails answers `something went wrong on hop's side. Try again in a moment.`

## Access flow: request, decision, grant

Only a grant lets a request through. With no live grant, a rule may answer first for the owner (the `hop` tool, step 10): a deny refuses, an allow makes a grant, and nothing is filed. Otherwise the request files an access request (step 12), and the owner decides, on the dashboard or on the notification of their hop daemon. Every route here takes the requester, owner or approver from the token.

### `GET /api/v1/requests`: the requests waiting on me

```bash
curl http://localhost:3000/api/v1/requests -H "Authorization: Bearer <jwt>"
# 200 { "pending": [ { "id", "requester_id", "requester_username", "resource_id",
#                      "resource_type", "permission", "hop_id", "status": "pending",
#                      "created_at", "decided_at": null } ] }
```

The access requests on the caller's resources that wait for a decision, oldest first. `hop_id` is the request that filed it, left out when there is none. `[]` when none. 404 `user not found` only for a token whose user is gone; 500 `internal error`.

### `POST /api/v1/requests/decide`: approve or reject

```bash
curl -X POST http://localhost:3000/api/v1/requests/decide \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "request_id": "uuid", "decision": "approve", "ttl_hours": 1 }'
# 200 approve: { "request_id": "uuid", "status": "approved", "expires_at": "..." }
# 200 reject:  { "request_id": "uuid", "status": "rejected" }
```

| Field | Values |
|---|---|
| `request_id` | Required |
| `decision` | Required: `approve` or `reject` |
| `ttl_hours` | Optional, read on approve only. Left out: 1 hour. `-1`: forever. `0` and anything below `-1` are refused. So is a value that would end the grant after 2038-01-19 03:14:07 UTC, and the access request stays pending |

- Only the owner of the resource decides, and only once.
- Approve: in one transaction, and only while the two are connected, the access request becomes approved and the grant is made. With no connection, nothing changes, and the answer is 400 `request already decided`. If the grant exists, it gets the new end, even when its old end was later or it had none, and it becomes the owner's: `made_by` `owner` and no `rule_id`. The stored expiry is computed in SQL from `NOW()`. The reply's `expires_at` is the server's own copy, left out for forever. The waiting request is not run: the sender sends again.
- Reject: in one transaction, the access request becomes rejected, and the requests waiting on it become `denied` with `Denied by the owner.`

Errors:

- 400 `Invalid JSON payload`, `request_id and decision are required`, `decision must be approve or reject`, `request already decided`, `ttl_hours must be positive or -1 for forever`, `ttl_hours is too long: a grant must end by 2038-01-19, or use -1 for forever`
- 403 `only the resource owner can decide this request`
- 404 `request not found`
- 500 `internal error`

The owner's daemon answers through the same decision with `POST /api/v1/daemon/requests/{id}/decide`.

### `GET /api/v1/grants`: who can reach my resources

```bash
curl http://localhost:3000/api/v1/grants -H "Authorization: Bearer <jwt>"
# 200 { "grants": [ { "grantee_id", "grantee_username", "resource_id", "resource_type",
#                     "permission", "created_at", "expires_at", "made_by", "rule_id" } ] }
```

Every grant on the caller's resources, newest first. `expires_at` null means forever. `made_by` is `owner` (an approval) or `rule` (an allow rule answered). `rule_id` is that rule's id, and null when the owner made the grant. The list also holds grants whose time has passed. The grant check treats them as not live. `[]` when none. 404 `user not found` only for a token whose user is gone; 500 `internal error`.

### `POST /api/v1/grants/revoke`: revoke one grant, or all grants of a person

```bash
# revoke ONE grant (resource_type and permission given together)
curl -X POST http://localhost:3000/api/v1/grants/revoke \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "grantee_username": "dana", "resource_type": "calendar", "permission": "read" }'
# 200 { "status": "revoked" }

# revoke ALL grants this person holds on your resources (leave both out)
curl -X POST http://localhost:3000/api/v1/grants/revoke \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "grantee_username": "dana" }'
# 200 { "status": "revoked" }
```

- `grantee_username` is required. `resource_type` and `permission` come together or not at all.
- Both forms reach only the caller's own resources. Revoking a grant that is gone still answers `revoked`.
- A grant a rule made is deleted the same way. The rule stays, and it can make a new grant at the person's next request.
- Errors: 400 `Invalid JSON payload`, `grantee_username is required`, `resource_type and permission must be given together, or both omitted to revoke all`; 404 `grantee not found`, `unknown resource type`, `receiver has no such resource`, `unknown permission for this resource type`; 500 `internal error`.

### `GET /api/v1/access/check`: does a live grant exist?

```bash
curl "http://localhost:3000/api/v1/access/check?receiver=dana&resource_type=calendar&permission=read" \
  -H "Authorization: Bearer <jwt>"
# 200 { "allowed": true, "reason": "grant" }     reasons: owner | grant | no live grant
```

The requester is the caller. The caller's own resources are always allowed (`owner`). An expired grant fails. It reads grants only: no rule and no connection check. Only the receiver learns what is in their catalog: for anyone else, a type or permission the receiver does not have answers 200 `{ "allowed": false, "reason": "no live grant" }`, the same as no grant. Errors: 400 `receiver, resource_type and permission query parameters are required`; 404 `requester not found`, `receiver not found`, and, for the caller's own resources only, `unknown resource type`, `receiver has no such resource`, `unknown permission for this resource type`; 500 `internal error` when a lookup fails.

### `GET /api/v1/resources`: my resources

```bash
curl http://localhost:3000/api/v1/resources -H "Authorization: Bearer <jwt>"
# 200 { "resources": [ { "type_id": 1, "type": "calendar", "custom": false,
#                        "verbs": [ { "id": 1, "name": "read" }, { "id": 2, "name": "write" } ] } ] }
```

The caller's catalog: the five built-ins, then the caller's custom types, each with its permissions (`verbs`). The built-ins are `calendar`, `documents`, `reminder` and `notes`, each with `read` and `write`, and `contacts` with `read`. The `hop` tool classifies a request against the receiver's catalog. 404 `user not found` only for a token whose user is gone; 500 `internal error`.

### `POST /api/v1/resources/types`: make a custom resource type

```bash
curl -X POST http://localhost:3000/api/v1/resources/types \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "name": "door", "verbs": ["open", "close"] }'
# 200 { "type_id", "type": "door", "custom": true,
#       "verbs": [ { "id", "name": "open" }, { "id", "name": "close" } ] }
```

- `name`: a letter, then letters, digits or `_`, at most 64 characters. It must not match a built-in or one of the caller's own types, case ignored.
- `verbs`: each is lowercased and must match `[a-z][a-z0-9_]{0,30}`. Empty ones and repeats are dropped. At least one must be left, and at most 10.
- An owner can make at most 20 types of their own. Every type and verb goes into the model's prompt for each request to the owner, so both are capped. The cap holds for creates sent at the same moment too: the name check, the count and the insert run one at a time in one server process. A second server process would keep its own lock.
- It adds the type, its verbs and the caller's own resource of that type. A grant can then name it, and the `hop` tool can classify a request against it. A rule cannot name a custom type.
- Errors, as plain text: 400 `Invalid JSON payload`, `name must start with a letter and use only letters, digits, and underscores (max 64 chars)`, `at least one verb is required`, `verbs must match [a-z][a-z0-9_]{0,30} (got "X")`, `a resource type can have at most 10 verbs`, `a resource type with that name already exists: "X" is a builtin type`, `a resource type with that name already exists: you already defined "X"`, `you can make at most 20 resource types of your own`; 500 `creating the resource type failed`.

## Daemon: the owner's receiver

A user has one receiver: the hop daemon, or their own agent reached at its webhook. `docs/daemon.md` describes the hop daemon and its wire format.

### `POST /api/v1/daemon`: register my receiver (the secret is shown once)

```bash
# the hop daemon, polling the server (no open port)
curl -X POST http://localhost:3000/api/v1/daemon \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "kind": "daemon", "transport": "pull" }'
# 200 { "endpoint_url": "", "secret": "<64 hex, shown ONCE>", "kind": "daemon",
#       "transport": "pull", "status": "registered" }      # "rotated" when one existed

# an OpenClaw agent (async)
curl -X POST http://localhost:3000/api/v1/daemon \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "kind": "agent", "endpoint_url": "https://claw.example.com",
        "adapter": "openclaw", "inbound_token": "<hooks.token>" }'
# 200 { "endpoint_url": "https://claw.example.com", "secret": "<64 hex>", "kind": "agent",
#       "adapter": "openclaw", "mode": "async", "transport": "push", "status": "registered" }
```

| Field | Values |
|---|---|
| `kind` | `daemon` (default): the hop daemon. `agent`: the person's own agent |
| `transport` | `push` (default): the server calls `endpoint_url`. `pull`: the daemon polls `GET /api/v1/daemon/jobs`. `pull` is for `kind` `daemon` only |
| `endpoint_url` | Required for `push`: an absolute `http` or `https` URL with a host, at most 2048 characters. Ignored and stored empty for `pull` |
| `adapter` | `kind` `agent` only: `generic` (default), `openclaw` or `hermes` |
| `mode` | `kind` `agent` only: `sync` or `async`. `generic` takes either, default `sync`. `openclaw` is always `async` and `hermes` always `sync`, so another value for them is a 400 |
| `inbound_token` | The agent's own trigger credential: OpenClaw `hooks.token`, Hermes `API_SERVER_KEY`. Required for `openclaw` and `hermes`, refused for `generic`. At most 300 bytes |

- `adapter` and `mode` are in the reply for `kind` `agent` only.
- The server makes a new 64-character secret on every registration. The old one stops working, and a poll waiting with it ends with 401 at once. The secret and the `inbound_token` are stored encrypted with `ENCRYPTION_KEY` (AES-256-GCM), or as plain text when `ENCRYPTION_KEY` is unset. Neither is shown again.
- `status` is `rotated` when the user had a registration, one the server cannot read too (such as a secret sealed with another `ENCRYPTION_KEY`). The new registration replaces it.
- A registration clears `last_seen`.
- With `ALLOW_PRIVATE_ENDPOINTS=false` (or `0`, `off`, `no`, in any case; the default is `true`), an `endpoint_url` on a loopback, private, link-local or unspecified address, or with the host `localhost`, `*.localhost`, `*.local` or `*.internal`, is refused. Dots at the end of the host are ignored, so `localhost.` counts as `localhost` and `127.0.0.1.` as `127.0.0.1`. This check reads only the URL, so a name that resolves to such an address is registered.
- With the same setting the server checks again each time it connects to a receiver, on the address it really connects to: after the name is looked up, and for every redirect the receiver answers with. A loopback, private, link-local or unspecified address is refused, IPv4 or IPv6. So are Azure's platform address `168.63.129.16` and every address on the server's own network interfaces, a public one too. The call then fails as a network error does, with an error that ends in `refused: this server does not connect to private or internal addresses`. The owner reads it in `hop_setup`'s answer. A sender reads only `<name>'s receiver could not be reached or did not answer.`, and the error goes to the server log. An address in `100.64.0.0/10` (a tailnet) is none of these, so it connects, unless it is the server's own. With `ALLOW_PRIVATE_ENDPOINTS=true` nothing is checked.
- `hop_setup` on `/mcp` registers an agent the same way.

How the server reaches each receiver:

| Receiver | Call |
|---|---|
| `daemon`, `push` | `POST {endpoint_url}/hop` with `X-Hop-Secret` (`docs/daemon.md`) |
| `daemon`, `pull` | None: the daemon polls |
| `agent`, `generic` | `POST {endpoint_url}` as registered, with `X-Hop-Secret` and `{ "hop_id", "from", "scope", "instruction" }`, plus `callback_url` and `callback_token` in `async` mode. In `sync` mode the answer is `response_text`, `text` or `result` from a JSON reply, or else the raw body |
| `agent`, `openclaw` | `POST {endpoint_url}/hooks/agent` with `Authorization: Bearer <inbound_token>`. The answer comes later to the callback |
| `agent`, `hermes` | `POST {endpoint_url}/v1/chat/completions` with `Authorization: Bearer <inbound_token>`. The answer is `choices[0].message.content` in the reply. Empty content is an empty reply, which fails the request. A reply with no `choices` is read as for `generic` |

For `/hop`, `/hooks/agent` and `/v1/chat/completions`, the server adds the path to the URL's path, in front of any query, and only when the path does not already end with it. Every `/` at the end of the path is dropped first. So `https://host/base?token=abc` is called at `https://host/base/hop?token=abc`. A path written with escapes, such as `%2F`, stays as written. The generic adapter uses the URL exactly as registered.

Errors: 400 `Invalid JSON payload` and these texts:

- `kind must be "daemon" or "agent"`
- `transport must be "push" or "pull"`
- `transport "pull" is for kind "daemon" — agent registrations are push (they are reached at their trigger URL)`
- `endpoint_url must be a valid http(s) URL`
- `endpoint_url is too long (at most 2048 characters)`
- `endpoint_url points at a private/internal address — a hosted broker only dispatches to publicly reachable endpoints`
- `adapter must be "generic", "openclaw", or "hermes"`
- `mode must be "sync" or "async" (openclaw is async-only, hermes sync-only — omit mode for those)`
- `inbound_token is required for the openclaw/hermes adapters (the agent's own trigger credential: OpenClaw hooks.token / Hermes API_SERVER_KEY)`
- `inbound_token is only for the openclaw/hermes adapters — the generic adapter authenticates with the hop-generated secret`
- `inbound_token is too long (at most 300 bytes)`

A value too long is refused, never cut, and nothing is stored. 500 `internal error` for anything else.

### `GET /api/v1/daemon`: my registration (never the secret)

```bash
curl http://localhost:3000/api/v1/daemon -H "Authorization: Bearer <jwt>"
# 200 { "registered": true, "endpoint_url": "...", "kind": "daemon|agent",
#       "adapter": "generic|openclaw|hermes", "mode": "sync|async",
#       "transport": "push|pull", "last_seen": "...", "updated_at": "..." }
# 200 { "registered": false }
```

An empty field is left out: `endpoint_url` for a pull daemon, `adapter` and `mode` for a daemon, `last_seen` until the receiver is first seen. A new registration clears `last_seen`, so it is left out until the new receiver is seen. It is set when a call to the receiver succeeds, when `hop_setup`'s test reaches the agent, on every poll of a pull daemon, and on every result the server records. For a pull daemon it is a heartbeat.

Errors: 500 `internal error` when the server cannot read the registration, such as a secret sealed with another `ENCRYPTION_KEY`.

### `GET /api/v1/daemon/jobs?wait=50&asks=1`: the pull daemon's poll

```bash
curl "http://localhost:3000/api/v1/daemon/jobs?wait=50&asks=1" \
  -H "X-Hop-User: sara_k" -H "X-Hop-Secret: <secret>"
# 200, a job:
#     { "schema_version": 1, "hop_id": "uuid",
#       "from": { "user_id": "uuid", "username": "dana" }, "to_user_id": "uuid",
#       "scope": { "resource_type": "calendar", "action": "read" },
#       "message": "<the cleaned instruction>" }
# 200, an ask, only with asks=1:
#     { "ask": { "request_id": "uuid", "sender": "dana", "sender_name": "Dana Lee",
#                "scope": "calendar/read" } }
# 204 nothing came in during the wait
```

- The daemon secret, no CORS. Only for `transport` `pull`.
- `wait` is how many seconds the server holds the poll open: 0 to 50. Left out, not a number, or above 50 means 50. Below 0 means 0.
- A job is a request that may run: the sender holds a grant, or it is the owner's own. The claim checks this again, so a request whose access ended while it was queued is not handed out: it fails with `The access ended before this request was picked up. Send it again.`, and the next one is tried. A 200 with a job hands over one request: it moves from `queued` to `dispatched`. The job has the shape of a push call (`docs/daemon.md`), always with `schema_version` 1.
- `sender_name` is the asker's display name as Hop's sentences show it. It is empty when the account has none, when the name mixes letters of more than one script (Han, Hiragana and Katakana count as one), or when it holds a Hangul filler (U+115F, U+1160, U+3164, U+FFA0), a letter that shows as a blank.
- `asks` is read only when it is exactly `1`. Then, when no job waits, the poll may answer with an ask: the oldest access request on the owner's resources that is still `pending` and that no poll has handed out yet. Each ask is handed out once. It carries no request: no hop id and no message. The daemon shows the owner a notification and sends the answer to `POST /api/v1/daemon/requests/{id}/decide`, with `{id}` = `request_id`. Without the flag a poll never gets an ask.
- A new job, or a new access request, wakes a waiting poll at once.
- A new registration wakes it too. A poll that was waiting with the old secret, or whose user no longer has a receiver, then ends with 401 and gets nothing.
- Every poll, empty or not, sets `last_seen`.
- `HEAD` gets 405 `Method not allowed` with `Allow: GET`, before the secret is read.
- Errors: 400 `this registration is push-transport — polling is for transport=pull daemons`; 401 `unknown daemon or bad secret`, only for a missing header, an unknown user, a user with no receiver, a wrong secret or an agent's registration; 500 `internal error` when the server cannot check the secret, such as with the database down or a secret it cannot open. The hop daemon stops on a 401, and on a 500 it polls again after a pause.

### `POST /api/v1/daemon/jobs/{id}/result`: the daemon's answer

```bash
curl -X POST http://localhost:3000/api/v1/daemon/jobs/<hop_id>/result \
  -H "X-Hop-User: sara_k" -H "X-Hop-Secret: <secret>" \
  -H "Content-Type: application/json" \
  -d '{ "status": "ok", "response_text": "Two meetings tomorrow.", "artifact_count": 0 }'
# 200 { "status": "recorded" }
```

- `{id}` is the job's `hop_id`. The daemon secret, no CORS.
- `status` is `ok`, `declined` or `error`. The request becomes `responded`, `declined` or `failed`. With `error`, `response_text` is the reason, and an empty one becomes `receiver reported an error (no detail)`.
- A `response_text` longer than 65,535 bytes is cut to the whole characters that fit in 65,521 bytes, with `…[truncated]` added, and recorded.
- A result counts once: the request must be `dispatched` to this daemon's owner.
- Errors: 400 `Invalid JSON payload`, `status must be "ok", "declined", or "error"`, and the poll's 400 for a push registration's secret; 401 `unknown daemon or bad secret`; 404 `no such hop for this receiver`; 409 `this hop already has its result (results are one-use)`; 500 `internal error`.

### `POST /api/v1/daemon/requests/{id}/decide`: the owner's answer on the notification

The daemon sends the owner's answer to an ask here. The daemon secret stands in for the JWT, and the decision is made as the daemon's owner, with the dashboard's code. No CORS. `{id}` is the access request id, the ask's `request_id`.

```bash
curl -X POST http://localhost:3000/api/v1/daemon/requests/<request_id>/decide \
  -H "X-Hop-User: sara_k" -H "X-Hop-Secret: <secret>" \
  -H "Content-Type: application/json" \
  -d '{ "decision": "approve", "ttl_hours": 1 }'
# 200 { "status": "ok" }
```

| Field | Values |
|---|---|
| `decision` | `approve` or `reject` |
| `ttl_hours` | Optional, as on the dashboard: left out is 1 hour, `-1` is forever, and the grant must end by 2038-01-19 03:14:07 UTC |

- An approve is the dashboard's approve: in one transaction, and only while the two are connected, the access request becomes approved and the grant is made. Nothing runs: the sender sends again, and the new request goes through on the grant.
- A reject is the dashboard's reject: the access request becomes rejected, and the requests waiting on it become `denied` with `Denied by the owner.`
- Errors: 401 `unknown daemon or bad secret`; 400 the poll's text for a push registration's secret; 400 `bad request body`. The refusals of the dashboard's decide are all 400 here, with the same text: `decision must be approve or reject`, `request not found` (404 on the dashboard), `request already decided`, `only the resource owner can decide this request` (403 on the dashboard), `ttl_hours must be positive or -1 for forever`, `ttl_hours is too long: a grant must end by 2038-01-19, or use -1 for forever`. 500 `internal error` when the server cannot check the secret, and for anything else.

## Async-reply callback

### `POST /api/v1/hops/{id}/response`: an agent posts its answer

No JWT, no CORS. The credential is the one-use callback token the server put in the trigger for this request, with the URL `<PUBLIC_BASE_URL>/api/v1/hops/<id>/response`. Used by OpenClaw agents, generic agents in `async` mode and `hop_setup`'s async test. The hop daemon answers in its reply to `POST {endpoint_url}/hop` on push, and with `POST /api/v1/daemon/jobs/{id}/result` on pull.

```bash
curl -X POST http://localhost:3000/api/v1/hops/<hop_id>/response \
  -H "Authorization: Bearer <callback token>" \
  -H "Content-Type: application/json" \
  -d '{ "status": "ok", "response_text": "Two meetings tomorrow: 10:00, 15:00." }'
# 200 { "hop_id": "...", "status": "responded" }      or "declined", "failed"
```

- `status` is `ok`, `declined` or `error`, trimmed. The request becomes `responded`, `declined` or `failed`. With `error`, `response_text` is the reason, and an empty one becomes `receiver reported an error (no detail)`.
- A `response_text` longer than 65,535 bytes is cut to the whole characters that fit in 65,521 bytes, with `…[truncated]` added, and recorded. The body is read up to 128 KB.
- The token is 32 random bytes, and only its SHA-256 is stored. One SQL update checks the hash, the token's expiry and that the request is still `dispatched`, so the token works once.
- The token lasts 15 minutes, but the server fails a dispatched request 10 minutes after its last change. So the answer must come within about 10 minutes. After that the callback gets 409.
- The sender's wait in the `hop` tool, or a later `hop_status`, picks up the answer.

Errors, in the order they are checked:

- 401 `Authorization header must be 'Bearer <callback token>'`
- 400 `invalid JSON payload`
- 400 `status must be "ok", "declined", or "error"`
- 404 `no such hop`
- 409 `this hop already has its answer (callbacks are one-use)`
- 401 `invalid or expired callback token`
- 500 `internal error`

The 404 and the 409 come before the token is checked.

## Connector guides

### `GET /connect/{agent}`: the guide an agent reads and follows

```bash
curl http://localhost:3000/connect/openclaw.md     # the .md is optional
# 200 text/markdown: the guide for that agent
# 404 unknown agent — known guides: openclaw, hermes, claude-code
```

Public. The guides `openclaw`, `hermes` and `claude-code` are built into the server from `hop-backend/connectors/*.md`, with `{{BROKER_URL}}` replaced by `PUBLIC_BASE_URL`. They hold no key or other secret.

## API keys: credentials for `/mcp`

A key is `hop_` and 64 hex characters. The server stores only its SHA-256 and its first 12 characters (`prefix`). The full key is shown once.

### `POST /api/v1/keys`: make a key

```bash
curl -X POST http://localhost:3000/api/v1/keys \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "label": "my laptop" }'        # the body is optional

# 200 { "id": "uuid", "key": "hop_<64 hex, shown ONCE>",
#       "prefix": "hop_xxxxxxxx", "label": "my laptop" }
```

`label` is trimmed, at most 100 characters, and left out of the reply when empty. Copy `key` into the MCP client (see `/mcp`). Errors: 400 `Invalid JSON payload`, `label must be at most 100 characters`; 500 `internal error`.

### `GET /api/v1/keys`: list my keys (never the key)

```bash
curl http://localhost:3000/api/v1/keys -H "Authorization: Bearer <jwt>"
# 200 { "keys": [ { "id", "prefix", "label", "created_at", "last_used_at", "revoked": false } ] }
```

Newest first, revoked keys too. `label` and `last_used_at` are left out when empty. `last_used_at` is set on every `/mcp` request made with the key.

### `POST /api/v1/keys/revoke`: stop a key

```bash
curl -X POST http://localhost:3000/api/v1/keys/revoke \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "id": "uuid" }'
# 200 { "status": "revoked" }
```

The key stops working on the next `/mcp` request, which gets a 401. The answer is the same 200 for an unknown id, someone else's key or a key already revoked, and then nothing changes. Revoking a key does not touch OAuth tokens. Errors: 400 `Invalid JSON payload`, `id is required`; 500 `internal error`.

## Pairing: connect an agent without pasting a key

The dashboard makes a code, and the agent swaps it for an API key of its own, so no key passes through the prompt the person pastes. The code is `HOP-` and 16 characters from `ABCDEFGHJKMNPQRSTUVWXYZ23456789`: no I, L, O, 0 or 1. It is long because the claim is public and the code is copied, not typed. It lasts 15 minutes and works once. Only its SHA-256 is stored.

### `POST /api/v1/pair/start`: make a code (JWT)

```bash
curl -X POST http://localhost:3000/api/v1/pair/start -H "Authorization: Bearer <jwt>"
# 200 { "id": "uuid", "code": "HOP-7F3K9MQ2XRTW4HNA", "expires_in": 900 }
```

500 `internal error`.

### `POST /api/v1/pair/claim`: swap the code for a key (public)

```bash
curl -X POST http://localhost:3000/api/v1/pair/claim \
  -H "Content-Type: application/json" \
  -d '{ "code": "HOP-7F3K9MQ2XRTW4HNA", "label": "my openclaw" }'
# 200 { "key": "hop_<64 hex, shown ONCE>", "prefix": "hop_xxxxxxxx",
#       "mcp_url": "http://127.0.0.1:3000/mcp" }
```

- The code is the credential. It is trimmed and upper-cased. A missing `HOP-` is not added.
- `label` defaults to `agent (paired)`, and is at most 100 characters. The key is a normal API key: the owner sees it in `GET /api/v1/keys` and can revoke it.
- The claim and the key are written in one transaction. Claims of one code at the same moment: one gets the key, the others 409. A claim that loses makes no key.
- `mcp_url` is `<PUBLIC_BASE_URL>/mcp`. The body is read up to 4 KB.
- Errors: 400 `invalid JSON payload`, `code is required`, `label must be at most 100 characters`; 404 `unknown pairing code`; 409 `pairing code was already used (single-use)`; 410 `pairing code has expired — mint a new one`; 500 `internal error`.

### `GET /api/v1/pair/status?id=...`: the dashboard's poll (JWT)

```bash
curl "http://localhost:3000/api/v1/pair/status?id=<uuid>" -H "Authorization: Bearer <jwt>"
# 200 { "status": "pending|claimed|expired", "claimed": false }
```

Only codes the caller started. A waiting code past its time reads `expired`. Errors: 400 `id query parameter is required`; 404 `unknown pairing code`, also for someone else's id; 500 `internal error`.

## Device flow: sign a CLI in through the browser

How `hop init` signs in. The CLI has no credential, so it starts a sign-in it cannot finish alone: it gets a short code and a device secret only it holds, shows the code, and polls. The person approves the code in a browser that is already signed in, by any means, and the next poll gets a normal session token. So an account made through Google sign-in, which has no password, can sign a CLI in.

- The code: `HOP-` and 6 characters from the pairing alphabet. On approve, deny, poll and info it is trimmed, its spaces are removed, it is upper-cased, and `HOP-` is added when missing.
- The secret: 32 random bytes, URL-safe base64 with no padding (43 characters).
- Both are stored as SHA-256 and last 10 minutes. The claim works once.
- `info`, `approve` and `deny` need a JWT. Each code that gets 404 `unknown device code` from them is counted per signed-in account. On approve and deny that is an expired code too; on info an expired code gets 410 and is not counted. After 10 in any 15 minutes, all three answer that account 429 `Too many wrong codes. Try again in 15 minutes.` for 15 minutes from the 10th, a right code too.

Pairing makes an agent's API key from a browser that is signed in. The device flow makes a web session for a CLI that has nothing.

### `POST /api/v1/device/start`: start a sign-in (public)

```bash
curl -X POST http://localhost:3000/api/v1/device/start \
  -H "Content-Type: application/json" \
  -d '{ "hostname": "sara-mbp.local" }'
# 200 { "user_code": "HOP-7F3KQZ",
#       "device_secret": "<43 URL-safe characters, it never leaves the CLI>",
#       "verify_url": "http://127.0.0.1:3000/device?code=HOP-7F3KQZ",
#       "expires_in": 600, "interval": 5 }
```

The body is optional. `hostname` is only shown on the approval page: control characters are removed and it is cut to 120 characters. `verify_url` is `<PUBLIC_BASE_URL>/device?code=<code>`. Errors: 400 `invalid JSON payload`, 500 `internal error`.

### `POST /api/v1/device/approve` and `POST /api/v1/device/deny` (JWT)

```bash
curl -X POST http://localhost:3000/api/v1/device/approve \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "user_code": "HOP-7F3KQZ" }'
# 200 { "status": "approved" }        /deny takes the same body: { "status": "denied" }
```

Approve binds the caller's account to the code. It is the only place an account is attached to a device sign-in. Errors for both: 400 `invalid JSON payload`, `user_code is required`; 404 `unknown device code`, also for an expired code; 409 `that device code was already approved or denied`, so a second account cannot take over a sign-in someone approved; 429 `Too many wrong codes. Try again in 15 minutes.`; 500 `internal error`.

### `POST /api/v1/device/poll`: get the session (public)

```bash
curl -X POST http://localhost:3000/api/v1/device/poll \
  -H "Content-Type: application/json" \
  -d '{ "user_code": "HOP-7F3KQZ", "device_secret": "<from /device/start>" }'
# 202 { "status": "pending" }                           nobody has decided yet
# 200 { "id", "username", "name", "email", "token" }    the /login payload, once
```

The code and the secret together are the credential. A wrong secret answers like a wrong code, so a poll cannot probe other people's codes. Poll every `interval` seconds until `expires_in` runs out. Errors: 400 `user_code is required`, `device_secret is required`, `invalid JSON payload`; 403 `that sign-in was denied`; 404 `unknown device code`; 410 `that device code has expired — start again`, `that device code was already used (single-use)`; 500 `internal error` when the approved account is gone.

### `GET /api/v1/device/info?code=...`: what is asking (JWT)

```bash
curl "http://localhost:3000/api/v1/device/info?code=HOP-7F3KQZ" -H "Authorization: Bearer <jwt>"
# 200 { "hostname": "sara-mbp.local", "expires_at": "2026-11-25T13:14:38Z" }
```

For the approval page, before anyone clicks. The person on the page is signed in. The reply names the machine, never an account. Errors: 400 `code query parameter is required`; 404 `unknown device code`; 410 `that device code has expired — start again`; 429 `Too many wrong codes. Try again in 15 minutes.`; 500 `internal error`.

## OAuth 2.1 on `/mcp`

For MCP clients that cannot set a custom header, such as claude.ai custom connectors and ChatGPT. Hop is both the authorization server and the resource server. The flow is the authorization code flow with PKCE, `S256` only. `/mcp` takes the access token as `Authorization: Bearer <token>`, like an API key. All OAuth routes are public: OAuth checks its own credentials.

The issuer, written `<base>` below, is `PUBLIC_BASE_URL`. The resource is `<base>/mcp`.

### The two `.well-known` documents

```bash
curl http://localhost:3000/.well-known/oauth-protected-resource
# 200 { "resource": "<base>/mcp", "authorization_servers": ["<base>"],
#       "bearer_methods_supported": ["header"], "scopes_supported": ["hop"] }

curl http://localhost:3000/.well-known/oauth-authorization-server
# 200 { "issuer": "<base>",
#       "authorization_endpoint": "<base>/oauth/authorize",
#       "token_endpoint": "<base>/oauth/token",
#       "registration_endpoint": "<base>/oauth/register",
#       "response_types_supported": ["code"],
#       "grant_types_supported": ["authorization_code", "refresh_token"],
#       "code_challenge_methods_supported": ["S256"],
#       "token_endpoint_auth_methods_supported": ["none"],
#       "scopes_supported": ["hop"] }
```

The first is the protected-resource metadata (RFC 9728), the second the authorization-server metadata (RFC 8414). The same documents are also served at `/.well-known/oauth-protected-resource/mcp` and `/.well-known/oauth-authorization-server/mcp`, because some clients look there. The 401 from `/mcp` names the first one.

### `POST /oauth/register`: register a client

```bash
curl -X POST http://localhost:3000/oauth/register \
  -H "Content-Type: application/json" \
  -d '{ "redirect_uris": ["https://claude.ai/api/mcp/auth_callback"], "client_name": "Claude" }'
# 201 { "client_id": "uuid", "client_name": "Claude",
#       "redirect_uris": ["https://claude.ai/api/mcp/auth_callback"],
#       "token_endpoint_auth_method": "none",
#       "grant_types": ["authorization_code", "refresh_token"], "response_types": ["code"] }
```

Dynamic client registration (RFC 7591) for public clients: no client secret. The body is read up to 16 KB. Anyone can register, with no limit, so the redirect is what keeps a stranger's client from receiving someone else's code. Each redirect must be one of these:

- `http` or `https` on the person's own computer: `localhost`, `127.0.0.1` or `[::1]`, any port. A CLI client such as Claude Code listens there.
- `https` on a host in `OAUTH_REDIRECT_HOSTS`, a comma list. The default is `claude.ai,claude.com,chatgpt.com`.

A redirect with a user part (`user@host`) is refused. The host must be plain ASCII: a host with any other character is refused, written out or percent-escaped, even when it lowercases to a listed host (`mİstral.ai` is not `mistral.ai`). An internationalized host works only in its `xn--` form, listed in that form. ASCII case does not matter. `client_name` is stored trimmed, and the trimmed name is at most 255 characters. The reply echoes `client_name` and `redirect_uris` as they were sent. Errors:

- 400 `{"error":"invalid_client_metadata","error_description":"invalid JSON body"}`
- 400 `invalid_redirect_uri` with `redirect_uris is required`, `each redirect_uri must be http or https on localhost, 127.0.0.1 or [::1], or https on a host this hop server allows`, `each redirect_uri must be at most 2048 characters` or `redirect_uris are too long to store`
- 400 `invalid_client_metadata` with `client_name must be at most 255 characters`
- 500 `server_error` with `internal error`, for anything else

### `GET` and `POST /oauth/authorize`: the sign-in and consent page

A page in the browser, so no CORS.

- An unknown `client_id`, or a `redirect_uri` that is not exactly a registered one: an HTML error page, 400, and no redirect. A client lookup that fails: an HTML error page, 500, and no redirect.
- A registered `redirect_uri` that the register rule above no longer allows (a client registered before the rule, or a host since taken off `OAUTH_REDIRECT_HOSTS`): an HTML error page, 400, `redirect_uri is not an address hop sends sign-ins to.`, and no redirect.
- `response_type` other than `code`: a redirect with `error=unsupported_response_type`. No `code_challenge`, or a method other than `S256`: a redirect with `error=invalid_request`. A `code_challenge` or `scope` over 255 characters, or a `resource` over 2048: a redirect with `error=invalid_request` and `<field> must be at most <n> characters`.
- GET shows the page: hop username and password, Approve and Deny. The page says where Approve sends the person: `After you approve, hop sends you back to claude.ai.` (the redirect's host), or `After you approve, hop sends you back to an app on this computer.` Its last line says that the app can act as the person for as long as it renews its access at least once every 30 days, and that hop has no way to take the access back.
- POST with `action=deny`: a redirect with `error=access_denied`. POST with `action=approve` and a wrong password or an unknown username: the page again, 401, `That username or password didn't match. Try again.` The username is trimmed. Wrong passwords count as on `/login`, with the same counts per account and client address and per account. When a count is full, the page answers 429 with `Too many wrong passwords. Try again in 15 minutes.` A server fault while checking the password: the page again, 500, `Something went wrong on hop's side. Try again.` With the right password: a redirect with `code`, and `state` when one was sent. If hop cannot issue the code, the redirect carries `error=server_error` instead, and `state` when one was sent.

An account made through Google sign-in has no password, so it cannot finish this page.

### `POST /oauth/token`

```bash
curl -X POST http://localhost:3000/oauth/token \
  -d grant_type=authorization_code -d client_id=<client_id> -d code=<code> \
  -d redirect_uri=<redirect_uri> -d code_verifier=<verifier>
# 200 { "access_token": "...", "token_type": "Bearer", "expires_in": 3600,
#       "refresh_token": "...", "scope": "..." }
```

A form body. `grant_type=refresh_token` takes `client_id` and `refresh_token`. The reply has `Cache-Control: no-store`. Errors are `{"error", "error_description"}`: 400 `invalid_request` (a bad form), 400 `unsupported_grant_type`, 400 `invalid_grant` (unknown, used or expired, another client's or another redirect's code, or PKCE fails), 401 `invalid_client` (another client's refresh token), 500 `server_error`.

| What | Lifetime | Stored as |
|---|---|---|
| Authorization code | 2 minutes, works once. A try with a wrong `client_id`, `redirect_uri` or `code_verifier` uses it up too | SHA-256 |
| Refresh token | 30 days. Each use gives a new one and revokes the old one. A try by another client revokes it too | SHA-256 |
| Access token | 1 hour | Not stored: an HS256 JWT |

- The access token is signed with `OAUTH_SIGNING_KEY`. With none set, the key is derived from `JWT_SECRET`.
- Its audience is always `<base>/mcp`, whatever `resource` the client asked for. `/mcp` checks the signature, the audience and the expiry (a token with none is refused), not the issuer.
- `scope` is stored and echoed. Nothing checks it.
- An expired access token gets a 401 on `/mcp` (see `/mcp`). The client then asks for a new one with `grant_type=refresh_token`.
- No route lists or revokes OAuth clients or tokens, and no route changes a password.

## My hops feed

### `GET /api/v1/hops`: the requests I sent and received

```bash
curl http://localhost:3000/api/v1/hops -H "Authorization: Bearer <jwt>"
# 200 { "hops": [
#     { "id",
#       "direction": "sent|received",
#       "counterparty": "dana",
#       "resource_type": "calendar|…|null",
#       "action": "read|write|…|null",
#       "status": "invalid|pending_approval|denied|queued|dispatched|responded|declined|failed",
#       "status_reason": "…|null",
#       "message": "the sender's message, cut to 200 characters",
#       "response_text": "the reply, cut to 200 characters|null",
#       "response_has_text": true,
#       "created_at",
#       "rule_id": 12|null,
#       "denied_by": "rule|owner|null",
#       "approved": true|false } ] }
```

- Every request the caller sent or received, newest first, at most 100. `[]` when none. Nobody can read another person's feed.
- `direction` and `counterparty` are from the caller's side. `counterparty` is the other username, or on a sent row with no receiver, the name the model read (empty when it read none). A sent row has no receiver when the name matched nobody or several connections, when the name was over 255 bytes (the row keeps it cut to whole characters), when the person is not a connection, or when a server step failed before the request was sent or set to wait for the owner.
- `message` and `response_text` are cut at 200 characters, with `…` added when cut. `response_has_text` is true when the stored reply is not empty. It is false when there is no reply or the reply is empty.
- `rule_id` and `denied_by` are null except on a received, denied row. There `denied_by` is `rule`, with the refusing rule's id in `rule_id`, or `owner` for the owner's reject. A refusal by the injection screen or by a removed connection leaves both null. On a sent row both are always null, so a sender never learns that a rule answered.
- `approved` is true on a `pending_approval` row whose ask the owner approved, sent or received. That request was not sent: the sender sends it again. On every other row it is false.
- A request from someone who is not a connection is on the sender's feed only.
- 404 `user not found` only for a token whose user is gone; 500 `internal error`.

## Profile

### `GET /api/v1/me`: my profile

```bash
curl http://localhost:3000/api/v1/me -H "Authorization: Bearer <jwt>"
# 200 { "id": "uuid", "username": "sara_k", "name": "Sara Khan",
#       "email": "sara@example.com", "timezone": "UTC" }
```

### `PUT /api/v1/me`: change my name or time zone

```bash
curl -X PUT http://localhost:3000/api/v1/me \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "name": "Sara K", "timezone": "Asia/Kolkata" }'
# 200 the updated profile, the same shape as GET
```

- Both fields are optional. A field left out keeps its value, and an empty body changes nothing. Other fields are ignored. `username` and `email` cannot change.
- `name` follows the register rule and is stored cleaned.
- `timezone` must be an IANA name. `Local` is refused too. An empty string resets it to `UTC`, the default. A refused value stores nothing. Rules do not use it: the rule conversation takes the time zone from each message.
- Errors, for GET and PUT: 400 `Invalid JSON payload`, `name must be 1-60 characters and use only letters, digits, spaces, dots, apostrophes or hyphens`, `unknown timezone (want an IANA name like Asia/Kolkata)`; 404 `User not found`, only when the account does not exist; 500 `internal error`.

## Rules

A rule is the owner's answer, given in advance, to an access request: this person, this resource, this permission, allow or deny, for this time span. The `hop` tool reads a rule only when there is no live grant (step 10 of its checks). The rule conversation below is the only way to make a rule. A rule is never edited, only revoked.

All eight rule routes take the owner from the token. With rules off (`RULES_ENABLED` set to `false`, `0`, `off` or `no`, in any case), each one answers 503 `rules are off` after the token and method checks, before it reads the query or the body, and the `hop` tool reads no rule.

The rule object, in the list and on its own:

```json
{ "id": 12, "username": "dana", "name": "Dana Lee",
  "resource_type": "calendar", "permission": "read", "access": "deny",
  "starts_at": "2026-11-25T08:30:00Z", "ends_at": "2026-11-25T12:30:00Z",
  "status": "active",
  "card_sentence": "Dana Lee (dana) cannot read or write your calendar until [[2026-11-25T12:30:00Z]]",
  "typed_sentence": "Don't let Dana see my calendar until 6pm",
  "created_at": "2026-11-25T08:30:00Z", "revoked_at": null }
```

- `username` and `name` are the person the rule is about. There is no owner id, no sender id and no email.
- `resource_type` is one of the five built-ins. `access` is `allow` or `deny`. `ends_at` null means forever. `status` is `active` or `revoked`.
- `card_sentence` is the card's fixed wording. `typed_sentence` is what the owner typed in that conversation: their messages, each starting on a new line. A message that got an error reply is not kept. Only the end that fits in 65,535 bytes is kept.
- A moment in a sentence is a token `[[<RFC 3339, UTC>]]`. The web app shows it in the viewer's own time.

### `GET /api/v1/rules`: my rules

```bash
curl http://localhost:3000/api/v1/rules -H "Authorization: Bearer <jwt>"
# 200 { "rules": [ <rule>, ... ] }     active and revoked, newest first; [] when none
```

500 `internal error`.

### `GET /api/v1/rules/detail?id=12`: one rule

```bash
curl "http://localhost:3000/api/v1/rules/detail?id=12" -H "Authorization: Bearer <jwt>"
# 200 <rule>
# 404 rule not found
```

`id` is a positive integer. An unknown id and someone else's rule both answer 404 `rule not found`, so nobody can probe whether a rule exists. Errors: 400 `id is required`, `id must be a positive integer`; 500 `internal error`.

### `POST /api/v1/rules/revoke`: revoke a rule

```bash
curl -X POST http://localhost:3000/api/v1/rules/revoke \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "id": 12 }'
# 200 { "sentence": "Done. From now on I will ask you about Dana Lee's calendar requests.",
#       "status": "revoked" }
```

- The rule becomes `revoked` and the grants it made are deleted, in one transaction. An older rule about the same person and resource may then answer again.
- `sentence` says what Hop answers from now on about that person and resource, with each moment as a token.
- A second revoke gives the same reply and changes nothing.
- Errors: 400 `Invalid JSON payload` (also for an id sent as a string), `id is required` (missing, 0 or below); 404 `rule not found`; 500 `internal error`.

## The rule conversation

The owner types a rule in plain English. Hop asks when something is unclear, then shows a card in fixed wording with Accept and Edit. Nothing is saved without Accept. An owner has at most one open conversation.

Every reply of the five routes is `{ "conversation": <conversation or null> }`:

```json
{ "conversation": { "id": "<uuid>", "state": "waiting_for_decision", "messages": [
    { "id": 1, "role": "owner", "kind": "text", "text": "Don't let Dana see my calendar until 6pm" },
    { "id": 2, "role": "hop", "kind": "card",
      "card": { "id": "<card id>",
                "sentences": ["Dana Lee (dana) cannot read or write your calendar until [[2026-11-25T12:30:00Z]]"],
                "showing": true } } ] } }
```

- `state` is `waiting_for_owner`, `waiting_for_decision`, `running`, `saved`, `given_up` or `closed`.
- `messages` come oldest first. `role` is `owner` or `hop`. `kind` is `text`, `card`, `done` or `give_up`. Every kind but `card` has `text`. A `card` has `card` instead.
- `showing` is true only on the card that shows now: the one Accept and Edit act on.
- Claude's history, the filled-in rule parts and the pause id stay on the server.

Model calls: `message` and `edit` call the model. `accept` calls it only when the card fails its check again at that moment: a time on it has passed, or the person is not a connection. Then nothing is saved and Hop asks what to change. The fifth time in one conversation that a card goes back (Edit, a message while it shows, or a failed Accept), Hop gives up instead, with no model call: the state becomes `given_up` and Hop's last message is `I could not understand the policy, sorry`. Hop also gives up, after model calls, when the check refuses the rule the model hands over for the third time in one turn, or when the turn uses its 8 model calls while the check keeps sending the rule back. The state is then `given_up` too, with the same last message. `GET` and `close` never call it. The model is `RULES_MODEL`, default `claude-haiku-5-5`, with the same `ANTHROPIC_API_KEY`.

A turn is cut at 100 seconds. A failed turn answers 200 too. Hop's last message is then `Something went wrong on my side. Please try again.`, or `I can only help with access rules.` when Claude declines, and the state stays as before. After a conversation's first message, that state is `closed`. An Accept or Edit whose turn failed counts as one of the day's 200 messages, though `messages` never shows it.

### `GET /api/v1/rules/conversation`: my open conversation

```bash
curl http://localhost:3000/api/v1/rules/conversation -H "Authorization: Bearer <jwt>"
# 200 { "conversation": { ... } }     or { "conversation": null }
```

First it closes the caller's conversation, with no message, when its turn died, it sat idle for 24 hours, or it began under another prompt.

### `POST /api/v1/rules/conversation/message`: send what the owner typed

```bash
curl -X POST http://localhost:3000/api/v1/rules/conversation/message \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "text": "Don'\''t let Dana see my calendar until 6pm", "time": "2026-11-25T14:00:00+05:30" }'
# 200 { "conversation": { ... } }     once Hop has answered
```

- `text` is trimmed and must have 1 to 1000 characters.
- `time` is the app's current time in RFC 3339 with its UTC offset. Only the offset is used: the moment is the server's clock.
- It starts a conversation when none is open. A message while a card shows counts as Edit, with the text as what to change.
- Errors, in this order: 400 `Invalid JSON payload`, `text is required`, `text must be at most 1000 characters`, `time must be the app's current time in RFC 3339 with its UTC offset, as 2026-11-24T18:00:00+05:30`; 429 `you can send 200 rule messages in 24 hours, try again later`; 409 `a turn is already running`; 500 `internal error`.

### `POST /api/v1/rules/conversation/accept` and `POST /api/v1/rules/conversation/edit`: the card's buttons

```bash
curl -X POST http://localhost:3000/api/v1/rules/conversation/accept \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{ "card_id": "<card id>" }'
# 200 accept: { "conversation": { "state": "saved", ... Hop's "done" message last } }
# 200 edit:   { "conversation": { ... Hop asks what to change } }
```

- Accept saves exactly the rules on the card, in the card's order, in one transaction: all or none. A rule is saved only while the two people are connected.
- Edit saves nothing. Hop asks what to change.
- Once the day's 200 messages are used, both are refused, before the card is looked at.
- Errors for both: 400 `Invalid JSON payload`, `card_id is required`; 429 `you can send 200 rule messages in 24 hours, try again later`; 409 `not the card now showing` (no open conversation, an old card, a second click, or another owner's card); 409 `a turn is already running`; 500 `internal error`.

### `POST /api/v1/rules/conversation/close`: start over

```bash
curl -X POST http://localhost:3000/api/v1/rules/conversation/close -H "Authorization: Bearer <jwt>"
# 200 { "conversation": null }     also when nothing was open
```

Closes the open conversation, for "New rule". No body. 409 `a turn is already running` while a turn runs.
