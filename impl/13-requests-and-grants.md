# Build: requests and grants

Written 2026-11-23. This is how `03-grants.md` gets built into the request path that exists today. Where this file and the notes disagree, the notes win.

## The request path today

The six steps below are driven by `hopSendHandler` in `hop-backend/internal/app/mcp/hop_send.go`. Outside that file: the owner's approve and reject are in `internal/app/access/service.go`, the device card is built in `internal/app/daemon/jobs.go`, and what a waiting sender is told later is in `internal/app/mcp/hop_status.go`. `POST /api/v1/requests` (`AccessService.RequestAccess`) also files an access request into the owner's queue, without going through these steps. Version 1 removes it (Ashish, 2026-11-24).

1. The sender is worked out from the credential sent with the call: their `hop_` API key or an OAuth access token. With `DEV_TRUST_HEADER=true` and no credential, the `X-Hop-Sender` username is trusted instead.
2. An LLM reads the message and pulls out who it is for. That name is looked up as a friend nickname, then as a username.
3. An LLM sorts the message into a resource and an action, such as calendar and read.
4. The grant is checked.
5. **With a grant:** the old policy veto runs: a prompt-injection screen that is always on, then the owner's old rules, then the judge, which runs only when `RUNTIME_JUDGE` is `shadow` or `on` and is `off` by default. If nothing blocks the request, it goes to the owner's daemon.
6. **Without a grant:** the request is stored as waiting, and an access request is filed, unless the same person already has one pending for the same resource and action. Then that one is reused and nothing new is filed. The ask is always listed in the dashboard queue. When the owner's receiver is a hop daemon on the pull transport, the waiting request is also sent to that daemon, which shows a card on their device. A daemon that cannot show a card answers reject, and so does the fallback card (osascript or zenity) when nobody answers it.

## The request path in Version 1

Steps 1 and 3 of today's path do not change (steps 1 and 4 below). The rest becomes:

| # | Step | Result |
|---|---|---|
| 1 | Work out the sender | Unchanged |
| 2 | Work out the receiver | The sender's own or a connection's exact username, or the one connection of the sender whose name matches. No nicknames. As built in the Version 1 fix round, a stranger's exact username comes only after the connections, and step 3 refuses it |
| 3 | **Connection check** | Not connected → refused: "You are not connected to this person." Asking for your own resources skips this. Checked once more after step 4, and again when the ask is filed (step 7) |
| 4 | Sort the message into resource and action | Unchanged |
| 5 | **Grant check** | A live grant → the request passes the prompt-injection screen and goes to the daemon. The owner's own request passes with no grant, as today. No rule is looked at |
| 6 | **Rule check,** only when there is no grant and rules are on | The newest rule that covers this moment answers. A deny rule on read also covers a write request, as `03-grants.md` says (Ashish, 2026-11-24). As built, it runs right after the grant check, before anything is stored as waiting. If the rule query fails, the request is recorded as failed (see "What the sender is told") |
| | Allow | A grant is made that runs until the rule ends. The request passes the prompt-injection screen and goes through in the same call, with `decision_basis = rule:<id>`. As built, the grant check runs again after the grant is made. With no grant, because the rule was revoked a moment before or the insert failed, the owner is prompted as in step 7 (my pick) |
| | Deny | The request is refused, with `decision_basis = rule:<id>`. The sender is told "Denied by the owner." The owner's log gets the line with the link |
| 7 | **No rule** | The owner is prompted. As built in step 7b, the request is never sent, whatever the owner's receiver: it stays waiting on the server and never runs. The sender sends again after the owner approves, on the dashboard or on the notification of the owner's pull daemon |

What goes away: the policy veto and the judge at step 5, and everything that held a request for a content review. The code calls this a content deferral: `parkForJudge`, the `kind = 'judge'` access request and `decideJudge`, `ResumeHop`, `QueueJudgeCard`, the two judge-only janitor sweeps, and the rest of the judge's parts listed in step 1 of `10-plan.md`.

### The prompt-injection screen

It stays on (Ashish, 2026-11-24). Step 1 moves it out of `internal/app/policy/`, not deletes it.

- **Today** it is the first part of the veto (`screenInjection` and `injectionPatterns` in `policy/enforce.go`). It runs only when the sender holds a live grant, just before the request goes to the owner's receiver. It checks both the sender's message and the parser's cleaned instruction against six fixed patterns, such as "ignore previous instructions". It uses no model.
- **When it blocks today,** the `hops` row is `denied` with `decision_basis = baseline-injection`, and the sender is told `DENIED by <name>'s policy`, followed by the reason `message contains a prompt-injection attempt (instruction-override pattern)`.
- **In Version 1** it runs in the same place: just before a request goes to the owner's receiver, after the grant check passes (step 5). A request that an allow rule lets through (step 6) passes it too, because it is then a granted request about to be sent (my pick). The `hops` row is written as today.
- **A request the owner approves passes it too.** Since step 7b an approval runs nothing: the sender sends again, and the new request has a grant, so it passes the screen like any granted request. In step 7 a request approved on the device card ran with no screen, because step 7 removed the daemon's own screen (Ashish, 2026-11-25). Step 7b closed that path.
- **What the sender is told in Version 1** is today's reason, without the words "'s policy", because Version 1 has no policy text (my pick).

