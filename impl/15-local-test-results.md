# Local test run, 2026-11-23 and 24

## In short

- About 100 agents tested today's app, checked 301 statements in the plan and the notes, and ran five spikes (small trial programs).
- Today's repository is healthy. All five CI lanes pass with no skips, and the release build works. The backend lane passes on MySQL 9.5 and on MySQL 8.4.
- The plan's first SQL and flow had real bugs: a revoked rule could still make a grant, removing a connection could deadlock, a stale card could be accepted, and a dead turn locked a conversation for good. The fixes are now in `11-data.md` to `14-screens-and-endpoints.md`.
- The final SQL ran on MySQL 9.5 and on MySQL 8.4. The 8.4 run found two problems in its text (see "Final SQL on MySQL 8.4"). Both are now written into `11-data.md`, but neither has run in code. The guards in code were never run. The Claude trial failed 2 of 7 conversations in every run. 15 questions went to Ashish, and he answered them on 2026-11-24 (`16-note-proposals.md`).

## How it was run

- About 100 agents, on 2026-11-23 and 24: 47 in the first run, 55 in the second run, and a few in the wrap-up.
- The first run used the Fable model. Ashish had it stopped when the account's weekly Fable use read 86 percent. So it stopped before all its agents had finished. 8 second looks were cut off. Its four long spikes (SQL, flow, Phoenix, and the re-check of the Claude trial) still delivered their reports.
- The second run used Opus: second looks at claims, a second agent on each spike, and a critic.
- The wrap-up also used Opus. It had the fixer of the build files, a review of the fixer, two runs on MySQL 8.4, and the writer of this file.
- Every lane had its own database (`hopwf_*`) and its own ports. The repository was read-only for the test agents. Each agent compared `git status` before and after, and none found a change of its own.
- Paid model calls were capped per lane. The agents that used the API key report that it was never printed or written.
- The code of three spikes was copied into `impl/trials/` (`flow-spike`, `sql-checks`, `phoenix-spike`), so it survives a reboot. The scratch folders under `/private/tmp/.../scratchpad/wf-test` are temporary.
- "Ran once" below means one run only. "Not re-run" means a second agent read the logs but did not run it again.

## Today's repository

| Check | Result |
|---|---|
| Backend, MySQL 9.5 | Pass. gofmt, vet and build clean. 20 packages ok, 10 with no tests. 406 top-level tests (825 with subtests), 0 skips. The 5 CI sentinel tests pass. The race test on `internal/app/repository` passes |
| Backend, MySQL 8.4.13 (Docker) | Pass. 825 `--- PASS` lines, 0 FAIL, 0 SKIP. The 5 sentinels and the race test pass. It counted 22 packages ok and 9 with no tests, against 20 and 10 on 9.5. Nobody looked into that. gofmt, vet and build were not run in this lane |
| Policy service | Pass. 25 tests (23 top-level, 2 subtests), 0 skips, no network calls |
| Daemon | Pass. 218 tests on Python 3.13 and again on 3.12 |
| Human-gold review | Pass. Verify ok, 21 tests |
| Frontend | Pass. Type check of both projects, vite build, lint (0 errors, 2 warnings), 27 tests. CI does not run `npm test` |
| Release build (the `deploy.yml` steps) | Pass. Static linux/amd64 server, 22 MB. vite build with an empty Clerk key. `bash -n deploy/provision.sh`. Not run: `npm ci` and the deploy itself |
| Browser check of the web app | Pass. Sign-in with Clerk off, then Home, People, Person, Discover, Rules, Activity, Sharing and Agent render with 0 console errors. Deny and the "1h" approve work. Revoke deletes the grant |
| Live end-to-end run | Pass, with the receiver stub, not the real daemon. 10 scenarios and 1 extra, 14 hops, 26 parser calls. A second agent reproduced all 16 items it checked, with 9 more hops |
| SQL spike's checks on MySQL 8.4.13 | 434 of 435 pass. `TestExplain` fails: on 8.4 the suggested functional key `IF(status='open', owner_id, NULL)` is not used for lookup when the connection collation is `utf8mb4_general_ci`, the Go driver's default. 9.5 uses it. The plan now uses a stored generated column `open_owner` instead. The final run on 8.4 shows that `WHERE open_owner = ?` uses its unique key under both collations (see "Final SQL on MySQL 8.4") |

