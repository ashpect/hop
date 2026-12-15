# Build: the data

Written 2026-11-23. Tables for Version 1. The schema is still created on boot by `db.InitDB` in `hop-backend/internal/app/db/db.go`. There is no migration tool.

**Production starts from an empty database** (Ashish, 2026-11-23). So nothing is migrated. Old tables and columns are simply taken out of `InitDB`, and every database is dropped and created again. Locally that is `netlayer`, and also the test databases that hold the same schema: `hoptest` (the `TEST_DSN` in `CLAUDE.md` and CI) and `netlayer_test` (the `TEST_DSN` in `sample.env`):

```bash
mysql -uroot -e "DROP DATABASE netlayer; CREATE DATABASE netlayer"
mysql -uroot -e "DROP DATABASE IF EXISTS hoptest; CREATE DATABASE hoptest"
```

## Removed

| What | Why |
|---|---|
| Tables `user_policies`, `policy_rules`, `policy_feedback`, `judge_decisions` | The old policy layer and the judge |
| Tables `groups`, `group_members` | Groups come back in Version 2 |
| Table `friends` | Replaced by `connections`. It held private nicknames and had no accept step. It goes in step 2, with the nickname lookup that reads it |
| `users.policy_mode` | Only stored and echoed |
| `access_grants.grantee_type` | Only groups used it |
| `access_requests.kind`, `access_requests.meta` | Only the judge used them |
| `hops.card_reclaims`, `daemons.honors_execute_authorization` | Judge only |
| Seed: the "friends" group for every user, and its calendar/read grant that never ends | Today every new user's friends group can read their calendar. That goes |
| Seed: the built-in resource `remoteQuery` | It is not in the table in `02-onboarding.md`. Removing it is Ashish's decision (Ashish, 2026-11-24). The hop daemon rejects it today. But agent receivers (OpenClaw, Hermes, a webhook) do get it, the request parser uses it as its catch-all, and `hop_setup` sends its connection test with it. So the parser prompt and `hop_setup` change with it. The "Ask my agent" tile on Home and Sharing is this resource, so the tile goes too |

## New: `connections`

One row per pair of people, whoever asked.

| Column | Type | Meaning |
|---|---|---|
| `id` | BIGINT, auto | |
| `user_low`, `user_high` | CHAR(36) | The two user ids, smaller one first, so a pair can only have one row |
| `requested_by` | CHAR(36) | Who asked |
| `status` | `pending` or `accepted` | |
| `created_at` | TIMESTAMP | |
| `accepted_at` | TIMESTAMP, may be empty | Empty while pending |

- Unique on (`user_low`, `user_high`), and `CHECK (user_low < user_high)`. The check stops a reversed pair and a person paired with themselves. Without it, both got in (tested).
- Index on `user_high`, so listing a person's connections does not scan the table.
- **Decline, cancel and remove all delete the row.** The two can connect again later.
- If B asks A while A's request to B is pending, the row becomes `accepted`. One `INSERT ... ON DUPLICATE KEY UPDATE` does it. It sets `accepted_at` before `status`, because MySQL applies the assignments left to right. A repeat of your own ask changes nothing. As built in `repository/connection.go`:

```sql
INSERT INTO connections (user_low, user_high, requested_by, status)
VALUES (LEAST(?, ?), GREATEST(?, ?), ?, 'pending') AS new_row
ON DUPLICATE KEY UPDATE
  accepted_at = IF(connections.status = 'pending' AND connections.requested_by <> new_row.requested_by,
                   NOW(), connections.accepted_at),
  status      = IF(connections.requested_by <> new_row.requested_by, 'accepted', connections.status);
```

- The existing row's columns are named with the table name, as in `connections.status`. With the row alias and plain `status` and `requested_by`, MySQL refused the statement with error 1052, "Column 'status' in field list is ambiguous" (tested in the build, step 2).

Are two people connected. The query orders the pair itself, so the caller can pass the two ids in any order. With the plain `user_low = ? AND user_high = ?`, the wrong order returned nothing for an accepted pair (tested):

```sql
SELECT 1 FROM connections
WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?) AND status = 'accepted';
```

## New: `rules`

One row per accepted rule, as in `01-policy-addition.md`. A row is never edited. It is only revoked.