The rule check itself uses no model. A request still needs the request parser's two model calls (steps 2 and 4), so it is not answered while that model is down.

### Step 2: who a name means

- An exact username always works. As built in the Version 1 fix round, the order is: the sender's own username, an accepted connection's exact username, then the connections by name, then a stranger's exact username, which step 3 refuses. So a stranger who takes a connection's first name as their username never wins over that connection.
- The name is matched against the **sender's connections** by the full display name or one word of it, case ignored.
- Every reply names the person by the username the name resolved to.
- One match → that person. Several → the sender is told which ones match. None → the "unknown recipient" reply that exists today, with its ending reworded. Today it says "not in your friends list or registered users". Version 1 has no friends list, so it says, for example, "not a username or one of your connections". The same text is stored as the request's reason, so it also shows in the sender's log and in `hop_status`.

This replaces the nickname lookup. It is my pick, and it keeps "ask Sara for her free slots" working once Sara is a connection.

### Step 3: a request from someone who is not a connection

- The sender is told "You are not connected to this person."
- The owner gets no prompt.
- The attempt is stored without the receiver on it, so it shows in the sender's log only. A stranger cannot fill someone else's activity log.
- The check runs right after the receiver is known, before the classification call (step 4), as built on 2026-11-24. This file first had it after classification. But decision 27 says a stranger is "refused at once", and a stranger must not reach the owner's log. With classification first, a stranger cost a model call, and a message that fits none of the owner's resources was stored with the owner on it. The note wins.
- The check runs once more after the classification call, so a connection removed during that call does not leave a new ask behind. As built in the Version 1 fix round, filing the ask checks a third time: the insert reads the connection row with a shared lock, and with no connection nothing is filed and the sender is told "You are not connected to this person."

### Step 6: what a rule's answer writes

| | Allow | Deny |
|---|---|---|
| `access_requests` row | none | none |
| `access_grants` row | Made or refreshed: `made_by = rule`, the rule's id, ends when the rule ends | none |
| `hops` row | continues to the daemon, with `decision_basis = rule:<id>` on the request the rule approves (my pick) | `denied`, with `decision_basis = rule:<id>` |

- **A rule-made grant runs until its rule ends** (overview decision 10). In Version 1 it is not cut short by a deny rule that starts later. That is decision 11, which is Version 2.
- The query is in `11-data.md`. It runs only when there is no grant.
- **No `access_requests` row when a rule answers** (my pick, from Ashish's answer to question 9). The `hops` row with `decision_basis = rule:<id>` is already the record: on an allow it is the request the rule approves (my pick), and on a deny it is the refused request. So every request a rule answers has a row that shows it. The grant also names its rule. So `access_requests` gets no `decided_by` and no `rule_id` column.
- **One ask per person, resource and permission** (Ashish, 2026-11-24). When the owner is prompted (step 7 of the request path, below) and an ask is still waiting, a repeat joins it, as today (`fileOrReuseRequest` in `mcp/hop_send.go`). Repeats are not logged as separate rows. Once that ask is approved, the next request goes through on the grant. Once it is rejected, the next request files a new ask, as today. As built, a repeat's request is linked to the ask it joined, so the reject refuses it too, with "Denied by the owner." (my pick, from Ashish's answer to question 9: once the first request is resolved, the others collapse into it). As built in the Version 1 fix round, a repeat that joins an ask the owner answered at that same moment gets that answer at once, in its first reply too.

### Step 7: the owner's prompt

Nothing new is built for the dashboard queue. As built in step 7b, the card on the owner's computer is a notification about the ask: who asks and for what, with no words of the message, and Approve and Deny.