The end-to-end scenarios were: register two users with keys, a receiver for B, no grant gives pending, approve then deliver, grant and hops listed, revoke then pending again, reject, unknown recipient, asking for your own calendar, and the old rule path. The parser used `claude-haiku-4-5`.

## What today's app does that the plan relies on

All of these were seen live. The second agent of the end-to-end run reproduced each one, unless the line says otherwise.

- **User search.** `POST /api/v1/getUserByUsername` gives any signed-in user another user's id, username, name and email. With no token it answers 401. Discover finds exact usernames only (browser check only).
- **A new user** has six built-in resources: calendar, documents, reminder and notes (read, write), contacts (read) and `remoteQuery` (query). The web app shows `remoteQuery` as an "Ask my agent" tile on Sharing and Home (browser check only).
- **A new user** also has an empty `friends` group with a calendar read grant that never ends (`expires_at` NULL). Anyone added to that group passes the access check with no request.
- **Friends.** There is no HTTP route for friends (404). The `hop` tool reads the `friends` nickname table, but nothing can write it, and it starts empty.
- **`POST /api/v1/grants`** is an in-memory mock. It answers "granted" for anything, even a user, resource or permission that does not exist. It stores nothing and gives no access.
- **No grant.** The hop is recorded as `pending_approval` and an ask is filed. A second hop reuses the pending ask ("already pending").
- **Approve.** The default grant lasts exactly 3600 seconds. The first hop's row stays `pending_approval`, and the sender must send again. `hop_status` still says pending after an approval (seen by the second agent only).
- **Default time on the dashboard.** The server and the device card default to one hour. The request card on the Person page starts on 24 hours (from code, second look).
- **Reject.** The ask row becomes `rejected`. The hop row is not touched, `hop_status` still says pending, and the next hop files a new ask, so the owner is asked again.
- **Revoke** deletes the grant row. The next hop is pending again.
- **Rules today.** A rule is looked at only after a grant exists. With "no one can read my calendar" active and no grant, the hop was still told pending. `GET /api/v1/access/check` ignores rules (seen by the second agent only).
- **The old compiler** stored "wf_ikpy can't read my calendar" as `refused`, and it blocked nothing. The cause, read from code and not tested: the tokenizer splits usernames on `_` and `-`.
- **What the sender is told.** Pending starts `PENDING APPROVAL` and says to resend after approval. A rule denial is an error that quotes the owner's rule text to the sender. Delivered starts `DONE`. An unknown name gives `unknown recipient "wf_zzqx"` after one model call.
- **Your own resource.** An owner asking for their own calendar is allowed with no grant (`decision_basis` `owner`).
- **Time.** The server's connections run at `+00:00`, set by the DSN. This Mac's MySQL runs at IST, so a plain `mysql` session shows the same row 5 h 30 min later. The API returns UTC with `Z`.
- **Other things seen, each by one agent only.** The server and the dev web server listen on all interfaces. Register answers 201 where `docs/contract.md` says 200. `docs/startup.md` lists 13 tables and the server made 22. The server logs `dispatching` twice per delivered hop, and the stub got one request.
- **A trap for later runs (first agent only).** The agent's shell carries `ANTHROPIC_BASE_URL`, and the Anthropic Go SDK reads it by itself. A server started from such a shell would send its model calls there. Start the server with a clean environment.

## The plan's facts

A first look checked every statement about today's code in `impl/10` to `impl/14` and in the five notes. A seventh group compared the build files with the notes.

| Group | Statements | Confirmed | Imprecise | Wrong | Unverifiable | Changes the build |
|---|---|---|---|---|---|---|
| `10-plan.md` | 52 | 31 | 20 | 0 | 1 | 10 |
| `11-data.md` | 30 | 21 | 8 | 0 | 1 | 5 |
| `12-rule-flow.md` | 76 | 62 | 11 | 1 | 2 | 4 |
| `13-requests-and-grants.md` | 38 | 27 | 11 | 0 | 0 | 8 |
| `14-screens-and-endpoints.md` | 43 | 31 | 11 | 1 | 0 | 7 |
| The five notes | 34 | 16 | 14 | 3 | 1 | 6 |
| **About today, total** | **273** | **188** | **75** | **5** | **5** | **40** |
| Notes against plan | 28 problems | | 25 | 3 | | 17 |

