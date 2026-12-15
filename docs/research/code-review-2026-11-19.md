# Code review findings for Version 1 policy creation

Reference for whoever builds Version 1. It is not part of the spec.

A multi-agent review ran on 2026-11-19 against `01-policy-addition.md` and `02-onboarding.md`, before the Version 1 decisions in `00-overview.md` were made. The right-hand column below is written against those decisions. Rows 1 and 2 and the list of reversed decisions were updated on 2026-11-20 and 2026-11-21, for "the newest rule wins" and for the request flow in `03-grants.md`, where only a grant lets a request through.

**How far it got.** 40 findings. 17 were checked by two independent reviewers each: one re-read the code, one checked the finding was fair to the notes. None was refuted. 2 held as written and 15 held with corrections; the corrected versions are what is listed here. The other 23 were never checked, because the run hit a usage limit. A final "what did we miss" pass did not run.

The full record, with file and line evidence for every item, was in `zz-review-findings.json`. That file was moved to Trash in the 2026-11-23 cleanup.

## What the build must handle

| # | Today | What Version 1 needs |
|---|---|---|
| 1 | An allow rule does nothing. Access comes only from the grants table (an approved request, a group grant, the sign-up seed). The policy layer can only block, and it is looked at only after a grant is found (`hop-backend/internal/app/mcp/hop_send.go:142-205`). | The grant check stays first, as today. The rule check moves to the other branch: when no grant is found, the newest rule that covers the moment approves (which makes a grant) or rejects, and only with no rule is the owner notified. Today's block after a grant is found goes away: a deny rule revokes the grants it covers when it is saved. |
| 2 | A rule's only time field is hours that repeat every day. Rules have no date and no expiry, so "until 6pm" is stored as 00:00 to 18:00 every day (`hop-backend/internal/app/policy/compiler/types.go:112-122`). | `from` and `until` on the rule, and the order the rules were said in, used where a grant request is answered. Rules are no longer enforced on each request. The daemon's rule check is removed (decided 2026-11-21): the daemon accepts authenticated requests and runs them. What the Cedar engine still does is open. |
| 3 | Every stored rule is enforced as a block, and readers ignore keys they do not know. The notes' preset stored as it is would be ignored by the server and enforced as a deny by the daemon. | Do not write an allow into `policy_rules.compiled` until every reader understands `access`. Guard the one writer, not the many readers. |
| 4 | The safety checks treat "broader than written" as the safe side. A broader sender passes with a warning, and a broken rule (corrupt data, a group that cannot be resolved) is made to apply. | For an allow both flip: reject broader, and a broken allow must not apply. |
| 5 | Faking an allow as "grant plus a deny for the other hours" leaves no access once there are two. The grants table also holds one row per person, resource and permission, so a second allow overwrites the first. | Each allow is its own rule. Allows add up. An allow is never rewritten as a deny. |
| 6 | Confirm recompiles the sentence and compares the result (`AddRule` in `hop-backend/internal/app/policy/service.go`). Without the grammar that is 4 to 8 model calls per Confirm. A mismatch returns HTTP 500. With a follow-up it cannot work, because the answer is not in the sentence. | The server keeps a draft. Confirm names the draft and saves it with no model call. |
| 7 | There is nowhere to send a follow-up answer. Compile takes one sentence, and no draft or conversation exists on the server or in the browser. | The create call returns a question, a rule, or "can't". The answer is a second call on the same draft. |
| 8 | Nothing asks. The signals exist (person not resolved, no resource, unparseable time, samples disagree), but each one ends in "refused, please rephrase". | Code turns each signal into a question. The model words the question; it does not decide whether to ask. |
| 9 | A dropped condition is not caught. 7 of 8 test sentences with a dropped condition passed every non-LLM check, and "unless" is caught only when no punctuation touches it. | A leftover-words check the LLM cannot skip, written for allow as well as deny. The current checks assume deny and should not be reused as they are. |
| 10 | Names are not tied to the owner's words. "Sara" resolved to `sara_k`, or to `zed`, passes every non-LLM check, and the LLM is shown every username on the server. | The LLM returns the name as typed. Code matches it to exactly one user. No match becomes a question. |
| 11 | One sentence gives at most one rule, end to end. | A draft holds one or more rules, and one Confirm saves all or none. |
| 12 | The card favours the typed sentence: it is the largest text, the fixed-wording reading is small and grey, "Became a hard rule" shows before Confirm, and the rules list and the denial message quote the typed sentence. | The combiner sentence is the main line on the card and in the list. The denial shows no rule text. |
| 13 | The owner's timezone is never set. It defaults to UTC and the dashboard never sends it, so a rule for 21:00 to 06:00 written in India applies 02:30 to 11:30 local. | Version 1 sidesteps this: exact UTC moments, and the app sends the owner's current time. The card must print the date as well as the time. |
| 14 | Most sentences will not fit. Of 34 test sentences written by a reviewer, at most 9 fit the preset as first drawn, and 12 need a group or "everyone". | Expect many conversations to end in a question or in "I can't make that rule yet". That reply has to exist. |
| 15 | Only the signed-in dashboard can create or confirm rules, which is what Version 1 wants. | If Confirm ever moves to the approval card on the owner's machine: the owner's own coding agent can read the credential that card uses, so the card would need a secret of its own. |

