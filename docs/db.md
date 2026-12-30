# Database

The server's MySQL schema, as built in `hop-backend/internal/app/db/db.go`. Why each table looks as it does: `docs/internals.md`, part 2.

## How the schema is made

- `db.InitDB` runs at every start. It takes a named lock (so two servers starting at once do not race), then runs `CREATE TABLE IF NOT EXISTS` for the 19 tables below. A column or index added later goes through `ensureColumn` or `ensureIndex`, which look in `information_schema` first. Three steps change columns of a table that is there, each once: `emptyToNull` (`users.email`), `exactKeys` (`resources.client_key` and `live_key`) and `onceOutOfOpenKey` (`grants.open_key`). One more `UPDATE`, at every start, sets `may_have_run` on the custom runs from before that column, and one `INSERT` fills `web_agents` while it is empty (below). Nothing is ever dropped. There is no migration tool and no seed: a new account holds nothing until a device registers resources.
- **An old database is refused.** When `resources` exists without the column `client_key`, or `rules` without `resource_id`, the server stops at start with: `db.InitDB: this database has the schema from before Version 1; drop it and create it again (docs/db.md, "Full reset")`. The old tables (`resource_types`, `resource_permissions`, `access_grants`, `access_requests`, `hops`, `daemons`, `daemon_capabilities`, `pairing_codes`) are not made, read or dropped.
- The database itself must exist: `CREATE DATABASE <name>`.

## Time

