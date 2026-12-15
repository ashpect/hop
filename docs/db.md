# Database schema

Hop keeps all its data in one MySQL database. Its name comes from `DB_NAME`, and the default is `netlayer`. Go paths below are relative to `hop-backend/`. The HTTP endpoints are in `docs/contract.md`, and the wire format between the server and the daemon is in `docs/daemon.md`.

## How the schema is made

- `db.InitDB` (`internal/app/db/db.go`) creates the schema on every boot. For each table it runs `CREATE TABLE IF NOT EXISTS`, then the helpers that table needs, before it goes on to the next table. The five helpers check `information_schema` first: `ensureColumn` adds a missing column, `ensureIndex` a missing index, `ensureEnumMember` a missing ENUM value, `widenVarchar` widens a VARCHAR that is too narrow, and `emptyToNull` lets a NOT NULL column take NULL and turns its `''` into NULL. So every boot is safe to repeat.
- Servers that start at the same moment on the same database take turns: `InitDB` holds a MySQL named lock (`GET_LOCK`) for the whole pass, and waits for it at most 30 seconds.
- There is no migration tool. `InitDB` never drops a table, a column, an index or a foreign key, and a foreign key written only in a `CREATE TABLE` is made only when `InitDB` creates that table. So anything a database already holds stays there. For exactly the schema on this page, use the full reset at the end of this page.
- Then `cmd/server/main.go` runs three seeds, each safe to repeat. A failed seed stops the server.
  - `PopulateDefaultResources`: the five built-in resource kinds.
  - `PopulateDefaultPermissions`: their nine permissions.
  - `PopulateDefaultUserResources`: a `resources` row for every user and every built-in kind.

## Time

- All times are UTC. The DSN (`config.GetDSN`) sets each session's `time_zone` to `+00:00`, so `NOW()`, `CURRENT_TIMESTAMP` and every TIMESTAMP read and write are UTC. A plain `mysql` session shows the same values in its own zone.
- The DSN does not set `parseTime`, so a TIMESTAMP scans as a string. `parseMySQLTime` and `parseMySQLTimeNullable` (`internal/app/repository/helpers.go`) read it.
- An expiry is computed in SQL from `NOW()`, as in `DATE_ADD(NOW(), INTERVAL ? SECOND)`, not in Go.
- Rule times are the one exception among the times compared with `NOW()`. They are moments the owner named, so Go writes them as Unix seconds with `FROM_UNIXTIME(?)` and reads them with `UNIX_TIMESTAMP(col)`. The session's zone then cannot shift them.
- Go's clock writes one more time: `users.created_at`, at sign-up. Nothing compares it with `NOW()`.

## The tables

`InitDB` makes 19 tables:

| Part | Tables |
|---|---|
| People | `users`, `connections` |
| What can be shared | `resource_types`, `resource_permissions`, `resources` |
| Access | `access_grants`, `rules`, `access_requests` |
| Requests | `hops` |
| Making rules | `rule_conversations`, `rule_messages` |
| Receivers | `daemons`, `daemon_capabilities` |
| Keys and sign-in | `api_keys`, `pairing_codes`, `device_codes`, `oauth_clients`, `oauth_codes`, `oauth_refresh_tokens` |