- So 85 of 273 statements about today were off in some way. Most were imprecise, not wrong. The counts come from the claim lists. The agents' own summaries differ by one or two in three groups.
- 65 claims got a second look: 19 in the first run and 46 on Opus. 62 kept the first verdict. 3 changed: `today-29` wrong to confirmed, `today-20` imprecise to confirmed, `today-23` wrong to imprecise. No third look settled the two that flipped.
- 8 second looks were cut off when the first run stopped. 5 were redone on Opus. `screens-39`, `today-02` and `today-06` have a first look only.
- What happened to them: the fixer made 114 changes in the five build files, each with lines before and after. The notes were not edited. They got 22 proposals (P1 to P22) instead, now in `impl/16-note-proposals.md`. A review checked all 114 changes and fixed 12 more things.

## The spikes

| Spike | Ran on | Checked again by | Result |
|---|---|---|---|
| SQL | MySQL 9.5, then 8.4 | Two agents re-ran `run.sh` on 9.5. A last agent ran the final SQL on 8.4 | 435 of 435 on 9.5, 434 of 435 on 8.4. Final SQL on 8.4: 18 of 20 statements as expected |
| Eino saved state | MySQL 9.5, fake nodes, 0 model calls | A second agent re-ran everything | 21 of 28 checks pass. The 7 others found unsafe behaviour |
| Claude trial | `claude-haiku-5-5`, 3 paid runs | Two agents read the logs, no paid re-run | `ok=false`: 2 of 7 conversations never end as expected |
| Eino graph with the real Claude node (flow) | Haiku 5.5 and MySQL 9.5 | A second agent re-ran all 12 scenarios, a third some | All pass for the first two agents. One paid re-run of scenario 3 differed |
| Phoenix | Docker, fake model, 0 model calls | Two agents re-ran it | 25 of 25 checks pass |

### SQL

- **Proved:** every table and statement in `11-data.md` runs, and the notes' examples give the expected answers. 132 example rows (11 from `03-grants.md`, 22 from `01-policy-addition.md`, under 4 session zones) all pass.
- **Numbers:** 435 checks, 15 Go tests, the same result in 4 runs. 37 of the passing checks are HAZARD checks, which pass when a predicted bug shows up. Writing with `FROM_UNIXTIME(?)` and reading with `UNIX_TIMESTAMP(col)` gave 343 of 343 reads right across 7 zones. The answer query on 50,442 rules reads 1 index entry in the usual case and 200 at worst, about 177 µs each.
- **Bugs found:** a revoked rule still made a grant. The owner's approval kept `made_by = rule`, so revoking the old rule deleted it. Removing a connection in the plan's order deadlocked (error 1213) in 4 of 4 runs. The answer query read `ends_at` raw, which came back up to 8 hours off. An end past year 3001 or below 0 was saved as "forever". Reversed and self pairs got in. Four indexes were missing.
- **On 8.4:** every result matched 9.5 except the functional key lookup above. The rules-first order and the `status = 'active'` filter passed there too, in one run.
- **Changed in the plan:** most of its 23 plan changes went into `11-data.md`. Items 17 to 20 and 23 were skipped as unclear (see below).

### Final SQL on MySQL 8.4

A last agent built the schema from `11-data.md` as it reads now and ran each statement on MySQL 8.4.13 (Docker `mysql:8.4`). The server had strict `sql_mode` and `explicit_defaults_for_timestamp = 1`. Every session ran at `+00:00`. The mutual ask, the write-back, the revoke and the remove are prose in `11-data.md`, so the agent wrote that SQL from the prose. The container is removed. The files are in `mysql84-final/` (see the end of this file).