| Column | Type | Meaning |
|---|---|---|
| `id` | BIGINT, auto | Also the order: a bigger id was accepted later |
| `owner_id`, `sender_id` | CHAR(36) | Whose rule, and about whom |
| `resource_type` | VARCHAR(100) | The identifier, such as `calendar` |
| `permission` | VARCHAR(100) | Such as `read` |
| `access` | `allow` or `deny` | |
| `starts_at` | TIMESTAMP | The preset's `From`, or the moment of Accept |
| `ends_at` | TIMESTAMP, may be empty | Empty means forever |
| `status` | `active` or `revoked`, default `active` | |
| `typed_sentence`, `card_sentence` | TEXT | What the owner typed, and the card's sentence for this rule. On a card with two rules, each row keeps its own sentence. Since step 4, `card_sentence` holds each moment as a token, the exact moment in UTC, as `[[2026-11-24T12:30:00Z]]`, so it never goes stale. The web app shows each token in the viewer's own time (Ashish, 2026-11-24). `typed_sentence` is plain text. As built in step 5, `typed_sentence` is all the owner's messages in the conversation, joined with a new line, and only the newest 65,535 bytes when they are longer (my pick) |
| `conversation_id` | CHAR(36), may be empty | The conversation that made it. Empty for rows the step 3 tests insert. As built in step 5, Accept sets it |
| `created_at` | TIMESTAMP | |
| `revoked_at` | TIMESTAMP, may be empty | |

- Index on (`owner_id`, `sender_id`, `resource_type`, `permission`, `status`, `id`), which is exactly what the answer query reads. On 50,000 rules the query read one index entry in the usual case (tested). On 2026-11-24 the new query, with the condition for write requests, ran on local MySQL 9.5.0 with 12 cases and gave all 24 expected answers (script and output in `impl/trials/sql-checks/one-row-answer.sh` and `one-row-answer.out.txt`). With 10,000 more rules in the table, a read request still read one index entry. A write request reads the active read entries and write entries for that owner, person and resource, and sorts them by id. In the test that was 2 entries. It is a handful of rows, and fine for Version 1. If it ever matters, two lookups (one for write, one for a deny on read) and taking the bigger id would fix it. That is not tested.
- The identifiers are the same strings a request already carries (`hops.resource_type` and `hops.action`), so the rule check needs no id lookups.
- **A block on read is one row:** `permission = 'read'`, `access = 'deny'`. That row also answers write requests (the query below). There is no second row for write (Ashish, 2026-11-24: "One record").

Answering a grant request. The conditions and the order are the note's. The query also returns `id` and the end, uses this file's column names, and reads the end through `UNIX_TIMESTAMP`. Read raw, `ends_at` comes back in the session's time zone, and Go read it 5.5 or 8 hours off (tested):

```sql
SELECT id, access, UNIX_TIMESTAMP(ends_at) FROM rules
WHERE owner_id = ? AND sender_id = ? AND resource_type = ?
  AND (permission = ? OR (? = 'write' AND permission = 'read' AND access = 'deny'))
  AND status = 'active' AND starts_at <= NOW() AND (ends_at IS NULL OR ends_at > NOW())
ORDER BY id DESC LIMIT 1;
```

- The request's action is passed twice. For a write request, the active deny rules on read are candidates too, because blocking read blocks write (`03-grants.md`, Ashish, 2026-11-24). The newest id still wins. For a read request only rules about read are candidates. An allow never covers the other permission: an allow on write does not answer a read request, and an allow on read does not answer a write request (least access, my pick).

**Rule times and the database's time zone.** Rule times are exact moments that come from Go, not from `NOW()`. They are written as whole Unix seconds with `FROM_UNIXTIME(?)` and read back with `UNIX_TIMESTAMP(col)`. That way the database session's time zone does not shift them. This held under seven session zones (tested). A zone with daylight saving could still shift a moment in the hour that repeats, but the server pins its connections to UTC. Comparing with `NOW()` stays in SQL. The repo's convention says a time compared with `NOW()` is computed in SQL. Rule times are a stated exception, because they are moments the owner named. An empty `From` is written with `COALESCE(FROM_UNIXTIME(?), NOW())`, so it uses the database's own clock.

## New: `rule_conversations` and `rule_messages`

`rule_conversations`, one row per conversation:

| Column | Type | Meaning |
|---|---|---|
| `id` | CHAR(36) | A new id for every conversation, never used again |
| `owner_id` | CHAR(36) | |
| `status` | `open`, `saved`, `given_up`, `closed`, default `open` | |
| `pause_id` | VARCHAR(64), may be empty | The pause the flow is waiting at. Empty while a turn is running |
| `waiting_for` | `reply` or `decision`, may be empty | Empty before the first pause and after the end |
| `card_id` | CHAR(36), may be empty | The card now showing |
| `prompt_hash` | CHAR(64) | A hash of the system prompt and the tool list the conversation started with (`12-rule-flow.md`) |
| `state` | MEDIUMBLOB | The flow's saved state, as Eino writes it. Readable JSON with the owner's words, 2 to 14 KB in the test. Cleared when the conversation ends |
| `created_at` | TIMESTAMP | |
| `updated_at` | TIMESTAMP, `ON UPDATE CURRENT_TIMESTAMP` | So the claim below stamps when a turn started. As built in step 5, it is `NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP`. The default is set at insert, so a first turn that dies before any update can still be closed (my pick) |
| `open_owner` | CHAR(36), generated and stored | `IF(status = 'open', owner_id, NULL)`, for the bullet below |

- **As built in step 5** (`db.go`): the unique key is `uniq_rule_conversations_open_owner (open_owner)`, and the index is `idx_rule_conversations_owner (owner_id)`. Like `rules`, the two tables have no foreign keys (my pick).
- **One open conversation per owner** is held by the table: a unique key on the stored generated column `open_owner = IF(status = 'open', owner_id, NULL)`. A second open row for the same owner fails, other owners are not affected, and a new one can open once the first has ended (tested). To find the owner's open conversation, the query says `WHERE open_owner = ?`, which uses that key and reads one key entry. On MySQL 8.4 it used the unique key under both connection collations: `utf8mb4_general_ci`, the Go driver's default, and `utf8mb4_0900_ai_ci` (tested). With the index on `owner_id` below, `WHERE owner_id = ? AND status = 'open'` reads all of that owner's rows, not the whole table (tested). So `WHERE open_owner = ?` stays the lookup to use.
- Index on `owner_id`, for the daily limit below (my pick).

`rule_messages`, the chat as the owner sees it. Rows are only added:

| Column | Type | Meaning |
|---|---|---|
| `id` | BIGINT, auto | The order |
| `conversation_id` | CHAR(36) | |
| `role` | `owner` or `hop` | |
| `kind` | `text`, `card`, `done`, `give_up` | |
| `body` | TEXT | The text, or the card as JSON |
| `created_at` | TIMESTAMP | |

- Index on (`conversation_id`, `id`), so reading a conversation's messages does not scan the table.
- As built in step 5: `role` and `kind` are ENUMs, `body` is `TEXT NOT NULL`, and the index is `idx_rule_messages_conversation`. A card's `body` is the card as JSON: its id, its sentences and its presets. A failed turn's line is a `text` row.

Taking a turn is one update. It only succeeds for the first of two clicks:

```sql
UPDATE rule_conversations SET pause_id = NULL
WHERE id = ? AND owner_id = ? AND status = 'open' AND pause_id = ?;
```

- **Accept and Edit also name the card:** they add `AND waiting_for = 'decision' AND card_id = ?`, with the card id the app sent. The app sends a card id, never a pause id. The server reads the pause id from the row before the claim. With the pause id alone, an old card's Accept took the turn (tested). As built in step 5, a message typed while a card shows claims with the pause id alone, because it is an Edit with text.
- **A failed turn gives the turn back:** the old `pause_id` is written back. Eino has written nothing by then, so that pause still works and no budget is used (tested).
- **A finished turn is one transaction:** one `UPDATE` writes `state`, `pause_id`, `waiting_for` and `card_id` together, and the new messages and any rule rows are inserted with it. Eino hands the state to its store inside the call and returns the new pause id only afterwards, so the store keeps the state in memory for that one request (`12-rule-flow.md`).
- **A dead turn:** a turn that has been running for more than two minutes is treated as dead, because its process died after the claim. Without this the conversation stays locked for good (tested). Before a new claim, this closes it, and the owner starts again. As built in step 5 (`CloseStale`), the same statement also closes a conversation with no activity for 24 hours, and one begun under another prompt hash, and every close also clears the pause, `waiting_for` and the card (my pick). It runs before every lookup of the open conversation, the GET too:

```sql
UPDATE rule_conversations
SET status = 'closed', state = NULL, pause_id = NULL, waiting_for = NULL, card_id = NULL
WHERE open_owner = ?
  AND ((pause_id IS NULL AND updated_at < NOW() - INTERVAL 2 MINUTE)
       OR updated_at < NOW() - INTERVAL 24 HOUR
       OR prompt_hash <> ?);
```

- **The daily limit** counts the owner's messages over the last 24 hours: `rule_messages` joined to `rule_conversations`, with `role = 'owner'`. `rule_messages` has no owner column. A rolling 24 hours is my pick: "today" by date gave different counts under different session zones (tested). No extra table. As built in step 5:

```sql
SELECT COUNT(*) FROM rule_messages m JOIN rule_conversations c ON c.id = m.conversation_id
WHERE c.owner_id = ? AND m.role = 'owner' AND m.created_at > NOW() - INTERVAL 24 HOUR;
```

The other statements, as built in step 5 (`repository/rule_conversation.go`):

- **Start.** `INSERT INTO rule_conversations (id, owner_id, prompt_hash) VALUES (?, ?, ?)`. The row has no pause id, so its first turn is running. When the owner already has an open conversation, the `open_owner` key refuses the insert (error 1062), and the request gets 409.
- **A failed turn.** In one transaction: the owner's message and Hop's line are added, then `UPDATE rule_conversations SET pause_id = ? WHERE id = ? AND status = 'open' AND pause_id IS NULL`, with the old pause id. On the first turn there is no old pause, so it is `SET status = 'closed', state = NULL WHERE id = ? AND status = 'open'`. The messages are kept even when the conversation was closed meanwhile, so the daily count stays true.
- **A finished turn.** In one transaction. First the conversation, only while it is still open with its turn running. No row changed means it was closed meanwhile, and nothing is written:

```sql
UPDATE rule_conversations SET state = ?, pause_id = ?, waiting_for = ?, card_id = ?, status = ?
WHERE id = ? AND owner_id = ? AND status = 'open' AND pause_id IS NULL;
```

  Then, on Accept, each rule in the card's order. It is inserted only while the two are connected, reading their connection row with a shared lock, so a Remove connection at the same moment either goes first or waits and then revokes it. No row inserted fails the turn, and the card comes back:

```sql
INSERT INTO rules (owner_id, sender_id, resource_type, permission, access, starts_at, ends_at,
                   typed_sentence, card_sentence, conversation_id)
SELECT ?, ?, ?, ?, ?, COALESCE(FROM_UNIXTIME(?), NOW()), FROM_UNIXTIME(?), ?, ?, ?
FROM connections
WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?) AND status = 'accepted'
FOR SHARE;
```

  Then the owner's rules are read back inside the transaction, the "Done" sentence is worked out from them, and the new messages are added.
- **New rule.** The open conversation is closed with the statement above, with `AND pause_id IS NOT NULL` in place of the three conditions. So it never closes a running turn, and the request gets 409. With no open conversation it changes nothing, and the answer is still 200.
- **The tests.** The MySQL tests in `rules/conversation_test.go` and `repository/rule_conversation_test.go` hold each "(tested)" guard of this part in code: one open conversation per owner, a stale card's Accept, a failed turn giving the turn back, a dead turn, the rolling 24 hours, and a card saved both or neither.

## Changed