- **Approve** makes a grant for the time the owner picks, one hour if they pick nothing. `made_by = owner`, and `rule_id` is cleared (`11-data.md`). One screen does not do this today: the request card on the Person page starts on 24 hours (`Person.tsx`), so Allow with nothing picked grants 24 hours. That starting choice changes to one hour. The server and the notification already use one hour.
- **Reject** marks the request rejected. New: the waiting request is also marked `denied`, so it shows in the log and the sender hears "Denied by the owner." Before step 3 the server wrote nothing on the waiting request. After a reject on the device card, the daemon closed it as `declined`. After a reject on the dashboard it stayed `pending_approval` for good, and the sender's next request filed a new ask, so the owner was asked again (seen in the local test run). As built, the ask and the requests waiting on it change in one transaction, and those requests get `decision_basis = owner-reject` (my pick). Since step 7b, waiting means only `pending_approval`. A reject on the notification closes the requests the same way, and the daemon posts nothing more.
- After an approval the sender sends again: on the dashboard, as before (Ashish, 2026-11-24), and on the notification too (Ashish, 2026-11-25, step 7b). Nothing runs at the approval.
- As built in the Version 1 fix round, an approve first reads the two people's connection row with a shared lock. When they are no longer connected it changes nothing, makes no grant, and the owner is told "request already decided".

## What the sender is told

The first sentence is exactly the note's wording. A short hint for the agent may follow it. `hop_status` gives the same sentences for a request that waited.

| Situation | First sentence |
|---|---|
| Not a connection | "You are not connected to this person." |
| A deny rule answered | "Denied by the owner." |
| The owner rejected the prompt | "Denied by the owner." |
| Remove connection rejected the ask it waited on | "You are not connected to this person." (my pick) |
| Waiting for the owner | "Access request not approved yet." |
| The prompt-injection screen blocked it | Today's reason, without "'s policy" (my pick, see above). The note has no sentence for this |
| The rule check failed for a technical reason, such as a database error | `hop error: something went wrong on hop's side. Try again in a moment.`, with no error text and no word about rules. A failed grant check after an allow rule's grant gives the same reply. The error goes to the server log. The note has no sentence for this. The first pick was `hop error: grant check failed`. As built in the last fix round, it is the sentence of the other failures on hop's side too (next row) |
| Any other failure on hop's side, such as a database error in a lookup or in filing the ask (last fix round) | `hop error: something went wrong on hop's side. Try again in a moment.` The request is stored `failed` with that sentence, and the error goes to the server log only |
| A queued request whose access ended before the pull daemon took it (last fix round) | "The access ended before this request was picked up. Send it again.", as a refusal, with nothing in front |
| The request parser's model could not read the message (fix round) | `hop error: the request could not be read right now. Try again in a moment.` The error goes to the server log |
| Over 300 requests in 24 hours (fix round) | "You have sent too many requests in the last 24 hours. Try again later." Nothing is stored |
| Allowed, but the receiver could not be reached or did not answer (fix round) | "`<username>`'s receiver could not be reached or did not answer." The error goes to the server log |
| Allowed | The result, as today |

No rule text is ever sent, and the two kinds of "Denied by the owner" look the same to the sender.

## What the owner sees

| Place | Version 1 |
|---|---|
| "Who can reach you right now" | Live grants only, each labelled "approved" or "by your rule" with a link to the rule |
| The activity log, a rule refused | "Sara tried to read your calendar but was denied by your rule", where "rule" links to the rule's page. The time is the log row's own time and is not part of the sentence |
| The activity log, the owner rejected | "You denied Sara's request to read your calendar" |
| The rules list | Every rule in the card's wording, with Revoke |

## Revoking

| Action | What happens |
|---|---|
| Revoke one grant | As today. The person's next request asks again |
| Revoke all of one person's grants | As today, the one button on their page |
| Revoke a rule | It stops answering and stays as history. The grants it made are revoked with it. An older rule may answer again |
| Remove a connection | Both directions are cleared (Ashish, 2026-11-24). The grants each of the two holds on the other's resources are revoked, and each one's rules about the other are revoked (overview decision 28, with proposal P8). Asks still waiting between the two are rejected, in both directions (Ashish, 2026-11-24). As built, the requests waiting on those asks are marked `denied`, with `decision_basis = connection-removed` (my pick) |

After a rule is revoked, Hop says what it will answer from now on, the same way it does after Accept.

## Rules switched off

One setting, `RULES_ENABLED`, on by default.

- **Off:** step 6 is skipped, so every request without a grant prompts the owner. The rule endpoints answer "rules are off", and the Rules page says so.
- This is the test that rules and grants really are separate. Step 1 of the build makes Hop work exactly this way before any rule code exists.

## Tests

- **One table test for the examples in `03-grants.md`.** Each row of that table becomes a case: the rules and grants that exist, the request, and the expected result. It runs against the test database.
- **Not connected:** refused, no prompt, nothing in the owner's log.
- **Rules off:** every case without a live grant ends in a prompt, and the two cases with a live grant still go through on the grant.
- **Revoke:** a rule's grants go with it, and removing a connection clears grants, rules and waiting asks in both directions.
- **Repeat ask:** a second request while an ask waits joins it, and the owner's queue shows one line.
- **Prompt-injection screen:** a granted request with a blocked pattern is refused and not sent.