Seen directly in the code by two readers, but not put through the two-reviewer check:

- Resource and permission descriptions are not stored anywhere. The "What it allows" column in `02-onboarding.md` has no database column, and the catalog given to the LLM carries names only (`hop-backend/internal/app/types/catalog.go:8-19`).

## A correction to an earlier claim

The "4 rules from 560 sentences" benchmark result is not an LLM result. In the saved file (`benchmark/ragent-original/results/results.jsonl`), 545 of 560 rows are API credit errors that were scored as correct refusals, and the remaining rows are exactly what the grammar handles alone. No LLM-only run is recorded anywhere. The scorer cannot tell a refusal from an outage: a compiler that refuses everything passes.

Before trusting any LLM-only number, make the scorer fail on API errors.

## Bugs in today's code, noticed along the way

- A failed confirm returns HTTP 500 where `docs/contract.md` says 400.
- The "reject this proposal" call can never fire from the dashboard, so the `policy_feedback` table collects nothing.
- The owner's timezone is never set (row 13), so today's time-of-day rules apply at the wrong local hours for any owner outside UTC.

## Earlier decisions that Version 1 reverses

- "The policy layer never grants, it only blocks" (`latest_plan.md:152-153`, `docs/policy.md`). Version 1 allow rules approve grant requests for the owner, and deny rules can revoke a grant.
- "Deny always wins, at every level. No stored priorities" (`docs/groups.md:29`, and the Cedar engine, where any forbid beats any permit). In Version 1 the newest rule wins among rules about the same person, resource and action.

One earlier decision stands: the policy service has no database, and only Hop Main stores rules (`docs/policy-intelligence-service.md`). Decided 2026-11-21: the notes' "attacher" runs in Hop Main.

## Still open for the build

- Where the draft of a rule lives during the conversation. The confirmed rules live in Hop Main. Hop Main is the natural place for the draft too, since the policy service keeps no state.
- What the Cedar engine does once rules only answer grant requests (row 2).

## Not checked

These 23 findings never reached the reviewers. Treat them as leads, not facts.

- Smallest follow-up that works: an incomplete form, not a conversation
- Decision: what creation does with a condition the system cannot check
- A format change lands on about a dozen readers, not three write-side packages
- Decision: may Hop Main read the rule format?
- Removing Lane A breaks all three group carve-out paths
- Smallest path to a working Version 1: five changes, no new packages or schema
- Decision: where the red line sits for the unmeasured confirm step
- Neither asking nor guessing can fail an eval run today
- The follow-up question's comparator is the "Reword it" loop, and no arm isolates it
- Every existing compile number is in-sample, model-labelled and templated
- What the 1,316 gold rows can and cannot score under Version 1
- Script the simulated owner's answers per slot
- Prior art: review field by field beside the owner's words, with fixes in place
- Prior art: mechanical checks between model and reviewer, explicit default (AutoCedar, AgentCore)
- Prior art: answer/ask/abstain for English-to-access-rules is not measured as one decision
- Most of Version 1 already exists in code under other names
- "Ever" as 00:00 to 24:00 is not a valid window; null already means always
- No turn limit, expiry, cancel or draft identity is stated
- `grammar.go` cannot be deleted in one step; with Lane A off, bare inserts fall to a keyword heuristic
- Prior art: Almond/ThingTalk is the nearest published neighbour
- Keep: closed preset, code-rendered sentence, owner's yes
- Keep: asking instead of refusing
- Resource and permission descriptions are not stored anywhere (listed above, seen directly)