| Table | Change |
|---|---|
| `access_grants` | New `made_by` (`owner` or `rule`, default `owner`) and `rule_id` (BIGINT, may be empty), with an index on `rule_id` for the revoke. This is "each grant records how it was made". An ended grant row is kept and used again, so the owner's approval (`grantUpsertSQL` in `repository/grant.go`, which `Upsert` and `Approve` in `repository/request.go` share) also sets `made_by = 'owner', rule_id = NULL`. Since step 2, approving an ask is one transaction (`Approve`): it marks the ask approved, then makes the grant, so an approve that races a Remove connection leaves no grant. Without that, revoking an old rule deleted a grant the owner had just approved (tested). Today's `Upsert` uses `VALUES()` inside `ON DUPLICATE KEY UPDATE`, which works but gives a deprecation warning (1287) on MySQL 8.4 and 9.5, so this edit also moves it to the row alias form. As built, the foreign key from `user_id` to `users` is back too. It is in `CREATE TABLE` only, so only a new database gets it (my pick) |
| `access_requests` | No new column. One ask per person, resource and permission: while one waits, a repeat joins it, as today (`fileOrReuseRequest` in `mcp/hop_send.go`), and is not logged as its own row (Ashish, 2026-11-24). When a rule answers, no row is written at all. The `hops` row with `decision_basis = rule:<id>` is the record: the request the rule approves (allow) or the refused request (deny). The grant also names its rule (my pick, from Ashish's answer to question 9) |
| `hops` | No new column. `decision_basis` gets the value `rule:<id>` when a rule answers: on the refused request for a deny, which is what the log link reads, and on the request an allow rule approves (my pick). As built, it also gets `owner-reject` and `connection-removed`, on a request refused because the ask it waited on was rejected by the owner or by Remove connection (my pick). `approval_request_id`, which marks a request held for the device card, is also set on a repeat that joined a waiting ask, so a reject refuses the repeat too (my pick) |

A grant made by a rule copies its end from the rule inside SQL, so no time passes through Go. It only takes a rule that is still active. Without `r.status = 'active'`, a rule revoked a moment before still made a grant with no end (tested):

```sql
INSERT INTO access_grants (user_id, resource_id, permission_id, made_by, rule_id, expires_at)
SELECT ?, ?, ?, 'rule', r.id, r.ends_at FROM rules r WHERE r.id = ? AND r.status = 'active'
ON DUPLICATE KEY UPDATE made_by = 'rule', rule_id = r.id,
  expires_at = r.ends_at, created_at = NOW();
```

- The rows-affected count cannot tell whether a grant was made: it is 1 for a new row, 2 for an updated one, and 0 for an unchanged row or a rule that is gone. So the code runs the grant check again after the insert.

## What each revoke does

| Action | Writes |
|---|---|
| Revoke a grant | Deletes the grant row, as today |
| Revoke a rule | In one transaction: sets the rule to `revoked` with `revoked_at`, only where `status = 'active'` and `owner_id` is the caller. Then, only if that update changed a row, deletes the grants whose `rule_id` is that rule. So grants are deleted only when the caller owns the rule and it was still active. A second revoke, or one by someone else, changes nothing. Without that check, a revoke by someone else still deleted the owner's grant on MySQL 8.4 (tested). When MySQL reports a deadlock (error 1213), the transaction is tried up to three times in all (see the next row) |
| Remove a connection | Clears both directions (Ashish, 2026-11-24). In one transaction, in this order: revokes each one's rules about the other, deletes the grants each holds on the other's resources, marks the requests that wait on a pending ask between the two `denied`, with the reason "You are not connected to this person." and `decision_basis = connection-removed` (my pick), rejects the asks still pending between the two in both directions (Ashish, 2026-11-24), and deletes the connection row. Rules go first: with grants first, a rule answering at the same moment deadlocked (tested). When MySQL reports a deadlock (error 1213), the transaction is tried up to three times in all. On MySQL 8.4, with rules first, it did not deadlock against a rule answering at the same moment (0 in 100 rounds). It still did against a revoke of one of the pair's rules at the same moment (6 in 100 rounds). One more try always worked, and nothing was left behind (tested). Those runs cleared one direction only. The built code clears both, and so far has run only on local MySQL 9.5.0, not on 8.4 |
| Reject an ask | As built in step 3 (`Reject` in `repository/request.go`). In one transaction: marks the ask `rejected`, only while it is `pending`, then marks the requests still waiting on it `denied`, with the reason "Denied by the owner." and `decision_basis = owner-reject` (my pick). Those are the request that filed the ask and the requests linked to it by `approval_request_id`, while they are `pending_approval`, `queued` or `dispatched`. An ask that is no longer pending changes nothing, and the owner is told "request already decided". When MySQL reports a deadlock (error 1213), the transaction is tried up to three times in all: a reject can deadlock with a Remove connection of the same pair (tested) |

## Known limits

- **TIMESTAMP ends in January 2038.** The Go check refuses an end after 2038-01-19 03:14:07 UTC (Unix 2147483647) and an end before the start, before the insert. As built in step 4, it is `Check` in `rules/checks.go`, and it refuses a start after that moment too. The database alone is not enough. It refuses ends from 2038 up to the year 3001. But from the year 3001 on, or for a negative number, `FROM_UNIXTIME` returns empty, and the rule would be saved as forever (tested). "Forever" itself is stored as an empty end, so it is not affected.
- **No history of connections.** A removed connection leaves no row.