- MySQL adds an index for each foreign key that has none. Those indexes are not listed below.
- No foreign key deletes in cascade, and no timer deletes rows. Only three kinds of row are ever deleted: a grant (by a revoke, a rule's revoke or Remove connection), a connection (by decline, cancel or remove), and an agent's tool list (each sync replaces it).

## users

One account.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | CHAR(36) | no | | Primary key, a UUID |
| `username` | VARCHAR(255) | no | | Unique |
| `name` | VARCHAR(255) | no | | The display name |
| `email` | VARCHAR(255) | yes | | Unique. NULL when the account has none |
| `password` | VARCHAR(255) | no | | The bcrypt hash. Empty for a Google account |
| `timezone` | VARCHAR(64) | no | `'UTC'` | An IANA zone name |
| `clerk_user_id` | VARCHAR(64) | yes | | The Clerk `sub` of a Google sign-in |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |

- Keys: primary key `id`. Unique `username`, unique `email`, and the unique key `uniq_users_clerk_user_id` on `clerk_user_id`. No foreign keys.
- `clerk_user_id` is NULL for a password account, never `''`. MySQL lets NULLs repeat under a unique key, so all password accounts fit under it, and one Google sign-in has at most one account. A Google account stores an empty `password`, and password sign-in refuses an empty one, so a Google account signs in only through Google.
- `email` is NULL for an account with no email, such as a Google sign-in whose token carries none, never `''`, for the same reason. A database made when the column was NOT NULL is changed once at boot (`emptyToNull` in `db.go`): the column takes NULL, and each `''` becomes NULL. Password sign-up (`POST /api/v1/register`) refuses an email over 255 characters.
- The username is checked at sign-up only. It is lower-cased, must match `^[a-z][a-z0-9_-]{2,31}$`, and may not be one of fifteen reserved names: `no_one`, `no-one`, `user`, `users`, `only`, `group`, `groups`, `admin`, `hop`, `everyone`, `nobody`, `anyone`, `all`, `someone`, `friends`. Accounts made before a name was reserved keep it.
- Sign-up refuses a password under 8 characters or over 72 bytes.
- The name rule (`user.CleanName`): 1 to 60 characters, using letters, combining marks, digits, spaces, dots, apostrophes or hyphens. Sign-up and `PUT /api/v1/me` refuse a name that breaks it, and store the name cleaned. A Google sign-up cleans the name, and stores it empty when nothing usable is left.
- What Hop shows another person (`user.DisplayName`), in a rule's sentences and as `sender_name` on the owner's notification: the stored name, cleaned, only when its letters are of one script (Han, Hiragana and Katakana count as one) and it holds no Hangul filler (U+115F, U+1160, U+3164, U+FFA0). Otherwise Hop names the username alone. Sign-up still takes such a name.
- `timezone` is checked as an IANA name, and `Local` is refused. It is only stored, and shown by `GET` and `PUT /api/v1/me`. Nothing else reads it.
- Written by: sign-up (`POST /api/v1/register`, `POST /api/v1/auth/clerk/complete`), and `PUT /api/v1/me` for the name and the time zone.

## connections

One row per pair of people, whoever asked. Only two connected people can ask each other for access.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | BIGINT, auto | no | | Primary key |
| `user_low` | CHAR(36) | no | | The smaller of the two user ids |
| `user_high` | CHAR(36) | no | | The larger one |
| `requested_by` | CHAR(36) | no | | Who asked to connect |
| `status` | ENUM('pending','accepted') | no | | See below |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |
| `accepted_at` | TIMESTAMP | yes | | When the two were connected |

- Keys: the unique key `uniq_connections_pair` (`user_low`, `user_high`), the index `idx_connections_high` (`user_high`), and the check `chk_connections_order`, `user_low < user_high`. So a pair has one row, and nobody is paired with themselves. No foreign keys.
- Every statement orders the pair in SQL with `LEAST(?, ?)` and `GREATEST(?, ?)`, so callers pass the two ids in any order.

| `status` | Meaning |
|---|---|
| `pending` | `requested_by` asked, and the other person has not answered |
| `accepted` | Connected |
| (no row) | Not connected. Decline, cancel and remove delete the row, so a removed connection leaves no history |

- An ask is one statement. A repeat of your own ask changes nothing. An ask to someone whose ask to you is waiting accepts the pair. `accepted_at` comes before `status`, because MySQL applies the assignments left to right:

```sql
INSERT INTO connections (user_low, user_high, requested_by, status)
VALUES (LEAST(?, ?), GREATEST(?, ?), ?, 'pending') AS new_row
ON DUPLICATE KEY UPDATE
  accepted_at = IF(connections.status = 'pending' AND connections.requested_by <> new_row.requested_by,
                   NOW(), connections.accepted_at),
  status      = IF(connections.requested_by <> new_row.requested_by, 'accepted', connections.status);
```

- Remove connection clears both directions in one transaction, in this order:
  1. It deletes the connection row. When the two are not connected, nothing changes and it stops here.
  2. It revokes each one's active rules about the other.
  3. It deletes the grants each holds on the other's resources.
  4. It refuses the requests that wait on a pending ask between the two (`decision_basis = 'connection-removed'`).
  5. It rejects those asks, with `approver_id` NULL.

  The connection row goes first because filing an ask, approving one and saving a rule each read that row with a shared lock (`FOR SHARE`). Each of them either commits first and is cleared by the steps above, or waits and then finds no connection.

  On a deadlock (MySQL error 1213) the transaction is tried up to three times in all.
- Written by: the connection endpoints (`/api/v1/connections/*`).

## resource_types

The kinds of resource, such as `calendar`.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | INT, auto | no | | Primary key |
| `owner_id` | CHAR(36) | yes | | NULL for a built-in kind. Otherwise the user who made this custom kind |
| `name` | VARCHAR(100) | no | | Such as `calendar` |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |

- Keys: unique (`owner_id`, `name`). Foreign key `owner_id` to `users(id)`.
- The seed adds five built-in kinds: `calendar`, `documents`, `reminder`, `notes` and `contacts`. MySQL lets NULLs repeat under a unique key, so the key does not keep built-in names unique. The seed's `NOT EXISTS` and the custom-kind check do.
- A custom kind comes from `POST /api/v1/resources/types`. Its name starts with a letter, uses only letters, digits and `_`, and has at most 64 characters. It may not match a built-in kind or one of the owner's kinds, case ignored. The same call adds the kind's permissions and the owner's `resources` row. An owner can make at most 20 custom kinds, each with at most 10 permissions.
- Rules cover the five built-in kinds only.
- Written by: the seed and `POST /api/v1/resources/types`.

## resource_permissions

The permissions of each kind, such as `read`.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | INT, auto | no | | Primary key |
| `resource_type_id` | INT | no | | The kind |
| `name` | VARCHAR(100) | no | | Such as `read` |

- Keys: unique (`resource_type_id`, `name`). Foreign key `resource_type_id` to `resource_types(id)`.
- The seed adds nine rows: `read` and `write` for `calendar`, `documents`, `reminder` and `notes`, and `read` only for `contacts`.
- A custom kind's permissions are lower-cased and must match `[a-z][a-z0-9_]{0,30}`.
- Written by: the seed and `POST /api/v1/resources/types`.

## resources

One user's own resource of a kind: "Ashish has a calendar". Grants and asks point at it.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | CHAR(36) | no | | Primary key |
| `resource_type_id` | INT | no | | The kind |
| `owner_id` | CHAR(36) | no | | The owner |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |

- Keys: unique (`owner_id`, `resource_type_id`), so an owner has one row per kind. The request path reads this key. Foreign keys to `resource_types(id)` and `users(id)`.
- Every user has all five built-in kinds. Sign-up adds the rows (`EnsureDefaultResources`), and the boot seed adds any that are missing.
- Written by: sign-up, the boot seed, and `POST /api/v1/resources/types` for a custom kind.

## access_grants

The grant: this person may use this permission on this resource until `expires_at`. Only a grant lets another person's request through. The owner needs no grant.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `user_id` | CHAR(36) | no | | Who holds the grant |
| `resource_id` | CHAR(36) | no | | The owner's resource |
| `permission_id` | INT | no | | The permission |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | Set again each time the grant is made again |
| `expires_at` | TIMESTAMP | yes | | When it ends. NULL is forever |
| `made_by` | ENUM('owner','rule') | no | `'owner'` | `owner`: the owner approved an ask. `rule`: an allow rule made it |
| `rule_id` | BIGINT | yes | | The rule that made it. NULL when the owner did |

- Keys: primary key (`user_id`, `resource_id`, `permission_id`), and the index `idx_access_grants_rule` (`rule_id`) for a rule's revoke. Foreign keys: `user_id` to `users(id)`, `resource_id` to `resources(id)`, `permission_id` to `resource_permissions(id)`. No foreign key on `rule_id`.
- A grant that has ended stays in the table. The next approval, or the next grant from a rule, writes over it.
- The owner's approval makes a grant for 1 hour by default. The owner can choose other hours, or `-1` for forever. The end is computed in SQL:

```sql
INSERT INTO access_grants (user_id, resource_id, permission_id, expires_at)
VALUES (?,?,?, IF(? = 0, NULL, DATE_ADD(NOW(), INTERVAL ? SECOND))) AS new_row
ON DUPLICATE KEY UPDATE expires_at = new_row.expires_at, made_by = 'owner', rule_id = NULL,
  created_at = CURRENT_TIMESTAMP;
```

  An approval over a grant that a rule made turns it into the owner's grant, so a later revoke of that rule leaves it. Hours that would end the grant after 2038-01-19 03:14:07 UTC, the last moment a TIMESTAMP holds, are refused before the insert, and the ask stays pending.
- Deleted by: Revoke on a grant (`POST /api/v1/grants/revoke`, one grant or all of one person's), a rule's revoke (the grants with its `rule_id`), and Remove connection.
- Written by: the owner's approval (see `access_requests`) and an allow rule (see `rules`).

### The grant check

Once a request is classified, this check runs before any rule is looked at (`CheckAccessBasis` in `internal/app/repository/grant.go`):

```sql
SELECT basis FROM (
    SELECT 1 AS ord, 'owner' AS basis
    FROM resources WHERE id = ? AND owner_id = ?
  UNION ALL
    SELECT 2, 'grant:direct'
    FROM access_grants
    WHERE resource_id = ? AND permission_id = ? AND user_id = ?
      AND (expires_at IS NULL OR expires_at > NOW())
) x ORDER BY ord LIMIT 1;
```

| Answer | Meaning |
|---|---|
| `owner` | The sender owns the resource |
| `grant:direct` | The sender holds a live grant. A live grant that a rule made gives this answer too, and then no rule is looked at |
| no row | No live grant. A rule may answer next |

The answer is stored in `hops.decision_basis`.

## rules

One row per accepted rule: the owner's answer, given in advance, to a grant request from one named person. A row is never edited, only revoked. Only Accept in the rule conversation creates rules.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | BIGINT, auto | no | | Primary key. A bigger id was accepted later |
| `owner_id` | CHAR(36) | no | | Whose rule |
| `sender_id` | CHAR(36) | no | | The person it is about |
| `resource_type` | VARCHAR(100) | no | | A built-in kind, such as `calendar` |
| `permission` | VARCHAR(100) | no | | `read` or `write`. `contacts` has `read` only |
| `access` | ENUM('allow','deny') | no | | |
| `starts_at` | TIMESTAMP | no | | The card's start, or the moment of Accept |
| `ends_at` | TIMESTAMP | yes | | When it ends. NULL is forever |
| `status` | ENUM('active','revoked') | no | `'active'` | See below |
| `typed_sentence` | TEXT | no | | What the owner typed: all their messages in the conversation, one per line. Only the newest 65,535 bytes when longer |
| `card_sentence` | TEXT | no | | The card's fixed sentence for this rule. Each moment in it is a token in UTC, such as `[[2026-11-24T12:30:00Z]]`. The web app shows it in the viewer's own time |
| `conversation_id` | CHAR(36) | yes | | The conversation that made it |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |
| `revoked_at` | TIMESTAMP | yes | | When it was revoked |

- Keys: the index `idx_rules_answer` (`owner_id`, `sender_id`, `resource_type`, `permission`, `status`, `id`), which is what the rule lookup reads. No unique key and no foreign keys.
- `resource_type` and `permission` are the same strings a request carries (`hops.resource_type` and `hops.action`), so the lookup needs no id.
- A block on read is one row, `permission = 'read'` with `access = 'deny'`. It also answers write requests, so there is no second row for write.
- Accept saves every rule of the card in one transaction with the turn, so a card is saved whole or not at all. Each rule is inserted only while its two people are connected: the insert reads their `connections` row with a shared lock (`FOR SHARE`). A Remove connection at the same moment either goes first, and no rule is saved, or waits and then revokes it. When an insert finds no connection, the turn writes nothing, and the conversation runs the click once more from the same pause. That run reads the connections again, so the re-check answers as for anyone who is no longer a connection. On a deadlock (MySQL error 1213) the save is tried once more. An empty start is written as `COALESCE(FROM_UNIXTIME(?), NOW())`, the database's own clock.
- A TIMESTAMP ends at 2038-01-19 03:14:07 UTC. `rules.Check` refuses a start or an end after that moment before the insert.

| `status` | Meaning |
|---|---|
| `active` | Answers while `starts_at <= NOW()` and `ends_at` is NULL or later. After its end it stays `active`: nothing changes it, and the screens say "ended" |
| `revoked` | Revoked by the owner (`POST /api/v1/rules/revoke`) or by Remove connection. `revoked_at` is set, and it never answers again |

- The owner's revoke is one transaction. It sets `status = 'revoked'` and `revoked_at` only where the rule is the caller's and still `active`. Only when that changed a row does it delete the grants with this `rule_id`. So a second revoke, or one by someone else, changes nothing. On a deadlock (MySQL error 1213) it is tried up to three times in all.
- Written by: Accept in the rule conversation, `POST /api/v1/rules/revoke`, and Remove connection.

### How a rule answers

The rule lookup runs only when the sender holds no live grant and rules are on (`RULES_ENABLED` is not `false`, `0`, `off` or `no`). The request's permission is passed twice (`RuleRepository.Answer`):

```sql
SELECT id, access, UNIX_TIMESTAMP(ends_at) FROM rules
WHERE owner_id = ? AND sender_id = ? AND resource_type = ?
  AND (permission = ? OR (? = 'write' AND permission = 'read' AND access = 'deny'))
  AND status = 'active' AND starts_at <= NOW() AND (ends_at IS NULL OR ends_at > NOW())
ORDER BY id DESC LIMIT 1;
```

- The newest rule that covers the moment wins: the biggest id.
- A block on read also answers a write request. An allow never covers the other permission: an allow on read does not answer a write request, and an allow on write does not answer a read request.

| Answer | What happens |
|---|---|
| no row | The owner is asked (see `access_requests`) |
| `deny` | The request is stored `denied`, with `decision_basis = 'rule:<id>'`. No ask and no grant are written |
| `allow` | The rule makes a grant (below), and the grant check runs again. With a live grant the request goes on, with `decision_basis = 'rule:<id>'`. Without one, the owner is asked |
| an error | The request is stored `failed`, with the reason "something went wrong on hop's side. Try again in a moment." The error goes only to the server log |

The grant an allow rule makes ends when the rule ends. The end is copied in SQL, and only from a rule that is still active:

```sql
INSERT INTO access_grants (user_id, resource_id, permission_id, made_by, rule_id, expires_at)
SELECT ?, ?, ?, 'rule', r.id, r.ends_at FROM rules r WHERE r.id = ? AND r.status = 'active'
ON DUPLICATE KEY UPDATE made_by = 'rule', rule_id = r.id,
  expires_at = r.ends_at, created_at = NOW();
```

The row count cannot tell whether a grant was made, which is why the grant check runs again. `AnswerAt` (`internal/app/repository/rule.go`) is the same lookup in Go, for the sentence Hop shows after Accept and after a revoke. A test holds the two to the same answers.

## access_requests

An ask: "may this person use this permission on my resource?". It waits for the owner. A rule never writes here: when a rule answers, the `hops` row with `decision_basis = 'rule:<id>'` is the record.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | CHAR(36) | no | | Primary key |
| `hop_id` | CHAR(36) | yes | | The request that filed the ask |
| `requester_id` | CHAR(36) | no | | Who asks |
| `resource_id` | CHAR(36) | no | | The owner's resource |
| `permission_id` | INT | no | | The permission asked for |
| `status` | ENUM('pending','approved','rejected') | no | | See below |
| `approver_id` | CHAR(36) | yes | | The owner, once decided. NULL when Remove connection rejected it |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |
| `decided_at` | TIMESTAMP | yes | | When it was decided |
| `notified_at` | TIMESTAMP | yes | | When a pull daemon's poll handed the ask out, for the owner's notification. NULL until then |

- Keys: foreign keys `hop_id` to `hops(id)`, `requester_id` and `approver_id` to `users(id)`, `resource_id` to `resources(id)`, `permission_id` to `resource_permissions(id)`. No unique key. The request's `hops` row is written first, because of the foreign key on `hop_id`.
- One pending ask per requester, resource and permission is a rule in code, not a key. The request path looks for a pending ask first (`FindPending`). A repeat joins it, and its `hops.approval_request_id` names the ask, so a reject refuses the repeat too. The link reads the ask after it is set: when the owner answered between the look and the link, the repeat gets that answer at once (`LinkAsk` in `internal/app/repository/hop.go`). The look and the insert run under one lock in the server's memory (`fileOrReuseRequest` in `internal/app/mcp/hop_send.go`), so two first requests at the same moment file one ask. The lock holds within one server process.
- An ask is filed only while the two are connected. The insert is an `INSERT ... SELECT` that reads their `connections` row with a shared lock (`FOR SHARE`), so a Remove connection at the same moment either goes first, and nothing is filed, or waits and then rejects the new ask. When nothing is filed, the request is refused: "You are not connected to this person."

| `status` | Meaning |
|---|---|
| `pending` | Waiting for the owner |
| `approved` | The owner approved, on the dashboard or on the notification. The grant was made, and the requests waiting on it were marked `owner-approve`, in the same transaction |
| `rejected` | The owner rejected it (`approver_id` set), or Remove connection did (`approver_id` NULL). The requests waiting on it were refused in the same transaction |

- Approve is one transaction, tried up to three times in all on a deadlock (MySQL error 1213): first it reads the two people's `connections` row with a shared lock, then the ask, only while it is `pending`, then the grant (the SQL under `access_grants`), then the requests waiting on the ask, the same ones a reject refuses. An ask that was already decided, or whose two people are no longer connected, changes nothing, and the owner is told "request already decided". No request runs: the requests that waited stay `pending_approval`, and the sender sends again.

```sql
UPDATE hops SET decision_basis = 'owner-approve'
WHERE to_user_id = ? AND (id = ? OR approval_request_id = ?)
  AND status = 'pending_approval';
```

- Reject is one transaction, tried up to three times in all on a deadlock (MySQL error 1213):

```sql
UPDATE access_requests SET status = 'rejected', approver_id = ?, decided_at = CURRENT_TIMESTAMP
WHERE id = ? AND status = 'pending';

UPDATE hops SET status = 'denied', status_reason = ?, decision_basis = 'owner-reject'
WHERE to_user_id = ? AND (id = ? OR approval_request_id = ?)
  AND status = 'pending_approval';
```

- A pull daemon's poll with `asks=1` hands out the oldest `pending` ask on the owner's resources whose `notified_at` is NULL, and only when no job waits (`ClaimNextAsk` in `internal/app/repository/request.go`). It reads that ask, then claims it:

```sql
UPDATE access_requests SET notified_at = CURRENT_TIMESTAMP
WHERE id = ? AND status = 'pending' AND notified_at IS NULL;
```

  One changed row means this poll has the ask. Otherwise another poll took it, or it was decided a moment before, and the poll tries the next one, three tries in all. So each ask is handed out once, and an approved or rejected ask never is.
- Written by: the request path (a new ask), the owner's decision on the dashboard (`POST /api/v1/requests/decide`) or on the notification (`POST /api/v1/daemon/requests/{id}/decide`), a pull daemon's poll (`notified_at`), and Remove connection.

## hops

One row for each call of the `hop` MCP tool with a known sender and a message of 1 to 4096 bytes, failures included, except a call that the daily limit refuses or whose count fails (below). It is the activity log, what the sender's `hop_status` reads, and the job queue of a pull daemon. A row is inserted once, already at its first status, and later updates move it on.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | CHAR(36) | no | | Primary key, the hop id |
| `from_user_id` | CHAR(36) | no | | The sender |
| `to_user_id` | CHAR(36) | yes | | The owner. NULL when the name never resolved, on a "not connected" refusal at the connection check, and on a server error in the parser, a lookup, or the grant or rule check. Those rows show only in the sender's log |
| `to_handle` | VARCHAR(255) | no | | The name the parser read from the message. A name over 255 bytes makes the request `invalid`, and is stored cut to the whole characters that fit |
| `resource_id` | CHAR(36) | yes | | The owner's resource, once the request is classified |
| `resource_type` | VARCHAR(100) | yes | | The kind, such as `calendar` |
| `action` | VARCHAR(100) | yes | | The permission, such as `read` |
| `message` | TEXT | no | | The sender's message, at most 4096 bytes |
| `status` | ENUM, 9 values | no | | See below |
| `status_reason` | TEXT | yes | | The refusal sentence, why the request is invalid or failed, or "no live grant for `<kind>`/`<permission>`" while it waits for the owner |
| `response_text` | TEXT | yes | | The receiver's answer, at most 65,535 bytes: a longer one keeps the whole characters that fit in 65,521 bytes, then `…[truncated]`. Bytes that are not valid UTF-8 are stored as U+FFFD. A receiver's error text goes into `status_reason` the same way |
| `artifact_count` | INT | no | 0 | Artifacts in the receiver's answer |
| `callback_token_hash` | CHAR(64) | yes | | SHA-256 of an async agent's one-time reply token |
| `callback_expires_at` | TIMESTAMP | yes | | When that token ends, 15 minutes after it is made |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |
| `updated_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP, also on update | Every change sets it. The janitor reads it |
| `instruction` | TEXT | yes | | The parser's cleaned text of the message. Stored only on a request queued for a pull daemon, which runs later from this row |
| `approval_request_id` | CHAR(36) | yes | | The waiting ask that this request joined as a repeat. A decision does not clear it |
| `decision_basis` | VARCHAR(191) | yes | | Why the request was allowed or refused, or that the owner approved the ask it waits on (below). Never sent to a client |

- Keys: the indexes `idx_from_user` (`from_user_id`, `created_at`) and `idx_to_user` (`to_user_id`, `created_at`) for the activity log. Foreign keys `from_user_id` and `to_user_id` to `users(id)`, `resource_id` to `resources(id)`. No foreign key and no index on `approval_request_id`, so statements that use it also name `to_user_id`.
- There is no guard against duplicates: when a sender retries a write, it runs twice. `HopRepository.FindRecentDuplicate` exists, and nothing calls it.
- The daily limit: right after the sender is known, before any model call, the `hop` tool counts the sender's rows with `created_at > NOW() - INTERVAL 1 DAY`, every status (`CountSentLastDay`, which reads `idx_from_user`). At 300 it refuses the call with "You have sent too many requests in the last 24 hours. Try again later." and writes no row. A count that fails refuses the call too, with no row either.
- Written by: the `hop` MCP tool, the `hop_setup` MCP tool (its connection test, a request from the owner to themselves), the daemon's job routes, the async reply route, the owner's decision, Remove connection, and the janitor.

| `status` | Meaning |
|---|---|
| `received` | In the ENUM. Never written |
| `invalid` | The request could not be resolved: no name, a name over 255 bytes, an unknown name, a name that matches several connections, nothing in the owner's catalog fits, or a custom kind the owner has no resource for |
| `denied` | Refused. `decision_basis` and `status_reason` say how (below) |
| `pending_approval` | No live grant and no rule answered. The request waits for the owner on the server, and is never sent, also after the owner approves its ask (`decision_basis = 'owner-approve'`) |
| `queued` | An allowed request, waiting for the owner's pull daemon to take it |
| `dispatched` | Sent to a push receiver, at work in an async agent (callback token set), or taken by the pull daemon |
| `responded` | The receiver answered |
| `declined` | The receiver's daemon or agent answered "declined" |
| `failed` | A server error (the parser, the database, no receiver registered), a receiver that could not be reached or did not answer, an error from the receiver, a queued request whose access ended before a pull daemon took it, or a janitor sweep. `status_reason` says which (below) |

`decision_basis` on a request that was let through:

| Value | Meaning |
|---|---|
| `owner` | The sender's own resource |
| `grant:direct` | A live grant |
| `rule:<id>` | An allow rule made the grant for this request |

On a refused request (`denied`):

| `decision_basis` | `status_reason` | When |
|---|---|---|
| `rule:<id>` | "Denied by the owner." | A deny rule answered |
| `owner-reject` | "Denied by the owner." | The owner rejected the ask it waited on, on the dashboard or on the notification |
| `connection-removed` | "You are not connected to this person." | Remove connection rejected the ask it waited on |
| `baseline-injection` | The screen's reason | The prompt-injection screen refused a request that the sender's own resource, a live grant or an allow rule let through. It is the last check before such a request is sent |
| NULL, and `to_user_id` NULL | "You are not connected to this person." | The sender is not a connection of the person named |
| NULL, with `to_user_id` set | "You are not connected to this person." | The connection was removed after the connection check, and filing the ask found no connection (see `access_requests`) |

On a request that waits (`pending_approval`), `owner-approve` means the owner approved the ask it waits on. It is not sent, and the sender sends it again.

`decision_basis` is also NULL when no decision was reached:

- on `invalid` rows, and on `hop_setup`'s test;
- on a request that waits for the owner, also when looking up or filing its ask failed and it became `failed`;
- on a `failed` row from a server error in the parser, a lookup, or the grant or rule check.

On a failed request (`failed`), `status_reason` is one of these, or a janitor sweep's (below):

| `status_reason` | When |
|---|---|
| "the request could not be read right now. Try again in a moment." | The request parser failed at one of its two model calls, for example with the model down or with an answer it could not read. A message with no name, or one that fits nothing in the owner's catalog, is `invalid` instead. The error goes only to the server log |
| "something went wrong on hop's side. Try again in a moment." | Hop's own side failed on the request path, such as a database error in a lookup, the grant or rule check, the ask's filing, or arming an async callback. The error goes only to the server log |
| "`<username>` has no daemon registered to receive hops" | The owner has no receiver |
| "`<username>`'s receiver could not be reached or did not answer." | The push or the async trigger failed: no connection, no answer in 120 seconds, an HTTP error, an empty or unreadable reply, or a private address the server refuses. It is written only while the request is still `dispatched`, so an async agent's answer that reached the callback first stands. The error goes only to the server log, with each URL's password and query masked |
| "receiver reported an error (no detail)" | The receiver answered `error` with no text: a push reply, a pull result or an async callback |
| The receiver's own text | The receiver answered `error` with text |
| "The access ended before this request was picked up. Send it again." | A queued request whose sender no longer owns the resource or holds a live grant when a pull daemon's poll reaches it (see "How a request moves") |
| `setup test dispatch failed: <error>` or `setup test trigger failed: <error>` | `hop_setup`'s test request failed: the agent could not be reached, gave an HTTP error or gave an empty reply. The same text, error and all, is in `hop_setup`'s answer to the owner's agent |

A request that was let through keeps its basis when it fails later, for example with no receiver registered, on an error from the receiver, or in a janitor sweep. The owner's activity log (`GET /api/v1/hops`) reads `rule:<id>` and `owner-reject` from it, on refused requests the owner received. Both sides' logs read `owner-approve` from it, as `approved`, and so does `hop_status`.

### How a request moves

A request that is let through goes to the owner's receiver (see `daemons`):

| Receiver | Path |
|---|---|
| A push daemon, or an agent in `sync` mode | `dispatched`, then `responded`, `declined` or `failed` in the same call. The call waits up to 120 seconds, also when the sender stops their own call: the answer is kept for `hop_status` |
| An agent in `async` mode | `dispatched`, with a callback token. The agent's answer to `POST /api/v1/hops/{id}/response` sets the end status, in one UPDATE that needs the token, `callback_expires_at > NOW()` and `dispatched`, and clears the token. So a token works once |
| A pull daemon | `queued`. The daemon's poll (`GET /api/v1/daemon/jobs`) waits up to 50 seconds and looks again every 2 seconds. It takes the oldest `queued` row that has no `approval_request_id`, with an UPDATE from `queued` to `dispatched`, so two polls never take the same row. The same UPDATE checks the grant again, in SQL with `NOW()`: the sender must still own the resource or hold a live grant for the request's permission. A row that fails this check becomes `failed`, with "The access ended before this request was picked up. Send it again.", and the poll tries the next row. The result (`POST /api/v1/daemon/jobs/{id}/result`) sets the end status only while the row is `dispatched`, belongs to that owner and has no callback token, so a second result changes nothing |
| None registered | `failed` |

### A request that waits for the owner

With no live grant and no rule that answers, the request waits for the owner on the server, whatever the owner's receiver is. It is never sent.

1. The row is stored `pending_approval`, with no `instruction`. The ask is filed, or a waiting one is joined. A repeat that joins gets `approval_request_id`, and brings no second notification. When filing finds the two no longer connected, the row becomes `denied` instead (see `access_requests`).
2. A new ask wakes a parked poll of the owner's pull daemon. A poll with `asks=1` hands the ask out once, for the owner's notification, and sets its `notified_at` (see `access_requests`). The ask carries nothing of the request.
3. Approve, on the dashboard or on the notification: the ask becomes `approved`, and the grant is made. The requests waiting on it stay `pending_approval`, marked `owner-approve`, and are never sent: `hop_status` and the hops feed tell the sender that the owner approved and to send the request again. The new request goes through on the grant.
4. Reject, on either: the request becomes `denied` (`owner-reject`).
5. Remove connection: the request becomes `denied` (`connection-removed`).
6. No sweep touches `pending_approval`, so such a row never times out. An ask that nobody answers stays `pending`.

### The janitor

`internal/server/janitor.go` starts at boot and runs every minute. Three sweeps set `status = 'failed'` on requests whose `updated_at` is more than 10 minutes old:

| Sweep | Matches | `status_reason` |
|---|---|---|
| `FailStaleDispatched` | `dispatched` with a callback token: an async agent that never answered. It also clears the token | "receiver's agent never responded (async callback timed out)" |
| `FailStaleQueued` | `queued`: a job that nothing took | "receiver's daemon never picked this up (it did not poll in time)" |
| `FailStaleClaimed` | `dispatched` with no callback token: a job that was taken and got no result, or a push left by a crash | "receiver's daemon claimed this but never posted a result" |

The 10 minutes count from the row's last change. An async agent's callback token lives 15 minutes, longer than its sweep's 10.

## rule_conversations

The owner's conversation with Hop that makes rules: the flow's saved state and the pause it waits at. An owner has at most one open conversation.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | CHAR(36) | no | | Primary key. A new id for each conversation |
| `owner_id` | CHAR(36) | no | | Whose conversation |
| `status` | ENUM('open','saved','given_up','closed') | no | `'open'` | See below |
| `pause_id` | VARCHAR(64) | yes | | The pause the flow waits at. NULL while a turn runs |
| `waiting_for` | ENUM('reply','decision') | yes | | `reply`: the owner's next message. `decision`: Accept or Edit on the card |
| `card_id` | CHAR(36) | yes | | The card now showing |
| `prompt_hash` | CHAR(64) | no | | Hash of the system prompt and the tool list the conversation began with |
| `state` | MEDIUMBLOB | yes | | The flow's saved state as Eino writes it: readable JSON that holds the owner's words. Cleared when the conversation ends |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |
| `updated_at` | TIMESTAMP | no | CURRENT_TIMESTAMP, also on update | Every change sets it. The 2-minute and 24-hour closes read it |
| `open_owner` | CHAR(36), generated, stored | yes | | `IF(status = 'open', owner_id, NULL)` |

- Keys: the unique key `uniq_rule_conversations_open_owner` (`open_owner`) and the index `idx_rule_conversations_owner` (`owner_id`). No foreign keys.
- The unique key on `open_owner` holds one open conversation per owner. A second open row for the same owner fails it (MySQL error 1062), and the message gets 409 "a turn is already running". The open conversation is found with `WHERE open_owner = ?`, which reads that key. The index on `owner_id` serves the daily limit.

| `status` | Meaning |
|---|---|
| `open` | The owner's live conversation. With `pause_id` NULL a turn runs. Otherwise it waits at that pause, for what `waiting_for` says |
| `saved` | Accept saved the card's rules |
| `given_up` | Hop gave up and wrote its `give_up` message. This happens when the check refuses the handed-over presets for the third time in one turn, when the turn uses its 8 model calls while the check is sending presets back, or when a card goes back for the fifth time in the conversation (Edit, a message while it shows, or a failed Accept) |
| `closed` | Closed by "New rule", by a turn that ran over 2 minutes, after 24 hours with nothing new, by another prompt hash, or by a first turn that failed |

- Taking a turn is one UPDATE that sets `pause_id` to NULL, only while it still holds the pause the request read. Accept and Edit also need `waiting_for = 'decision'` and the card's id. So only the first of two clicks takes the turn, and an old card cannot take it.
- A finished turn writes the row, any new rules and the new messages in one transaction, only while the conversation is still `open` with its turn running. A failed turn adds its messages and writes the old `pause_id` back, or closes the conversation when it was the first turn.
- Before every lookup of the open conversation, one UPDATE closes it, and clears `state`, `pause_id`, `waiting_for` and `card_id`, when a turn has run for over 2 minutes (its process died), when nothing happened for 24 hours, or when `prompt_hash` differs from the server's. "New rule" closes it the same way, but never while a turn runs.
- Written by: the rule conversation (`internal/app/rules`) only.

## rule_messages

The chat as the owner sees it. Rows are only added.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | BIGINT, auto | no | | Primary key, and the order of the chat |
| `conversation_id` | CHAR(36) | no | | The conversation |
| `role` | ENUM('owner','hop') | no | | Who said it |
| `kind` | ENUM('text','card','done','give_up') | no | | `text`: a message. `card`: a card. `done`: Hop's sentence after Accept. `give_up`: Hop's sentence when it gives up, "I could not understand the policy, sorry" |
| `body` | TEXT | no | | The text. For a card, JSON with its id, its sentences and its presets |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |

- Keys: the index `idx_rule_messages_conversation` (`conversation_id`, `id`). No foreign key.
- The daily limit is 200 owner messages in a rolling 24 hours. It counts the rows with `role = 'owner'`, joined to `rule_conversations` for the owner. It is checked before a message and before an Accept or Edit click.
- An owner row with an empty `body` is an Accept or Edit click whose turn failed. It counts for the daily limit, and the conversation endpoints never show it.
- Written by: the rule conversation only.

## daemons

Each user's one receiver: where and how a request reaches them.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `user_id` | CHAR(36) | no | | Primary key. The owner |
| `endpoint_url` | VARCHAR(2048) | no | | Where the server sends requests. `''` for a pull daemon |
| `secret` | VARCHAR(255) | no | | The shared secret. Each registration makes a new one. The server sends it as `X-Hop-Secret`, and a pull daemon signs in with it |
| `kind` | ENUM('daemon','agent') | no | `'daemon'` | `daemon`: the hop daemon. `agent`: an agent's own webhook |
| `adapter` | ENUM('generic','openclaw','hermes') | no | `'generic'` | For an agent: the wire format |
| `mode` | ENUM('sync','async') | no | `'sync'` | For an agent: the answer comes in the reply (`sync`) or later through the callback (`async`). `openclaw` is always async, and `hermes` always sync |
| `inbound_token` | VARCHAR(512) | no | `''` | For `openclaw` and `hermes`: the agent's own token, sent as its Bearer |
| `last_seen` | TIMESTAMP | yes | | The receiver's last sign of life |
| `updated_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP, also on update | |
| `transport` | ENUM('push','pull') | no | `'push'` | `push`: the server sends to `endpoint_url`. `pull`: the daemon asks the server for jobs |

- Keys: primary key `user_id`, a foreign key to `users(id)`.
- `secret` and `inbound_token` must be sent back on the wire, so they cannot be hashed. They are sealed with AES-256-GCM, keyed by `ENCRYPTION_KEY`, and start with `enc:v1:`. With no key set they are stored as written, and the server warns at boot. A value without the prefix reads as plain text. A sealed value that the key cannot open, after the key changed or was removed, fails every lookup of the row until the owner registers again. The API never returns `inbound_token`. It returns `secret` once, in the reply to the `POST /api/v1/daemon` that made it. `hop_setup` shows a generic agent its secret once too.
- A registration refuses, and never cuts, an `endpoint_url` over 2048 characters or an `inbound_token` over 300 bytes. A token of 300 bytes still fits its column once sealed.
- `last_seen` is set after a push the receiver accepted, on every job poll, after a job result, and by `hop_setup`'s test. A new registration (`POST /api/v1/daemon`, `hop_setup`) clears it, so it stays empty until the new receiver is seen.
- Only the hop daemon with `transport = 'pull'` gets asks for the owner's notification, and only on a poll with `asks=1`.
- Written by: `POST /api/v1/daemon` (registering again makes a new secret) and the `hop_setup` MCP tool (an agent). Both write one upsert. A row that cannot be read, such as one sealed with another `ENCRYPTION_KEY`, counts as there: the upsert replaces it, and the reply says `rotated`.

## daemon_capabilities

The tool list an agent reports through the MCP tool `hop_sync_capabilities`.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `user_id` | CHAR(36) | no | | The agent's owner |
| `tool_name` | VARCHAR(255) | no | | |
| `description` | TEXT | yes | | |
| `mapped_type` | VARCHAR(100) | yes | | The built-in kind whose word the tool's name contains, such as `calendar` for a name with `gcal`. NULL when none matches |
| `updated_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP, also on update | |

- Keys: primary key (`user_id`, `tool_name`). Foreign key `user_id` to `users(id)`.
- Each sync replaces the owner's whole list in one transaction, at most 200 tools. The key's collation ignores case and accents. Names that differ only in case count once, and the first is kept. Names that differ only by an accent also make one row: the insert is `INSERT ... AS new_row ON DUPLICATE KEY UPDATE description = new_row.description, mapped_type = new_row.mapped_type`, so the first name stays with the last one's description and kind.
- Nothing reads the table: the grant check, the rules and the web app do not use it.
- Written by: `hop_sync_capabilities`.

## api_keys

Long-lived keys for `/mcp`, one or more per user. A key is `hop_` and 64 hex characters, shown once. Only its SHA-256 hash is stored.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | CHAR(36) | no | | Primary key |
| `user_id` | CHAR(36) | no | | The owner of the key |
| `key_hash` | CHAR(64) | no | | SHA-256 of the key. Unique, so a sign-in is one lookup |
| `prefix` | VARCHAR(16) | no | | The key's first characters, such as `hop_3f9a2b1c`, to recognize it |
| `label` | VARCHAR(100) | no | `''` | The owner's name for the key. A longer one is refused |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |
| `last_used_at` | TIMESTAMP | yes | | Set on each sign-in with the key |
| `revoked_at` | TIMESTAMP | yes | | Set on revoke. A revoked key cannot sign in |

- Keys: unique `key_hash`. Foreign key `user_id` to `users(id)`.
- A client sends the key as `Authorization: Bearer <key>`. Each key is revoked on its own.
- Written by: `/api/v1/keys` (create) and `/api/v1/keys/revoke`, a pairing claim (a new key), and `/mcp` (`last_used_at`).

## pairing_codes

A code, `HOP-` and 16 characters from an alphabet without `I`, `L`, `O`, `0` and `1`, that an agent trades for a new API key, so the key itself is never pasted.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | CHAR(36) | no | | Primary key |
| `user_id` | CHAR(36) | no | | The signed-in user who made the code |
| `code_hash` | CHAR(64) | no | | SHA-256 of the code. Unique |
| `status` | ENUM('pending','claimed','expired') | no | `'pending'` | See below |
| `api_key_id` | CHAR(36) | yes | | The key the claim made |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |
| `expires_at` | TIMESTAMP | no | | 15 minutes after the code was made |
| `claimed_at` | TIMESTAMP | yes | | |

- Keys: unique `code_hash`, and the index `idx_pairing_user` (`user_id`, `status`). Foreign key `user_id` to `users(id)`.
- The claim is one transaction. A conditional UPDATE sets `claimed` only while the code is `pending` and `expires_at > NOW()`, and only when it changed the row is the new key inserted into `api_keys`. So a code works once, and a claim that loses makes no key. When the insert fails, the code stays `pending`.

| `status` | Meaning |
|---|---|
| `pending` | Made, not claimed yet |
| `claimed` | Traded for a key |
| `expired` | Never written. `GET /api/v1/pair/status` reports it for a pending code past `expires_at` |

- Written by: `POST /api/v1/pair/start` (signed in) and `POST /api/v1/pair/claim` (public).

## device_codes

How `hop init` signs in through the browser. The CLI holds a secret that only it knows. A signed-in person approves the short code, and the CLI's next poll gets a normal web session. This is how an account with no password, such as a Google account, signs in from a terminal.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `id` | CHAR(36) | no | | Primary key |
| `user_code_hash` | CHAR(64) | no | | SHA-256 of the short code the person reads, `HOP-XXXXXX`. Unique |
| `device_secret_hash` | CHAR(64) | no | | SHA-256 of the 32-byte secret only the CLI holds |
| `status` | ENUM('pending','approved','denied','claimed','expired') | no | `'pending'` | See below |
| `user_id` | CHAR(36) | yes | | The signed-in account that approved or denied it |
| `hostname` | VARCHAR(120) | no | `''` | The computer's name, shown on the approval page |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |
| `expires_at` | TIMESTAMP | no | | 10 minutes after the start |
| `approved_at` | TIMESTAMP | yes | | When it was approved or denied |

- Keys: unique `user_code_hash`, and the index `idx_device_user` (`user_id`, `status`). No foreign key on `user_id`, because the row is made before anyone is known.
- Every UPDATE checks `expires_at > NOW()`, so nothing sweeps this table. A poll must match both hashes on one row. The claim, from `approved` to `claimed`, is one conditional UPDATE, so polls that race get one session.

| `status` | Meaning |
|---|---|
| `pending` | Started by `POST /api/v1/device/start`, not answered |
| `approved` | A signed-in person approved it (`POST /api/v1/device/approve`) |
| `denied` | A signed-in person denied it (`POST /api/v1/device/deny`) |
| `claimed` | The CLI's poll (`POST /api/v1/device/poll`) took the session |
| `expired` | Never written. The read path reports it after `expires_at` |

- Written by: the device sign-in endpoints (`/api/v1/device/*`).

## oauth_clients

OAuth 2.1 clients for `/mcp`: MCP hosts that sign in with an access token instead of a `hop_` key. They register themselves at `/oauth/register` (RFC 7591). They are public clients: PKCE S256 is required, and no client secret is stored.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `client_id` | CHAR(36) | no | | Primary key |
| `redirect_uris` | TEXT | no | | A JSON array |
| `client_name` | VARCHAR(255) | no | `''` | |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |

- Each redirect must be http or https on `localhost`, `127.0.0.1` or `[::1]`, or https on a host of `OAUTH_REDIRECT_HOSTS`, with no user part, and at most 2048 characters. The JSON array must fit its TEXT column, 65,535 bytes, and `client_name` may have at most 255 characters. Anything else is refused, never cut.
- Written by: `/oauth/register`.

## oauth_codes

Authorization codes. Only the SHA-256 hash is stored. A code lives 2 minutes and works once.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `code_hash` | CHAR(64) | no | | Primary key. SHA-256 of the code |
| `client_id` | CHAR(36) | no | | The client |
| `user_id` | CHAR(36) | no | | The user who approved |
| `redirect_uri` | VARCHAR(2048) | no | | |
| `code_challenge` | VARCHAR(255) | no | | The PKCE challenge |
| `scope` | VARCHAR(255) | no | `''` | |
| `resource` | VARCHAR(2048) | no | `''` | |
| `consumed` | TINYINT | no | 0 | 1 once the code was used |
| `expires_at` | TIMESTAMP | no | | |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |

- Keys: foreign keys `client_id` to `oauth_clients(client_id)` and `user_id` to `users(id)`.
- `/oauth/authorize` refuses a `code_challenge` or `scope` over 255 characters, or a `resource` over 2048, before the consent page, so a stored value always fits.
- `/oauth/token` spends a code in a transaction that reads it with `SELECT ... FOR UPDATE` and sets `consumed`, so a replayed code fails.
- Written by: `/oauth/authorize` and `/oauth/token`.

## oauth_refresh_tokens

Refresh tokens. Only the SHA-256 hash is stored. A token lives 30 days and works once.

| Column | Type | Null | Default | Meaning |
|---|---|---|---|---|
| `token_hash` | CHAR(64) | no | | Primary key. SHA-256 of the token |
| `client_id` | CHAR(36) | no | | The client |
| `user_id` | CHAR(36) | no | | The user |
| `scope` | VARCHAR(255) | no | `''` | |
| `resource` | VARCHAR(2048) | no | `''` | |
| `revoked` | TINYINT | no | 0 | 1 once the token was used |
| `expires_at` | TIMESTAMP | no | | |
| `created_at` | TIMESTAMP | yes | CURRENT_TIMESTAMP | |

- Keys: foreign keys `client_id` to `oauth_clients(client_id)` and `user_id` to `users(id)`.
- A token is rotated on use: a transaction reads it with `SELECT ... FOR UPDATE` and sets `revoked = 1`, then a new token is made.
- Access tokens are not stored. They are JWTs that live 1 hour, signed with `OAUTH_SIGNING_KEY`. With none set, the key is derived from `JWT_SECRET`.
- Written by: `/oauth/token`.

## Full reset

To start from an empty schema, drop the database and create it again. The next boot makes the schema:

```bash
mysql -uroot -e "DROP DATABASE netlayer; CREATE DATABASE netlayer"
```

A test database (the one in `TEST_DSN`, such as `hoptest`) holds the same schema, and is reset the same way:

```bash
mysql -uroot -e "DROP DATABASE IF EXISTS hoptest; CREATE DATABASE hoptest"
```