| Statement | Result on 8.4 |
|---|---|
| Schema, 11 tables | Loads. The `CHECK`, the generated column `open_owner`, `uniq_open_owner` and the new indexes are created |
| `CHECK (user_low < user_high)` | A reversed pair and a self pair are refused (error 3819) |
| Mutual ask | Pending, still pending, then accepted with `accepted_at` set. With `status` assigned first, `accepted_at` stays empty, as the plan says |
| Connected query, pair in both orders | 1 and 1 once accepted, empty while pending, empty for a third person |
| Answer query | Skips the revoked, future and ended rules. Returns the end as Unix seconds. Uses `idx_rules_answer` |
| End after 2038 | Refused by the column (error 1292). Year 3001 and a negative number give empty, as "Known limits" says |
| Claim for a message | 1 row, then 0. Another owner 0 |
| Write-back after a failed turn | The old pause works again |
| Claim for Accept and Edit | Old card 0 rows, current card 1, second Accept 0 |
| Claim stamps `updated_at` | Yes |
| Dead-turn close | Closes only a row claimed more than 2 minutes ago. Frees `open_owner` |
| Grant made by an active rule | 1 row, `made_by = rule`, end copied from the rule. A forever rule over it gives an empty end |
| Grant made by a revoked rule | 0 rows. An existing row is left alone |
| Owner's approval over a rule-made row | Becomes `made_by = owner`, `rule_id` empty. A later revoke of the old rule keeps it. Warning 1287: `VALUES()` is deprecated. Not an error |
| Revoke a rule | **Not as expected.** Owner: 1 rule, 1 grant. Second revoke: 0 and 0. Someone else: the `UPDATE` changes 0 rows, but the `DELETE` as described still deletes the owner's grant |
| Remove a connection | Rules revoked, grants deleted, pending asks rejected both ways, row gone. The other direction is kept, as the plan said then |
| One open conversation per owner | A second open row is refused (error 1062). Another owner gets in. A new one opens after the first ends |
| `WHERE open_owner = ?` | Uses `uniq_open_owner` (`const`, 1 row) under `utf8mb4_general_ci` and `utf8mb4_0900_ai_ci`, and through the Go driver with a prepared `?` |
| Race: remove a connection against a rule answering, 50 rounds, twice | 0 deadlocks, 0 errors, nothing left behind. The `r.status = 'active'` filter stopped the grant in 37 and 33 rounds |
| Race: remove a connection against a rule revoke, 50 rounds, twice | **Not as expected.** Deadlock 1213 in 4 and in 2 rounds. Each worked when retried once. Nothing was left behind |

What this settles:

- The generated column `open_owner` works on 8.4. The lookup through its key no longer depends on the collation. The old 8.4 problem with the key on an expression is gone.
- The `CHECK`, the claims, the dead-turn close, the rule-grant insert and the owner's approval all work on 8.4.
- Removing a connection in the new order does not deadlock against a rule that answers.

What it does not settle, or showed was wrong in `11-data.md`:

- **Revoke by someone else.** `11-data.md` said it "changes nothing". That holds only if the code skips the `DELETE` when the `UPDATE` changed 0 rows, or if the `DELETE` only touches the caller's rules. The file did not say which. It is now written into `11-data.md`: the grants are deleted only when the update changed a row. This has not run in code.
- **Deadlock with a revoke.** Removing a connection still deadlocks against a rule revoke at the same moment. The remove locks `idx_rules_answer` and waits for the rule's row. The revoke holds the row and waits for the index entry. Either side can lose. The losing transaction rolls back whole, so the data stays right, but the caller gets an error. `11-data.md` gave no retry. It is now written into `11-data.md`: both transactions are tried once more on a deadlock. This has not run in code.
- **`WHERE owner_id = ? AND status = 'open'`.** `11-data.md` said this reads the whole table. With the index on `owner_id` that the same section adds, it does not (`ref` on `idx_rule_conversations_owner`). It still reads all of the owner's rows, so `open_owner` stays the better lookup. `11-data.md` now says so.
- Not run: clearing the other direction when a connection is removed (Ashish chose both directions on 2026-11-24), and the daily-limit count, which `11-data.md` gives no SQL for.
- The statements ran once and the races twice, on one machine. No real handler ran this SQL.

### Eino saved state