- Every time is UTC. The server's connection pins the session to UTC (`time_zone='+00:00'` in the DSN), and test DSNs must add `time_zone=%27%2B00%3A00%27` too.
- The DSN does not set `parseTime`, so times scan as strings.
- A time compared with `NOW()` is computed in SQL (a grant's end, a lapse, "online"). A moment that Go computes (a rule's start and end, a grant's cut) is written with `FROM_UNIXTIME(?)` and read with `UNIX_TIMESTAMP(col)`.

## The tables

| Table | One row per |
|---|---|
| `users` | Account |
| `connections` | Pair of people who are connected, or one asked to |
| `devices` | Device of an owner: one install of a client |
| `resources` | Resource: a file or folder in a hop folder, or a custom resource |
| `actions` | Action of a resource, with its switch |
| `proposals` | Custom resource an agent on a device drafted, for the owner to approve. Kept after it is answered |
| `rules` | Accepted rule. Never edited, only revoked |
| `grants` | Grant: one person may do one action on one resource for a time |
| `requests` | Request an agent sent. Also the activity log |
| `result_files` | File of a read, on its way to the asker |
| `rule_conversations` | The owner's rule conversation |
| `rule_messages` | Line of a rule conversation |
| `api_keys` | API key for `/mcp` |
| `device_codes` | Device sign in that is under way |
| `oauth_clients`, `oauth_requests`, `oauth_codes`, `oauth_refresh_tokens` | OAuth for `/mcp` |
| `web_agents` | Person and OAuth client: an agent connected straight to the server, with no device |

### `users`

| Column | Type | What |
|---|---|---|
| `id` | `CHAR(36)` | UUID, the key |
| `username` | `VARCHAR(255)` unique | `^[a-z][a-z0-9_-]{2,31}$`, not a reserved word |
| `name` | `VARCHAR(255)` | Shown name |
| `email` | `VARCHAR(255)` unique, NULL | NULL when the account has none |
| `password` | `VARCHAR(255)` | bcrypt hash. Empty for an account made with Google, which signs in only with Google |
| `timezone` | `VARCHAR(64)`, default `UTC` | Shown back by `/api/v1/me` only |
| `google_sub` | `VARCHAR(255)` ascii, case-sensitive (`ascii_bin`), unique (`uniq_users_google_sub`), NULL | The Google account linked to the account (the ID token's `sub`). NULL when none: an account made with a password, until its owner links Google with that password once |
| `max_open` | `INT`, NULL | How many requests one person may have waiting for this account at once, and how many let through and not finished, each counted on its own: 1 to 300, set in Settings (`PUT /api/v1/me`). NULL for the server's number, `MAX_OPEN_REQUESTS` |
| `created_at` | `TIMESTAMP` | |

A database made before Google sign in gains `google_sub` and its key through `ensureColumn` and `ensureIndex`. Its `clerk_user_id` column and key, of the old Google sign in through Clerk, stay, unused: nothing reads them, and new rows leave them NULL. An account made with Clerk can no longer sign in. Dropping the column is by hand.

### `connections`

| Column | Type | What |
|---|---|---|
| `id` | `BIGINT` auto | |
| `user_low`, `user_high` | `CHAR(36)` | The two people, the smaller id first. Unique as a pair |
| `requested_by` | `CHAR(36)` | Who asked |
| `status` | `pending` or `accepted` | |
| `created_at`, `accepted_at` | `TIMESTAMP` | |

Decline, withdraw and remove delete the row.

### `devices`

| Column | Type | What |
|---|---|---|
| `id` | `CHAR(36)` | |
| `owner_id` | `CHAR(36)` | The owner (`users.id`) |
| `ident` | `VARCHAR(100)` unique | `hop@<username>-<name>`, fixed when it joins. Taken once, by any device, removed ones too: a number is added |
| `name` | `VARCHAR(60)` | Shown name. Rename changes only this |
| `token_hash` | `CHAR(64)` unique | SHA-256 of the device credential `hopd_...`. Signing in again on the device writes the new one. Signing out writes `signed out <id>`, which no hash equals, so the credential ends and the device stays |
| `answer_requests` | `TINYINT(1)`, default 1 | The "Answer requests" switch |
| `agents` | `TEXT` | JSON list the client reports: `[{"name": "Claude Code", "state": "connected"}]` |
| `last_seen` | `TIMESTAMP` | The last call with its credential, written at most every 10 seconds. Online is "in the last 60 seconds" |
| `created_at`, `removed_at` | `TIMESTAMP` | A removed device keeps its row |

### `resources`

| Column | Type | What |
|---|---|---|
| `id` | `CHAR(36)` | |
| `owner_id`, `device_id` | `CHAR(36)` | Whose, and which device holds it |
| `client_key` | `VARCHAR(255)`, compared exactly (`utf8mb4_0900_bin`) | The client's own key for it. Never a path. Hop's client uses the name the item had when it was first seen, so it stays when the item is renamed |
| `name` | `VARCHAR(255)` | Unique among the owner's live resources (case and accents ignored). A taken name gets a number in brackets: `drafts (2)` |
| `kind` | `file`, `folder` or `custom` | |
| `about` | `VARCHAR(100)` | Such as `File · 14 KB` |
| `created_at`, `gone_at` | `TIMESTAMP` | A resource that left the device's list keeps its row with `gone_at` |
| `live_name`, `live_key` | generated, unique | `owner/name` and `device/key` while not gone, NULL after. They make the two "unique among live" rules: `live_name` with case and accents ignored, `live_key` exactly (`utf8mb4_0900_bin`) |
| `proposal_id` | `CHAR(36)`, NULL | A custom resource Claude Code set up: the proposal whose definition the device says it runs, as the device registered it. A run handed to the device names it, and the limits of the action's params are read from it. NULL for the rest. Added through `ensureColumn` |
| `next_proposal` | `CHAR(36)`, NULL | A newer proposal of the same resource that the owner approved and the device has not registered yet: until then no request goes out as a call the change no longer makes, and a switch the owner turns is written into its picks. NULL again once the device registers it. Added through `ensureColumn` |

A database made before keys were compared exactly has the default collation on `client_key` and `live_key`, which refused `résumé.md` beside `resume.md`. `exactKeys` changes the two columns at the next start; every resource keeps its id, key and name.

### `actions`

| Column | Type | What |
|---|---|---|
| `id` | `BIGINT` auto | |
| `resource_id` | `CHAR(36)` | |
| `name` | `VARCHAR(64)` | Unique in its resource. A file or folder has `read`, `ask`, `write` |
| `needs` | `TEXT` | JSON: `{"kind": "nothing"}`, `question`, `instruction`, or `{"kind": "params", "params": [...]}` |
| `gives` | `TEXT` | JSON: `file`, `text`, `version`, or `{"kind": "fields", "fields": [...]}` |
| `is_on` | `TINYINT(1)`, default 0 | The switch. Every action starts on, but for those the owner did not pick when approving a proposal (decision 37): the server writes it when it adds one, whatever the column's default |
| `position` | `INT` | Its order in the list the client sent |

### `proposals`

A custom resource that an agent on a device drafted (`docs/internals.md`, 3.14 and 4.12). The device keeps its own draft and runs only that; this copy is for the owner to read and answer on any device or the web. A row is never deleted.

| Column | Type | What |
|---|---|---|
| `id` | `CHAR(36)` | Made by the device: a UUID in lower case |
| `owner_id`, `device_id` | `CHAR(36)` | Whose, and the device whose client took the draft |
| `agent` | `VARCHAR(100)` | `Claude Code` |
| `kind` | `add` or `change` | A new resource, or a change of a live one, as the device sent it. A waiting `add` whose key is live by now is read as a change; the row stays |
| `client_key` | `VARCHAR(255)` | The device's key of the resource, `.custom-<12 hex>`, kept through every change |
| `name` | `VARCHAR(180)` | The draft's name as the device sent it |
| `body` | `MEDIUMTEXT` | JSON `{"server": ..., "actions": [...], "on": [...]}`: each action's prompt, tool, argument template, needs, limits and gives, and in `on` the actions the owner picked when approving. Of a url server it holds the scheme, the host and the port, and a mark of the whole address behind a `#` (`https://mcp.example.com#3f9a1c2b`), which tells two addresses on one host apart. A connector's name can have a mark behind it too, of the claude.ai account it was drafted with (`claude.ai Gmail#3f9a1c2b`). The owner's API leaves both marks out |
| `state` | `waiting`, `approved`, `denied`, `replaced` or `gone` | `replaced`: a newer draft of the same key came; `gone`: its device was removed |
| `created_at`, `decided_at` | `TIMESTAMP` | `decided_at` once it left `waiting` |

Indexes: `(owner_id, state, created_at)` for what waits on the owner, `(device_id, state)` and `(device_id, client_key, state)` for a device's drafts. At most 5 wait on one device.

### `rules`

| Column | Type | What |
|---|---|---|
| `id` | `BIGINT` auto | Also the order: a bigger id was accepted later, and the newest rule that covers the moment answers |
| `owner_id`, `sender_id` | `CHAR(36)` | Whose rule, and the one person it is about |
| `resource_id` | `CHAR(36)` | The resource, by id. When the resource goes, the rule stays and answers nothing |
| `action` | `VARCHAR(64)`, NULL | NULL: every action of the resource. A rule that names an action is revoked when a change of the resource takes the action away, and an allow rule also when the action starts anew (its call becomes another one), unless it was made after the owner approved that change. A rule with NULL stays |
| `access` | `allow` or `deny` | |
| `starts_at` | `TIMESTAMP` | Written with `FROM_UNIXTIME` |
| `ends_at` | `TIMESTAMP`, NULL | NULL: no end |
| `status` | `active` or `revoked` | The only change a rule ever gets |
| `typed_sentence` | `TEXT` | What the owner typed |
| `card_sentence`, `card_parts` | `TEXT` | The card's sentence, and its parts as JSON |
| `conversation_id` | `CHAR(36)`, NULL | |
| `created_at`, `revoked_at` | `TIMESTAMP` | |

### `grants`

| Column | Type | What |
|---|---|---|
| `id` | `BIGINT` auto | |
| `owner_id`, `holder_id` | `CHAR(36)` | Whose resource, and who may use it |
| `resource_id` | `CHAR(36)` | |
| `action` | `VARCHAR(64)` | One grant per action (decision 33) |
| `period` | `once`, `span` or `forever` | What the asker named |
| `ends_at` | `TIMESTAMP`, NULL | NULL: no end. A rule's end or a deny rule's start caps it |
| `used_at` | `TIMESTAMP`, NULL | Once: set when a request is allowed on it. Set back to NULL when that run ends with nothing handed to the asker and nothing changed in the hop folder, but never while `may_have_run` is set on the request: a custom action's call may have gone out (`docs/internals.md`, part 2) |
| `made_by` | `owner` or `rule` | |
| `rule_id` | `BIGINT`, NULL | The rule that made it |
| `request_id` | `CHAR(36)`, NULL | The request it was made for. A once grant lets only that request through, or the same one sent again (the same `inputs`) |
| `created_at`, `ended_at` | `TIMESTAMP` | |
| `end_reason` | `ran_out`, `revoked`, `rule_revoked`, `deny_rule`, `connection_removed` or `gone` | `gone`: the resource or the action went, or the action started anew. `ran_out`: its time or its one run was over already when a new grant took its place, or when something else would have ended it |
| `open_key` | generated, unique | `holder/resource/action` while not ended, NULL for a once grant: at most one open grant for a time or forever per person, resource and action, and any number of once grants beside it |

A grant is live when `ended_at`, `used_at` are NULL and `ends_at` is NULL or ahead.

### `requests`

| Column | Type | What |
|---|---|---|
| `id` | `CHAR(36)` | |
| `asker_id`, `owner_id` | `CHAR(36)` | Who asked, and whose resource |
| `agent` | `VARCHAR(100)` | The label of the asker's API key, or the name of its web agent |
| `resource_id` | `CHAR(36)`, NULL | NULL when no resource of that name was found, or it does not have the action asked for (read, ask and write keep it) |
| `resource_name` | `VARCHAR(255)` | The name as the asker sent it |
| `action` | `VARCHAR(64)` | |
| `inputs` | `TEXT` | JSON: the question, the instruction or the params |
| `same_key` | `CHAR(64)` | SHA-256 of resource, action and inputs: finds "the same request sent again" |
| `period`, `period_seconds` | | What the asker wants, for a grant |
| `state` | `waiting`, `allowed`, `denied`, `lapsed`, `ran`, `failed` | |
| `reason` | `VARCHAR(32)` | Set on `denied` and `failed`: `owner`, `rule`, `action_off`, `gone`, `changed`, `changing`, `revoked`, `screen`, `not_connected`, `connection_removed`, `unreachable`, `run`, `screen_error`, `taken_back`, `timeout`. `budget` is on rows from before 2026-12-30 only, of the weekly question budget. Also set on `ran` when the result was never handed to the asker: `taken_back`, `not_delivered`, `revoked`, `connection_removed`, `action_off`, `gone` or `changed`; the last five also on an `allowed` row whose run goes on. Where each is written: below |
| `basis` | `own`, `grant`, `rule`, `owner`, NULL | What let it through, or answered it |
| `rule_id`, `grant_id` | | The rule that answered, the grant it ran on |
| `device_id` | `CHAR(36)` | The device it was handed to |
| `question_no` | `INT` | Unused since 2026-12-30: nothing reads it, and new rows leave it NULL. Until then the number of a question in its week |
| `result_kind`, `result_text`, `result_name` | | The stored result: `text`, `fields` (JSON), `version` (a name), `file` (a name; the bytes are in `result_files`) |
| `may_have_run` | `TINYINT(1)`, default 0 | 1 once a device took the run of a custom action: its call may have gone out, so a once grant stays used. 0 again when the device says that no call did (`no_call`, `refused` or `halted`). It stays 1 on a run that ended well. Added through `ensureColumn`, as the next two |
| `gives` | `TEXT`, NULL | Of a custom action: what it gave when the device took the run, as `actions.gives`. The result is checked against this, also when the action changed meanwhile |
| `detail` | `VARCHAR(500)`, NULL | The device's own reason for a failed run, or, on a request refused as `changed` or `changing` because an approved change was on its way, that the device had not taken it yet. Only the owner reads it, in Activity |
| `told_at` | `TIMESTAMP` | When the ending was handed over: the first answer to the asker's agent that carried it (a fetch), or the moment a take back, the fetch limit or an event that withholds the result closed it |
| `created_at`, `decided_at`, `sent_at`, `done_at`, `updated_at` | `TIMESTAMP` | Asked, answered, handed to the device, finished. `sent_at` is NULL again when the device answers `halted`: nothing ran, as when it was never sent |

The index `idx_requests_grant (grant_id)` is added through `ensureIndex`: a Revoke looks the requests up by their grant.

| State | Meaning |
|---|---|
| `waiting` | The owner is asked |
| `allowed` | Let through; kept for its device until the result comes |
| `denied` | Refused. Nothing ran |
| `lapsed` | Waited 24 hours with no answer |
| `ran` | Ran, and the result is stored. With a `reason`, the asker never got it |
| `failed` | Allowed, but did not run to the end, or taken back by the asker |

Where each `reason` is written:

| `reason` | On | Written by |
|---|---|---|
| `owner`, `rule`, `action_off`, `gone`, `revoked`, `screen`, `not_connected`, `connection_removed`, `screen_error` | `denied` (`screen_error`: `failed`) | The checks of a request, the owner's Deny, a rule, and the events that end waiting requests. `not_connected` also by the last step of a request, when the connection was removed while it was being decided |
| `changed` | `denied` | The owner's approval of a change of a custom resource, for the requests that have not run on an action that makes another call in it or that it drops; the registration of a change, for those on an action that starts anew; and the last step of a request, when the device registered another definition, or took the resource off its list, while the request was being decided |
| `changing` | `denied` | The last step of a request, while the owner has approved a change that makes another call of its action, or drops it, and the device has not registered it yet |
| `unreachable` | `failed` | The hand-off and the janitor, for a run no device took; the janitor also for a run whose device was not seen for 60 seconds after it took it, but not for a custom action, whose result is taken until 150 seconds; the device's `halted` |
| `run` | `failed` | The device's `refused` and `run_failed` |
| `timeout` | `failed` | The janitor, 150 seconds after the device took the run; the device's own `timeout` |
| `taken_back` | `failed` or `ran` | The asker's take back (`tasks/cancel`). On `ran`: the result came in and was never handed over |
| `not_delivered` | `ran` | The janitor's fetch limit: the result waited 24 hours and nobody fetched it |
| `revoked`, `connection_removed`, `action_off`, `gone`, `changed` | `ran`, or `allowed` while its run goes on | A Revoke, a revoked rule or a deny rule that ends the grant; a removed connection; an action switched off; a resource, an action or a device that goes; the approval of a change that makes another call of the action or drops it, and the registration of one, for what ran since. The result came in, or comes in later, and is never handed over |

A `ran` row with a reason keeps `result_text` and `result_name`, so the owner's Activity keeps the answer; its `result_files` row is deleted, at once or by the janitor's next sweep.

### `result_files`

| Column | Type | What |
|---|---|---|
| `request_id` | `CHAR(36)` | The read |
| `name` | `VARCHAR(255)` | The file's name, or `<folder>.zip` |
| `data` | `LONGBLOB` | The bytes, at most 50 MB |
| `token_hash` | `CHAR(64)` unique | SHA-256 of the download link's token, written at the first fetch. The token is the hex of an HMAC-SHA256 of `hop result file <request id>` with the server's `JWT_SECRET` as the key, so every fetch makes the same link and the database alone cannot make one |
| `expires_at` | `TIMESTAMP` | 25 hours after the run, an hour past the fetch limit, so a first fetch before that sweep always finds the file; at the first fetch, `told_at` + 1 hour. A result nobody fetched within 24 hours of the run is ended by the fetch limit (`not_delivered`), and its row deleted. The row also goes with every event that withholds a result (the last row of the reasons above), a link that was handed out included |
| `created_at` | `TIMESTAMP` | |

### `rule_conversations` and `rule_messages`

`rule_conversations`: `id`, `owner_id`, `status` (`open`, `saved`, `given_up`, `closed`), `pause_id` and `waiting_for` (`reply` or `decision`: where the flow waits), `card_id` (the card showing), `prompt_hash`, `state` (the flow's saved state), `created_at`, `updated_at`. A generated unique column holds one open conversation per owner. When the owner next talks, an open conversation is closed first if its turn stopped more than 2 minutes ago and never came back, if it sat for 24 hours, or if it was started under another system prompt.

`rule_messages`: `id`, `conversation_id`, `role` (`owner` or `hop`), `kind` (`text`, `card`, `done`, `give_up`), `body`, `created_at`. Rows are only added.

### `api_keys`

| Column | Type | What |
|---|---|---|
| `id` | `CHAR(36)` | |
| `user_id` | `CHAR(36)` | Whose key |
| `key_hash` | `CHAR(64)` unique | SHA-256 of the key `hop_...` |
| `prefix` | `VARCHAR(16)` | The start of the key, to tell keys apart |
| `label` | `VARCHAR(100)` | Such as `Claude Code on MacBook`. A new key made with a device's credential revokes that device's older key with the same label; one with no label revokes none |
| `device_id` | `CHAR(36)`, NULL | The device whose credential made it. Removing the device, or signing out on it, revokes it. NULL for a key made with a web session |
| `created_at`, `last_used_at`, `revoked_at` | `TIMESTAMP` | |

### `device_codes`

A device sign in under way: `id`, `user_code_hash` and `device_secret_hash` (SHA-256 of the code `HOP-XXXXXX` and of its secret), `status` (`pending`, `approved`, `denied`, `claimed`; the column also lists `expired`, which is never written: expiry is read from `expires_at`), `user_id` (set by Approve), `hostname`, `created_at`, `expires_at` (10 minutes), `approved_at`, and `started_from` (`VARCHAR(45)`, added through `ensureColumn`: the address the sign in was started from, `''` on a row from before the column; never shown, only compared for the warning on the approval page). Index `idx_device_codes_expires`. The janitor deletes a row an hour after `expires_at`.

### `oauth_clients`, `oauth_requests`, `oauth_codes`, `oauth_refresh_tokens`

For MCP clients that sign in with OAuth. `oauth_clients`: `client_id`, `redirect_uris` (JSON), `client_name`, `created_at`, with the index `idx_oauth_clients_created`; the janitor deletes a client after 30 days when nobody allowed it (no `oauth_codes` row) and no sign in of it waits. `oauth_requests`, a sign in that waits on the page `/allow`: the SHA-256 of its id, its client, redirect, PKCE challenge, scope, resource, `state` (the client's own text, byte for byte), `expires_at` (10 minutes), `used_at` (it is answered once), `created_at`; the janitor deletes it an hour after `expires_at`. `oauth_codes`: the SHA-256 of a code, its client, user, redirect, PKCE challenge, scope, resource, `consumed`, `expires_at`, `created_at`. `oauth_refresh_tokens`: the SHA-256 of a token, its client, user, scope, resource, `revoked` (a token works once), `expires_at`, `created_at`.

### `web_agents`

| Column | Type | What |
|---|---|---|
| `id` | `CHAR(36)` | |
| `user_id`, `client_id` | `CHAR(36)` | The person, and the row of `oauth_clients`. Unique as a pair |
| `created_at` | `TIMESTAMP` | Connected since. The code exchange makes the row; one that had ended is opened again, from then |
| `last_used_at` | `TIMESTAMP`, NULL | The last call of `/mcp`, written at most once a minute |
| `last_asked_at` | `TIMESTAMP`, NULL | The last `hop_request` |
| `ended_at` | `TIMESTAMP`, NULL | Disconnect. `/mcp` and a refresh take the client's tokens only while it is NULL |

A row is never deleted. On a database from before this table, the start that makes it gives each person and client with a live refresh token a row, connected since their first token, so an agent connected before the update stays connected. The `INSERT` runs only while the table is empty: every token made since comes with a row.

## Full reset

Stop the server, then:

```bash
mysql -uroot -e "DROP DATABASE IF EXISTS hop_local; CREATE DATABASE hop_local"
```

Start the server again: it makes every table. This deletes every account, device, rule and grant. On a database of the old server (the one `db.InitDB` refuses), the same two lines are the way forward: there is no migration.