- **Proved:** loops, pauses, both budgets and a resume from MySQL in a new OS process all work. A failed turn writes nothing, so the same pause can be retried.
- **Numbers:** a saved row is 1,839 bytes at the first pause. One resume takes 0.656 ms at the median (0.909 ms in the re-run). In 240 races with no lock, a double Accept saved the rule twice in 80 of 80 trials.
- **Unsafe behaviour found:** a stale pause id is not a no-op. Eino re-pauses and kills the live card. A finished conversation can be replayed, and after its row is deleted a late call starts a new run. The row holds a second, graph-level id that replaces the whole state. Removing or retyping a state field drops data with no error. Renaming the state type, the graph or the paused node breaks open conversations. `json.RawMessage` in the state cannot pause.
- **Changed in the plan:** `12-rule-flow.md` now says never call Eino for a conversation that is not open, turn a wrong id away in SQL first, store only `InterruptContexts[0].ID`, keep the history as strings, and write the state and the pause id in one UPDATE.

### Claude trial

- **Proved:** the mechanics work. 70 calls in 3 runs, no API error, strict tools, thinking blocks and the history round trip all fine.
- **Per conversation, over 4 runs:** 1 (deny until 12:30), 3 (which Ravi), 6 (weather) and 7 (remove a rule) pass 4 of 4. Conversation 2 gives the right rule 4 of 4, but asks about write in only 2 of 4. Conversation 4 ("unless I'm home") never makes a rule, 0 of 4. Conversation 5 ("project falcon") never says "Sorry, I can't do that yet", 0 of 4. It lists the five resources instead.
- **Numbers:** 1.2 to 1.4 s per call at the median. The worst call was 2.7 s in the new runs and 9.95 s in the logged run. A cold run costs about $0.0050, and $0.0031 with a warm cache. That is the trial's own estimate from token counts, not checked against billing. Haiku put the owner's current time into `from` in 5 of 12 presets.
- **Checked again:** one agent found nothing faked, and its own script passed 216 of 216 checks against the logs. A second agent re-ran that script with the same result. Neither re-ran the paid calls. Only one setting ran: effort low, strict tools on, beta header on. The plan's three prompt changes were not in this trial.
- **Changed in the plan:** a name with spaces now passes the Person check. A `from` equal to now counts as empty. The cache marker goes on the system prompt. Hop sets its own time limits, because the SDK does not retry a timeout. Conversations 4 and 5 went to Ashish, and he settled them on 2026-11-24.

### Eino graph with the real Claude node (flow)

- **Proved:** the whole rule flow works end to end with Haiku 5.5, the three prompt changes, MySQL, the checks, the card, Accept and the answer query. "Unless I'm home" reached a card here.
- **Numbers, first agent:** 51 of 51 paid checks and 50 of 50 fake checks pass. 58 paid calls, about $0.0103. The median call was 1.43 s. A message that ends in a card takes 4 calls and about 5 to 7 s. A saved state grows from 2.3 KB to 13.5 KB.
- **Checked again:** the Opus agent re-ran all 12 scenarios with 39 paid calls, and all passed. A third agent reproduced the fake scenarios. In its one paid run of scenario 3, Haiku asked about write instead of showing a card. So each paid scenario is a single sample.
- **Bugs found:** an old card's Accept got past the plan's claim UPDATE. A process that dies after the claim locked the conversation for good. A deploy that changes the prompt or a tool made every open conversation fail with HTTP 400.
- **Changed in the plan:** the claim checks `card_id`, a failed turn writes the old pause id back, a dead turn is closed after two minutes, one open conversation per owner is a unique key, and a `prompt_hash` closes a conversation after such a deploy.

### Phoenix

- **Proved:** graph nodes, model calls and the tool run arrive in Phoenix 22.0.1 as spans with names, model, tokens, inputs and outputs. A pause and its resume are two traces tied by `session.id`. The program's output is the same with tracing unset, with the collector down, and with a collector that hangs.
- **Numbers:** a 327 MB download, 1.44 GB on disk, about 450 MiB of memory when idle. The glue file is 184 lines. OpenTelemetry v1.46.0 is the last version for Go 1.25, and it adds 9.3 MB to the binary.
- **Surprises:** the image turns sign-in on by default, so spans got 401. The docs' port flag listens on every interface. The address needs the full `/v1/traces` path. A malformed address falls back to `https://localhost:4318`. A hanging collector holds shutdown for the flush limit (5 s in the spike).
- **Not done:** the web page was never opened in a browser. Proof is from Phoenix's API. A real Claude model was not traced, only a fake one.
- **Changed in the plan:** the tracing section of `12-rule-flow.md` was rewritten from these results.

## Problems found in the plan, now fixed in the build files

- `11-data.md`: the rule-grant insert requires `r.status = 'active'`, and the code re-runs the grant check after it.
- `11-data.md`: the owner's approval resets `made_by = 'owner'` and `rule_id = NULL`, so revoking an old rule no longer deletes it.
- `11-data.md`: the answer query reads `UNIX_TIMESTAMP(ends_at)`, not the raw column.
- `11-data.md`: removing a connection revokes rules first, then grants, in one transaction. It can still deadlock against a rule revoke (see "Final SQL on MySQL 8.4"). Both transactions are now tried once more on a deadlock. This has not run in code.
- `11-data.md`: the claim for Accept and Edit adds `waiting_for = 'decision' AND card_id = ?`, and the server reads the pause id from the row.
- `11-data.md`: a failed turn writes the old pause id back, and a dead turn closes after two minutes through `updated_at`.
- `11-data.md`: one open conversation per owner is a unique key on the generated column `open_owner`, and lookups say `WHERE open_owner = ?`.
- `11-data.md`: `CHECK (user_low < user_high)`, a `LEAST`/`GREATEST` pair query, the missing indexes, and a Go check that refuses an end after 2038-01-19.
- `12-rule-flow.md`: the history is a list of SDK-JSON strings, and a pause comes back from Eino as an error.
- `12-rule-flow.md`: a `prompt_hash` per conversation, a `from` equal to now counts as empty, names with spaces pass, and Hop sets its own time limits.
- `12-rule-flow.md`: tracing rewritten from the Phoenix spike, including the risk that other users' names reach Claude through `check_if_connection`.
- `12-rule-flow.md`: the overlap example no longer contradicts the note. It now has two rows, deny read then allow read, after Ashish chose "One record" on 2026-11-24 (P26).
- `10-plan.md`: step 1 lists what really goes, the checks add a `hoptest` reset, the race test and lint, and the `npm test` script changes with the judge files.
- `14-screens-and-endpoints.md`: Sharing and Home lose the "Ask my agent" tile, `POST /requests` is removed (now Ashish's decision, 2026-11-24), and the daemon version is set in all three places.

## Still open

Not tested, or resting on thin evidence:

- None of the corrected SQL or code guards has run in a real handler. The final SQL ran once on MySQL 9.5 in the review, one session at a time. It ran once more on MySQL 8.4, with two races run twice (see "Final SQL on MySQL 8.4").
- The two problems from that 8.4 run are now written into `11-data.md`, but neither has run in code. A rule revoke now deletes grants only when its update changed a row, so a revoke by someone else deletes nothing. Removing a connection can still deadlock against a rule revoke at the same moment, so both transactions are now tried once more. Its claim that `owner_id + status` reads the whole table is also corrected.
- The `VALUES()` warning 1287 in today's `Upsert` shows on 9.5 and 8.4. It is not an error.
- Step 1, deleting the old layer, was never tried on a copy of the code.
- The end-to-end run used a stub receiver. The real daemon, its card path and the pull transport were not run.
- The Claude trial ran one setting only. Conversations 4 and 5 were never retried with a changed prompt or test. Their expected answers are now settled (Ashish, 2026-11-24).
- Each paid flow scenario is one sample per agent, and scenario 3 differed once. The flow harness's `expect()` passes when both sides are empty. Nobody checked which results that affects.
- Phoenix: no real Claude model, no streaming, the web page not opened. Sign-in with a key was not tried, and is not needed: sign-in stays off (Ashish, 2026-11-24). The 30-day retention setting was not tried.
- The model cost of Haiku 5.5 was never checked against billing. One agent assumed Haiku 4.5 prices.
- SQL items 17 to 19 have no tested answer: case-insensitive matching of resource and permission, whether a real Eino pause id fits `VARCHAR(64)`, and `decision_basis` for a rule that approves.
- Production should be checked for strict `sql_mode` and `explicit_defaults_for_timestamp=ON`. The plan does not say so. The 8.4 Docker image had both. Production itself was not checked.
- Frontend `npm test` and the race test outside the repository package are not in CI.
- `today-20` and `today-29` flipped between looks. 5 statements are unverifiable.
- Ashish's answers of 2026-11-24 settle most decisions the build files had taken: repeat asks, removing `remoteQuery` and `POST /requests`, rejecting pending asks, and "read or write" on the card. The rolling 24-hour limit is still my pick.

Questions for Ashish. They were answered on 2026-11-24. The answers are in `impl/16-note-proposals.md`, "Answered by Ashish on 2026-11-24", where each one also has its full options:

1. **Removing a connection: one direction or both?** A. One direction, as decision 28 says. B. Both directions (needs P8).
2. **Do the prompt-injection screens stay?** A. Remove both with the old layer. B. Keep the daemon's screen, called from `dispatch.py`. C. Keep both.
3. **Remove the built-in resource `remoteQuery`?** A. Remove it, as the plan says. B. Keep it for grants only, out of rules.
4. **Card wording for a deny on read.** A. The card says "cannot read or write", and the note's example changes (P12). B. A deny on read does not add a deny on write.
5. **The expected answer for "Give Sara access to project falcon".** A. Listing the resources is right, and the test changes. B. It must say "Sorry, I can't do that yet", and the prompt changes.
6. **"Unless I'm home", then "until 6pm today".** A. A confirming question is fine. B. The time answer must lead straight to a card.
7. **The "Done" sentence after the last rule ends.** A. Add "After that I will ask you again." B. Leave it out.
8. **The name on the card.** A. The full display name, "Sara Khan (sara_k)". B. The name the owner typed, "Sara (sara_k)".
9. **Every ask its own row.** A. One row per ask, as the note says. B. Keep reusing a pending ask, and change the note.
10. **Approval on the dashboard.** A. The sender sends again, as today (P21). B. Build an automatic run of the waiting request.
11. **Phoenix sign-in.** A. Off, with the port on localhost only. B. On, with a key (not tested).
12. **How long Phoenix keeps traces.** A. Forever, the default. B. A number of days.
13. **`POST /api/v1/requests`.** A. Remove it (my pick in the plan). B. Keep it, with the connection and rule checks.
14. **Asks still pending when a connection is removed.** A. Reject them in the same transaction (my pick in the plan). B. Leave them.
15. **The public landing page.** A. Rewrite it in the docs and release step. B. Leave it as it is.

## Where the evidence is

Kept in the repository:

- `impl/trials/sql-checks/`, `impl/trials/flow-spike/`, `impl/trials/phoenix-spike/`: the spikes' code. `impl/trials/eino-trial/` and `impl/trials/claude-node-test/` are the original trials, unchanged.
- `impl/16-note-proposals.md`: P1 to P25 for the notes, each with its exact line before and after, and the questions with Ashish's answers. P23 and P24 were added from his answers. P25 was added on 2026-11-24 for the "Done" sentence.

Temporary, under `/private/tmp/claude-501/-Users-ashish-Desktop-hop-netlayer-ai/9aafee12-8dc2-442c-8052-7eec65b5a12a/scratchpad/wf-test/`:

| Path | What |
|---|---|
| `carry/journal-first-run.jsonl`, `carry/journal-opus-run.jsonl` | Every agent's result: CI lanes, end-to-end run, facts, second looks, spikes |
| `carry/handback-sql.json`, `handback-flow.json`, `handback-phoenix.json`, `handback-verify-claude.json` | The first agents' full spike reports |
| `carry/opus/` | Second looks, spike takeovers, reproductions and `critic.json` |
| `carry/impl-changes.md` | The 114 changes to the build files, each with lines before and after |
| `carry/wrapup/` | The fixer, the review of its edits, the first MySQL 8.4 run and the writer of this file |
| `inline-results.md` | The browser check and the release build steps |
| `sql/`, `eino/`, `claude/`, `flow/`, `phoenix/` | The spikes' code and logs |
| `e2e/`, `e2e-verify/` | The end-to-end run and its re-check |
| `mysql84/` | The first MySQL 8.4 run: `backend-test.log`, `race.log`, `sql/run-84.txt` |
| `mysql84-final/` | The final SQL on MySQL 8.4: `schema.sql`, `statements.sql`, `statements.out`, `open.sql`, and the race program `race/main.go` with `race/run1.log` and `race/run2.log` |
| `verify-*` | The second agents' copies and logs |
