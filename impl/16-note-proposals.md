# Proposed changes to the five design notes

Written 2026-11-24 after the local test run (`15-local-test-results.md`). All proposals of this first round, P1 to P28, are applied to the notes. Round 2, P29 to P75, was written on 2026-12-14 after a check of the notes against the code. It is at the end of this file and is not applied. P5 and P17 were applied on 2026-11-25, after Ashish said yes to both on cards that day. The others were applied on his answers of 2026-11-24.

Each proposal gives the file and line, the exact line before, the exact line after, and why. The line numbers are from 2026-11-24. Re-read the note before you apply a proposal.

Each proposal also has a "Status:" line. All were applied on 2026-11-24, except two: P5 and P17, applied on 2026-11-25. P8, P9, P12, P13, P14, P21, P23 and P24 were applied from his answers to the 15 questions ("Answered by Ashish on 2026-11-24"). They were applied on his word: he was told that P8 and P9 are in `00-overview.md`, was asked "Should I apply the 8 note changes that your answers already decided (yes, apply them / show me first)?", and answered "Yes, apply them". P1, P2, P3, P4, P6, P7, P10, P11, P15, P16, P19, P20 and P22 were applied after he said yes on their cards, one card per proposal, with P4 and P15 on one card (the second round). P18 was applied in a shorter form he chose. P25 is new and applied. P26 and P27 are new and applied: he chose "One record" for a block on read (the third round). P28 is new and applied: the note's lookup now finds a block on read for a write request, and he said "Yes, update it (Recommended)" on a card (the third round). P5 and P17 were not asked. P5 waits for the daemon step (step 7 of `10-plan.md`). P17 was dropped: the note stays, and step 7 changes the daemon to fit it. `00-overview.md` is never changed without his yes.

The finding ids point to the run's result files. "journal" is `carry/journal-first-run.jsonl`, and "opus/..." is in `carry/opus/`. Both are in the temporary scratch folder listed at the end of `15-local-test-results.md`.

## 00-overview.md

### P1. Decision 1, line 33 (FC-28, FC-19)

Before:

```text
1. Only a grant lets a request through. A request first looks for a live grant, and when one exists nothing else is looked at.
```

After:

```text
1. Only a grant lets a request through. A request from a connection first looks for a live grant, and when one exists no rule is looked at. A prompt-injection screen still checks the message before it is sent. The owner's own request needs no grant.
```

Why: the connection check comes before the grant check (decision 27, `03-grants.md` line 16). Today an owner reaches their own resources with no grant row (`CheckAccessBasis` returns `owner`), and no note says so. Read to the letter, decisions 1 and 27 would refuse the owner. Ashish's answer 2 keeps the server's prompt-injection screen, which runs after the grant check, so "nothing else is looked at" is no longer exact.

Status: applied on 2026-11-24. He first asked for an explanation, then chose all three additions.

### P2. Decision 2, line 34 (today-03, opus/second-look--3.json, wording only)

Before:

```text
2. With no grant, a grant is requested. A rule that covers the moment answers for the owner. With no rule, the owner gets a prompt, as in classic Hop: approving makes a grant, and rejecting refuses the request and logs it. Neither creates a rule.
```

After:

```text
2. With no grant, a grant is requested. A rule that covers the moment answers for the owner. With no rule, the owner gets a prompt, as in classic Hop: approving makes a grant, and rejecting refuses the request and logs it. Neither creates a rule. Logging a rejection is new: today a rejection on the dashboard leaves the waiting request as it was.
```

Why: "as in classic Hop" covers the approve half. Today a dashboard rejection only marks the ask, and the sender keeps hearing "not approved yet" (seen in the end-to-end run).

Status: applied on 2026-11-24. The recommendation on the card was to keep the note. He chose to add the sentence.

### P3. Decision 4, line 39 (FC-26)

Before:

```text
4. A rule names one person and uses a one-off time span. "Never" and "always" are a rule with no time span.
```

After:

```text
4. A rule names one person and uses a one-off time span. "Never" and "always" are a rule with no end: the preset says `forever`, and the stored row has an empty end time.
```

Why: read alone, decision 4 says a rule with no time means never or always. `01-policy-addition.md` line 44 says the opposite for the preset: an empty `Until` fails. The trial showed this mix-up was real.

Status: applied on 2026-11-24, he said yes on a card.

### P4. Decision 23, line 76 (today-27, opus/second-look--9.json, FC-18)

Before:

```text
23. Rules are created, saved and checked in Hop Main. Creating a rule needs the LLM. Answering a grant request does not, so requests are still answered when the LLM is down. The policy service is not used for rules.
```

After:

```text
23. Rules are created, saved and checked in Hop Main. Creating a rule needs the LLM. Answering a grant request with a rule adds no LLM call. Every request is still read first by the request parser, which uses the LLM, so requests fail while the LLM is down. The policy service is not used for rules.
```

Why: `hop_send.go` calls the parser twice (recipient, then resource and action) before any grant or rule is looked at, and a parser error ends the request.

Status: applied on 2026-11-24. P4 and P15 were asked as one card (the same sentence in two notes), and he said yes to both.

### P5. Decision 24, line 77 (today-16, first look, wording)

Before:

```text
24. The daemon does not check rules any more. It accepts authenticated requests and runs them.
```

After:

```text
24. The daemon does not check rules any more. It accepts authenticated requests and runs them, and it still shows the owner's approval card.
```

Why: the daemon also shows the approval card and posts the answer, which Version 1 keeps. Whether its own prompt-injection screen stays is decided later, in the daemon step (step 7 of `10-plan.md`).

Status: applied on 2026-11-25, in step 7. It was not asked on 2026-11-24, because his scope ruling put daemon questions in step 7. On 2026-11-25 he said "Yes, add it (Recommended)" on a card. He also chose to remove the daemon's own prompt-injection screen.

### P6. Decision 25, line 78 (today-12, first look, wording)

Before:

```text
25. Revoking uses what exists today. A person's page lists their grants with Revoke, and may have one button that revokes all. Rules have Revoke in the rules list.
```

After:

```text
25. Revoking uses what exists today. A person's page lists their grants with Revoke, and one button there revokes all of them. Rules have Revoke in the rules list.
```

Why: the button exists today ("Revoke everything" on the Person page). `03-grants.md` line 76 already says it this way.

Status: applied on 2026-11-24, he said yes on a card.

### P7. Decision 26, line 82 (FC-27)

Before:

```text
26. Creating a rule is a normal conversation. The LLM sends the rule to the combiner only when every part fits. After a reject it asks what to change, and an answer may change any part of the rule. The card is the check.
```

After:

```text
26. Creating a rule is a normal conversation. The LLM sends the rule to the combiner only when every part fits. After an Edit it asks what to change, and an answer may change any part of the rule. The card is the check.
```

Why: the card has Accept and Edit, no reject (`01-policy-addition.md` line 73). "Reject" is the word for the owner's answer to an access prompt.

Status: applied on 2026-11-24, he said yes on a card.

### P8. Decision 28, line 87 (RG-34, FC-11, opus/second-look--25.json)

Before:

```text
28. Removing a connection revokes that person's grants and the rules about them.
```

After:

```text
28. Removing a connection revokes the grants each of the two holds on the other, and each one's rules about the other. Asks still waiting between the two are rejected, in both directions.
```

Why: Ashish chose both directions (answer 1), and rejecting the waiting asks in both directions (answer 14). The build files now do both.

Status: follows from answers 1 and 14, applied on 2026-11-24.

### P9. Scope table, line 24 (today-19, opus/second-look--5.json, D15, FC-25)

Before:

```text
| The built-in resources and their permissions (`02-onboarding.md`) | Custom resources |
```

After:

```text
| The five built-in resources in `02-onboarding.md` and their permissions. Today's sixth built-in, `remoteQuery`, is removed | Custom resources |
```

Why: the code seeds six built-in resources. `remoteQuery` is in neither column today. Ashish chose to remove it (answer 3).

Status: follows from answer 3, applied on 2026-11-24.

## 01-policy-addition.md

### P10. Words used here, line 16 (today-28, first look, wording)

Before:

```text
- **Connection:** a person the owner is connected to. It works like social media: you search a username and ask to connect, and once they accept you are connections. They are not called friends, because "friends" becomes a group in Version 2.
```

After:

```text
- **Connection:** a person the owner is connected to. It works like social media: you search a username and ask to connect, and once they accept you are connections. They are not called friends, because "friends" is a built-in group in today's code. It is removed in Version 1 and comes back with groups in Version 2.
```

Why: every user has a built-in group named friends today, with a toggle on the People page.

Status: applied on 2026-11-24, he said yes on a card.

### P11. The checks table, line 94 (flow lane, Claude lane)

Before:

```text
| Time | A real moment that is not in the past, or `forever` | | Missing, unclear, a wrong date, or already past |
```

After:

```text
| Time | A real moment that is not in the past, or `forever`. A `From` equal to the moment the owner typed counts as empty | | Missing, unclear, a wrong date, or already past |
```

Why: Haiku wrote the owner's current time into `From` in 5 of 12 presets. That moment is past when the owner clicks Accept, so the second time check would refuse an ordinary "for an hour" rule (handback-flow.json plan_changes 6, spike-claude.json plan_changes 3).

Status: applied on 2026-11-24, he said yes on a card.

### P12. An example, line 138 (FC-03, opus/second-look--17.json)

Before:

```text
- **Card:** "Sara cannot read your calendar until 6pm today", with Accept and Edit.
```

After:

```text
- **Card:** "Sara Khan (sara_k) cannot read or write your calendar until 6pm today", with Accept and Edit.
```

Why: line 110 says blocking read always blocks write too, and the calendar has write. So the card for this rule always says "read or write" (answer 4). The card names the connection by full display name and username (answer 8). This is the only card example in the notes, so answer 8 needs no other proposal. The username `sara_k` is the one the notes already use (line 120).

Status: follows from answers 4 and 8, applied on 2026-11-24.

### P13. After Accept, line 159 (FC-04, opus/second-look--18.json)

Before:

```text
Hop replies "Done" and says what it will answer from now on: "Done. Until 11:00 I will approve Ashish's calendar requests for you. From 11:00 to 13:00 I will refuse them." It says the same after a rule is revoked, because an older rule may answer again.
```

After:

```text
Hop replies "Done" and says what it will answer from now on: "Done. Until 11:00 I will approve Ashish's calendar read requests for you and refuse his write requests. From 11:00 to 13:00 I will refuse them all." It says the same after a rule is revoked, because an older rule may answer again.
```

Why: with the extra deny on write (line 110), write is refused for all three hours, so "approve Ashish's calendar requests" is true only for read. As answer 7 says, the reply adds no "After that I will ask you again."

Status: follows from answer 4, applied on 2026-11-24.

### P14. How rules are stored, lines 169 to 172 and line 174 (FC-04)

Before:

```text
| id | owner | sender | resource | permission | access | starts_at | ends_at | status |
|---|---|---|---|---|---|---|---|---|
| 1 | you | ashish | calendar | read | deny | 2026-11-20 04:30 | 2026-11-20 07:30 | active |
| 2 | you | ashish | calendar | read | allow | 2026-11-20 04:30 | 2026-11-20 05:30 | active |
```

```text
- Times are UTC. For an owner in India, row 1 is 10:00 to 13:00 and row 2 is 10:00 to 11:00.
```

After:

```text
| id | owner | sender | resource | permission | access | starts_at | ends_at | status |
|---|---|---|---|---|---|---|---|---|
| 1 | you | ashish | calendar | read | deny | 2026-11-20 04:30 | 2026-11-20 07:30 | active |
| 2 | you | ashish | calendar | write | deny | 2026-11-20 04:30 | 2026-11-20 07:30 | active |
| 3 | you | ashish | calendar | read | allow | 2026-11-20 04:30 | 2026-11-20 05:30 | active |
```

```text
- Times are UTC. For an owner in India, rows 1 and 2 are 10:00 to 13:00 and row 3 is 10:00 to 11:00.
```

Why: blocking read blocks write (line 110), so the deny is saved as two rows. The answer query matches the permission exactly. With only the two rows shown, a write request between 10:00 and 13:00 matches no rule and goes to the owner. Line 174 then names the new rows.

Status: follows from answer 4, applied on 2026-11-24. Its three-row example was changed again by P26 the same day.

### P15. The three parts, line 203 (today-27, FC-18)

Before:

```text
All three run inside Hop Main, as one flow. The tools, the checks and the save all read or write Hop's database, so no separate service sits in between, and the policy service is not used for rules. Answering a grant request needs no LLM, so requests are still answered when the LLM is down.
```

After:

```text
All three run inside Hop Main, as one flow. The tools, the checks and the save all read or write Hop's database, so no separate service sits in between, and the policy service is not used for rules. Answering a grant request with a rule needs no LLM. The request parser that reads every request before it still does.
```

Why: same as P4.

Status: applied on 2026-11-24. P4 and P15 were asked as one card (the same sentence in two notes), and he said yes to both.

### P16. Tools table, lines 212 to 214 (FC-20, FC-07)

Before:

```text
| `get_user_resource` | All resources of the owner |
| `get_resource_permissions` | The permissions of one resource, each with a short description. The first draft called this `get_resource_access` |
| `valid_preset` | Whether a preset passes the checks, and if not, why |
```

After:

```text
| `get_user_resource` | The owner's resources from the table in `02-onboarding.md`. Not custom kinds |
| `get_resource_permissions` | The permissions of one resource, each with a short description. The first draft called this `get_resource_access` |
| `valid_preset` | Whether a preset passes the checks, and if not, why |
| `submit_preset` | Hands a preset that passed `valid_preset` to the combiner. It carries the preset only, never the card's sentence |
```

Why: Version 1 rules cover the built-in resources only (`00-overview.md` line 24), but "all resources of the owner" includes custom kinds. And the build gives Claude a fifth tool for the hand-off, which this table does not list.

Status: applied on 2026-11-24, he said yes on a card.

### P25. After Accept, line 159, the "Done" sentence (pronoun)

Before:

```text
Hop replies "Done" and says what it will answer from now on: "Done. Until 11:00 I will approve Ashish's calendar read requests for you and refuse his write requests. From 11:00 to 13:00 I will refuse them all." It says the same after a rule is revoked, because an older rule may answer again.
```

After:

```text
Hop replies "Done" and says what it will answer from now on: "Done. Until 11:00 I will approve Ashish's calendar read requests for you and refuse Ashish's write requests. From 11:00 to 13:00 I will refuse them all." It says the same after a rule is revoked, because an older rule may answer again.
```

Why: code writes this sentence from the rule rows. Code cannot know if a person is "he" or "she", so the sentence repeats the name.

Status: applied on 2026-11-24. He chose "Repeat the name" on a card. The other options were a reworded sentence, or keeping "his".

### P26. How rules are stored, the example rows

Before:

```text
| 1 | you | ashish | calendar | read | deny | 2026-11-20 04:30 | 2026-11-20 07:30 | active |
| 2 | you | ashish | calendar | write | deny | 2026-11-20 04:30 | 2026-11-20 07:30 | active |
| 3 | you | ashish | calendar | read | allow | 2026-11-20 04:30 | 2026-11-20 05:30 | active |

- Times are UTC. For an owner in India, rows 1 and 2 are 10:00 to 13:00 and row 3 is 10:00 to 11:00.
```

After:

```text
| 1 | you | ashish | calendar | read | deny | 2026-11-20 04:30 | 2026-11-20 07:30 | active |
| 2 | you | ashish | calendar | read | allow | 2026-11-20 04:30 | 2026-11-20 05:30 | active |

- Times are UTC. For an owner in India, row 1 is 10:00 to 13:00 and row 2 is 10:00 to 11:00.
- Row 1 blocks read, and blocking read blocks write. So row 1 also answers write requests, and there is no second row for write. For a write request, row 1 and any rule about write are compared, and the newest wins as always.
```

Why: Ashish chose to store a block on read as one record. The deny on read also answers write requests, so the second row (deny write) that P14 added goes. The example now shows two rows, and one line says how row 1 answers a write request.

Status: applied on 2026-11-24. Ashish chose "One record" after the two ways were explained to him and the new note text was shown to him.

### P28. How rules are stored, the lookup

Before:

```text
WHERE owner = ? AND sender = ? AND resource = ? AND permission = ?
```

After:

```text
WHERE owner = ? AND sender = ? AND resource = ?
  AND (permission = ? OR (? = 'write' AND permission = 'read' AND access = 'deny'))
```

Why: the note's own lookup still matched the permission exactly, so a write request would not find a block on read. That went against the lines above it, which say a block on read also answers write requests.

Status: applied on 2026-11-24. Ashish said "Yes, update it (Recommended)" on a card. Its condition is the one that gave all 24 expected answers on local MySQL. The test ran the plan's query, which has the same condition with the plan's column names.

## 02-onboarding.md

### P17. Calendar write and reminder write, lines 8 and 12 (today-21, opus/second-look--7.json)

Before:

```text
| `calendar` | `write` | Create, change, or cancel events on the owner's calendar |
```

```text
| `reminder` | `write` | Add, change, or remove reminders for the owner |
```

After:

```text
| `calendar` | `write` | Create or change events on the owner's calendar. Deleting or cancelling an event is refused |
```

```text
| `reminder` | `write` | Add reminders for the owner, or add to existing ones. Existing reminders are never removed |
```

Why: the daemon never deletes an event (`handlers/calendar.py`), and its write prompt for files keeps existing entries (`handlers/files.py`). These descriptions go to the LLM, so an owner who reads "cancel" or "remove" on the card would expect more than the daemon does.

Status: applied on 2026-11-25, in step 7. It was dropped on 2026-11-24, because the daemon was to be changed to fit the note. On 2026-11-25 Ashish was asked on a card whether the daemon may delete, and chose "No deleting in Version 1 (Recommended)". The card showed the two After lines above, word for word. So the note changed, and the daemon keeps refusing to delete. The same two lines are in `hop-backend/internal/app/rules/definitions.go`, which gives them to the rule model.

### P18. Onboarding, line 17 (today-23, opus/second-look--8.json)

Before:

```text
Now when onboarding the agent of the person tells if he has access to these resources and also the permissions on them. And on frontend we show a red or green dot corresponding to it if the resource it has. Assume the onboarding will give you all these details.
```

After:

```text
Later, onboarding should have the person's agent tell Hop which of these resources it serves and with which permissions, and the frontend will show a red or green dot for each resource. None of this is built today: every user gets all the built-in resources, the daemon keeps its choice of resources on the device, and there is no red or green dot. So Version 1 assumes every owner has all of these resources.
```

Why: "Now when onboarding..." reads as if it exists. It does not, so the build cannot rely on onboarding data.

Status: applied on 2026-11-24 in a shorter form that he chose from three options. His paragraph stays word for word, and this is added at its end: "This part is not built yet and comes with the client side. Until then, Version 1 treats every owner as having all of these resources, and shows no dot." The rewrite shown above under "After:" was not used.

## 03-grants.md

### P19. Line 16, the owner's own request (FC-19)

Before:

```text
Only a connection can ask. A request from someone who is not the owner's connection is refused at once with "You are not connected to this person", and the owner gets no prompt.
```

After:

```text
Only a connection can ask. A request from someone who is not the owner's connection is refused at once with "You are not connected to this person", and the owner gets no prompt. A request for your own resources needs no connection and no grant.
```

Why: same as P1.

Status: applied on 2026-11-24, he said yes on a card.

### P20. Line 22, the log sentence (FC-22)

Before:

```text
     - Deny: the request is refused, and a line goes into the owner's activity log: "Sara tried to read your calendar at 14:02 but was denied by your rule." The word "rule" links to the rule's details: when it was created and what it says (`04-design.md`).
```

After:

```text
     - Deny: the request is refused, and a line goes into the owner's activity log: "Sara tried to read your calendar but was denied by your rule." The log line shows its own time. The word "rule" links to the rule's details: when it was created and what it says (`04-design.md`).
```

Why: `00-overview.md` line 70 and `04-design.md` line 5 give the sentence without the time. The build follows them and shows the time as the log row's time. The other way round also works: add the time to 00 and 04.

Status: applied on 2026-11-24. He chose "No time in the sentence", so `00-overview.md` and `04-design.md` stay as they are.

### P21. Lines 23 and 24, approve on the prompt (today-02, FC-21)

Before:

```text
   - **No rule covers it, or rules are off** → the owner gets an approval prompt, and the request waits.
     - Approve: a grant is made, and the request goes through.
```

After:

```text
   - **No rule covers it, or rules are off** → the owner gets an approval prompt.
     - Approve: a grant is made. If the owner approved on the device card, the waiting request runs. If they approved on the dashboard, the person sends the request again and it goes through on the grant.
```

Why: a dashboard approval touches no waiting request today. The sender is told to send again. Read to the letter, the note asks for an automatic run after a dashboard approval, which is new work. Ashish chose that the sender sends again, as today (answer 10).

Status: follows from answer 10, applied on 2026-11-24.

### P22. Lines 34 and 35, how a grant is made (today-06, today-05, opus/second-look--4.json)

Before:

```text
| How it starts | Someone asks, no rule covers it, and the owner clicks Approve on the prompt. | Someone asks, and an allow rule answers for the owner. |
| How long it lasts | The time the owner picks. One hour if they pick nothing, as today. | Until the rule ends. No end if the rule has none. |
```

After:

```text
| How it starts | Someone asks, no rule covers it, and the owner allows it on the prompt (Allow or a time on the dashboard, Approve on the device card). | Someone asks, and an allow rule answers for the owner. |
| How long it lasts | The time the owner picks. One hour if they pick nothing. The server and the device card do this today. The Person page starts on 24 hours today, and that changes to one hour. | Until the rule ends. No end if the rule has none. |
```

Why: the request card on the Person page starts with 24 hours selected (`Person.tsx` line 95), so "as today" is not true there. The button is called Allow on the dashboard.

Status: applied on 2026-11-24. He chose one hour everywhere, so the Person page's time choice changes from 24 hours to one hour in the build.

### P23. Line 40, one ask per person (answer 9)

Before:

```text
- A grant is one row per person, resource and action, as today. Each grant records how it was made. Every ask is kept as its own row, marked approved or rejected.
```

After:

```text
- A grant is one row per person, resource and action, as today. Each grant records how it was made. Each ask is kept as a row, marked approved or rejected. While an ask waits, a repeat from the same person for the same resource and action joins it, and is not kept as its own row.
```

Why: Ashish chose one ask per person, resource and permission (answer 9): "if the resource, user, and the permission requested are the same, let us just have only one". Today's code already joins a repeat to the waiting ask (`fileOrReuseRequest` in `mcp/hop_send.go`). When a rule answers, the build writes no ask row at all. That is my pick from his answer, so it is not in this line.

Status: follows from answer 9, applied on 2026-11-24.

### P24. Line 18, the prompt-injection screen (answer 2)

Before:

```text
1. **The person holds a live grant** → the request goes through. Rules are not looked at.
```

After:

```text
1. **The person holds a live grant** → the request goes through. Rules are not looked at. A prompt-injection screen still checks the message first, and refuses a clear attempt.
```

Why: Ashish kept the server's prompt-injection screen (answer 2). It runs after the grant check and can refuse a granted request, so "goes through" needs this one sentence. Decision 1 in `00-overview.md` gets the same sentence through P1.

Status: follows from answer 2, applied on 2026-11-24.

### P27. "Covers this moment"

Before:

```text
"Covers this moment" means the same person, resource and action, with the current time inside the rule's time span.
```

After:

```text
"Covers this moment" means the same person, resource and action, with the current time inside the rule's time span. A deny rule on read also covers a write request, because blocking read blocks write.
```

Why: a block on read is now one record (P26). With "the same action" alone, a write request would match no rule and go to the owner. This sentence lets the deny on read answer it, and the answer query in `11-data.md` does the same.

Status: applied on 2026-11-24. Ashish chose "One record" after the two ways were explained to him and the new note text was shown to him.

## Notes that disagree with each other

| Where | What disagrees | Proposal |
|---|---|---|
| `01-policy-addition.md` line 110 and line 138 | Blocking read blocks write, but the example card only says "cannot read" | P12 |
| `01-policy-addition.md` line 110 and lines 159, 169 to 172 | The stored example and the "Done" sentence do not show that write is blocked | P13, P14, then P26 and P27 |
| `00-overview.md` line 39 and `01-policy-addition.md` line 44 | "No time span" means forever in one, and fails the check in the other | P3 |
| `00-overview.md` line 70, `04-design.md` line 5 and `03-grants.md` line 22 | The log sentence with and without the time | P20 |
| `00-overview.md` line 82 and `01-policy-addition.md` line 73 | "After a reject" and a card that has no reject | P7 |

All five rows are settled now: P12 and P13 from his first answers, the stored example by P26 and P27 (third round, after P14), and P3, P7 and P20 from the cards.

## Answered by Ashish on 2026-11-24

Each question was one decision. His answer is written under it. The build files now follow these answers.

**Scope ruling,** given while answering question 2. His words: "since we discussed and plan about server right now, we only care abotu it, version 1 shoudl work on server side, forgert client side. We will work on it later once server is done, testing can be done without client anyways" and "i basically do not want you to change your plan due to daemon, change daemon wrt backend. do you understand ?"
- So the server plan leads, and the daemon does not shape it. The daemon is changed afterwards to fit the server, in its own step (step 7 of `10-plan.md`). Until then testing uses the stand-in receiver or the dashboard. The web app stays in Version 1 as planned.

1. **Removing a connection: one direction or both?** (RG-34, FC-11)
   - A. One direction, as decision 28 says: the removed person's grants on your resources, and your rules about them.
   - B. Both directions: also your grants on their resources, and their rules about you. Needs P8.
   - **Answer: B, both directions.** Decision 28 changes through P8.
2. **Do the prompt-injection screens stay?** (RG-07, L053, L056, screens-36) Today the server screens every granted request, and the daemon screens again in `baseline.py`. Both live in code that step 1 deletes.
   - A. Remove both with the old layer.
   - B. Keep the daemon's screen, called from `dispatch.py`.
   - C. Keep both. The server's moves into the new request path.
   - **Answer: the server's screen stays on.** It moves out of the old policy code into the new request path. The daemon's screen is decided later, in the daemon step. P24 is new for this.
3. **Remove the built-in resource `remoteQuery`?** (D15, D16, FC-25) It shows as the "Ask my agent" tile. Agent receivers (OpenClaw, Hermes, a webhook) get it today, the request parser uses it as its catch-all, and `hop_setup` tests with it.
   - A. Remove it, as the plan says. The parser prompt and `hop_setup` change.
   - B. Keep it for grants only, out of rules.
   - **Answer: A, remove it** (the tile, the seed, the parser's catch-all). The parser prompt and `hop_setup`'s connection test change.
4. **Card wording for a deny on read** (FC-03). Blocking read blocks write.
   - A. The card says "cannot read or write", and the note's example changes (P12).
   - B. A deny on read does not add a deny on write, and line 110 of `01-policy-addition.md` changes.
   - **Answer: A.** A deny on read saves deny read and deny write. P12, P13 and P14 change the note's examples.
   - The two stored rows were my reading of his answer, not his words. What the screen shows is now decided (third round, below), and the storage is now one record (third round, below).
5. **The expected answer for "Give Sara access to project falcon"** (spike-claude.json plan_changes 1). Haiku lists the owner's resources in 4 of 4 runs.
   - A. That is right: "project falcon" reads as an unknown resource. The test changes.
   - B. It must say "Sorry, I can't do that yet", as for a content rule. The prompt changes.
   - **Answer: A, listing the resources is right.** The test expects the list, and one new test sentence for a real content rule must get "Sorry, I can't do that yet".
6. **"Unless I'm home", then "until 6pm today"** (spike-claude.json, conversation 4). Haiku asks once more before it hands over.
   - A. A confirming question is fine. The test allows a third owner message.
   - B. The time answer must lead straight to a card. The prompt changes.
   - **Answer: B, straight to the card.** The time replaces the condition, with no extra question.
7. **The "Done" sentence after the last rule ends** (handback-flow.json plan_changes 10).
   - A. Add "After that I will ask you again."
   - B. Leave it out.
   - **Answer: B, leave it out,** as in the note's example.
8. **The name on the card** (handback-flow.json plan_changes 9).
   - A. The connection's full display name, "Sara Khan (sara_k)", as built in the test run.
   - B. The name the owner typed, "Sara (sara_k)", as in the plan's examples.
   - **Answer: A, "Sara Khan (sara_k)".** P12 now uses it.
9. **Every ask its own row** (D27, `03-grants.md` line 40). Today a repeat ask reuses the pending one, so the owner sees one line. With one row per ask, each repeat is its own line in the queue.
   - A. One row per ask, as the note says.
   - B. Keep reusing a pending ask, and change the note.
   - **Answer: B, one ask per person, resource and permission.** His words: "so say an agent asked once, if he asks the same resource and exact same then it will be pending till first is resolved. Once the first request has been resolved, either accepted or rejected, the other collapsed into it. I do not want the owner to have a lot of notification with respect to the first request, so for now, if the resource, user, and the permission requested are the same, let us just have only one. No, you do not need to log multiple because what matters is him having a grant in that period, not how many requests he sent before having that grant. In version 2, we can do maybe something better. and figure it ot later". P23 is new for this.
10. **Approval on the dashboard** (FC-21, today-02).
    - A. The sender sends again, as today (P21).
    - B. Build an automatic run of the waiting request after a dashboard approval.
    - **Answer: A, the sender sends again.** An automatic run can come in Version 2.
11. **Phoenix sign-in** (handback-phoenix.json plan_changes 1).
    - A. Off, with the port on localhost only.
    - B. On, with a key in Hop's settings (not tested).
    - **Answer: A.** Sign-in off, listening on the server only, opened through an SSH tunnel. No public address.
12. **How long Phoenix keeps traces** (handback-phoenix.json plan_changes 11). Traces hold rule sentences and names.
    - A. Forever, the default.
    - B. A number of days.
    - **Answer: B, 30 days.**
13. **`POST /api/v1/requests`** (screens-13). It files a grant request against any username with no connection check, and no page calls it.
    - A. Remove it (my pick in the plan).
    - B. Keep it, with the connection check and the rule check.
    - **Answer: A, remove it.**
14. **Asks still pending when a connection is removed** (handback-sql.json plan_changes 15, FC-28).
    - A. Reject them in the same transaction (my pick in the plan).
    - B. Leave them. The connection check blocks the request anyway, but the owner could still approve one.
    - **Answer: A, reject them in the same step, in both directions.** P8 now says so.
15. **The public landing page** (screens-27). Its copy describes the old layer.
    - A. Rewrite it in the docs and release step (step 8 of `10-plan.md`).
    - B. Leave it as it is.
    - **Answer: A.** Its text is rewritten with the docs, and Ashish sees the new wording before it goes live.

## Answered by Ashish on 2026-11-24, second round: one card per proposal

Each open proposal was one card. P4 and P15 shared one card. The notes now follow these answers.

| Proposal | His answer |
|---|---|
| P1 | First "explain it". After the explanation: yes, all three additions. Applied |
| P2 | "Yes, add it". The card's recommendation was to keep the note. Applied |
| P3 | Yes. Applied |
| P4 + P15 | Yes, fix both. One card, because it is the same sentence in two notes. Applied |
| P5 | Not asked on 2026-11-24. Asked on a card on 2026-11-25: "Yes, add it (Recommended)". Applied on 2026-11-25, in step 7 |
| P6 | Yes. Applied |
| P7 | Yes. Applied |
| P10 | Yes. Applied |
| P11 | Yes. Applied |
| P16 | Yes, both rows. Applied |
| P17 | Not asked on 2026-11-24, and dropped then. Asked on a card on 2026-11-25, as "may the daemon delete?": "No deleting in Version 1 (Recommended)". So the note changes to the After text, and the daemon keeps refusing to delete. Applied on 2026-11-25, in step 7 |
| P18 | Add one sentence, not the rewrite. His paragraph stays word for word, with one sentence at its end. Applied |
| P19 | Yes. Applied |
| P20 | "No time in the sentence". `00-overview.md` and `04-design.md` stay as they are. Applied |
| P22 | "Yes, one hour everywhere". The Person page's time choice changes from 24 hours to one hour in the build. Applied |
| P25 | "Repeat the name". New, for the "Done" sentence. Applied |

## Answered by Ashish on 2026-11-24, third round

These came after the verification run.

1. **The sentence added to `02-onboarding.md` (P18).** He was told it is not exact: the server already has the MCP tool `hop_sync_capabilities`. OpenClaw and Hermes agents report their tools with it. The hop daemon does not. It carries no permissions, and nothing reads the stored list. He chose "Keep my first sentence". So the note stays: "This part is not built yet and comes with the client side. Until then, Version 1 treats every owner as having all of these resources, and shows no dot." Step 7 of `10-plan.md` says the client side builds on this tool.
2. **The rules list for a block on read.** He was asked what the list shows when blocking read saves two rows. His first reply, exact words: "if read is denied, write is denied anyways right ? so in one moment either read is denied or write. think of it like mutexes and databases etc."
   - He was then asked: is it one row that also refuses write requests? His reply, exact words: "yes, but i don't know what sort of row you are talking about, db row, row showsn to user etc etc. I would choose the best way if i were you, in ui ofc it should show what user asked, deny read and write , as per the request. what you store in the backend is upto you"
   - He was then asked to change two note lines for one-row storage. His reply, exact words: "lets discuss"
   - **Decided:** the screen shows what the owner asked. The rules list, the Person page and the rule page show one line, the card's sentence "Sara Khan (sara_k) cannot read or write your calendar until 6:00 pm today.", with one Revoke (`12-rule-flow.md`, `14-screens-and-endpoints.md`).
   - He was then told the two ways in plain words. A: one record, where a deny on read also refuses write, and two note lines change. B: two records that the screen joins, and the notes stay. The new note text had been shown to him in the message before. His reply, exact words: "One record"
   - **Decided:** a block on read is stored as one record: one rules row, permission read, access deny. That row also answers write requests. There is no second row for write, and the combiner adds no second preset (Ashish, 2026-11-24). P26 and P27 were then applied to `01-policy-addition.md` and `03-grants.md`. The build files now follow this (`10-plan.md`, `11-data.md`, `12-rule-flow.md`, `13-requests-and-grants.md`, `14-screens-and-endpoints.md`).
   - He allowed a test of the new query on local MySQL, with a scratch database that is created and then dropped. His choice: "Yes, run it (Recommended)"
   - The test ran on 2026-11-24: 12 cases, 24 answers, all as expected, on local MySQL 9.5.0. The scratch database `hop_onerow_check` was created and dropped. Script and output are in `impl/trials/sql-checks/`.
   - He was then asked to update the lookup in `01-policy-addition.md`, under "How rules are stored", so a write request also finds a block on read. Its condition is the one the test checked. His choice: "Yes, update it (Recommended)". P28 was then applied.

# Round 2: the notes after the build

Written 2026-12-14. On 2026-12-08 every statement in the five notes was checked against the code, and 237 match. This round lists what does not match any more. Nothing here is applied, and no note was edited.

How to read it:

- **Group A** is stale wording. The note speaks about the code before the build ("today", "not decided"). No decision is in these.
- **Group B** is what the build added and no note says. Some of it is sentences people see, chosen in the build. You decide what people see, so read these.
- **The code differs** marks a proposal where the note says one thing and the code does another. The notes win over the code. So each of these also names the other way: keep the note and change the code.
- **Screen** marks a line about buttons and pages of the web app as it is now. A new design of the app may change these again.

A change gives the line as it is now and the line as proposed. An addition gives the line it goes after. The line numbers are from 2026-12-14. No note had changed since 2026-11-25. Every "Before" line and every "After this line" was read from the note by a script, so it is word for word. Every "After" line was then checked against the code by a second pass on 2026-12-14, and corrected where it said too much.

The numbers run P29 to P75. P72 to P75 were added by that second pass and sit in line order, in `03-grants.md`.

To answer: say "apply A", "apply B", or name the numbers to skip or to reword.

## Round 2: 00-overview.md

### P29. Header, line 3 (group A)

Before:

```text
Last Modified :  2026-11-21.<br>
```

After:

```text
Last Modified :  2026-12-14.<br>
```

Why: The note was changed on 2026-11-24 and twice on 2026-11-25, and the date stayed. Use the day these changes go in.

Status: proposed on 2026-12-14. Not applied.

### P30. Scope table, line 24 (group A)

Before:

```text
| The five built-in resources in `02-onboarding.md` and their permissions. Today's sixth built-in, `remoteQuery`, is removed | Custom resources |
```

After:

```text
| The five built-in resources in `02-onboarding.md` and their permissions. The old sixth built-in, `remoteQuery`, is gone | Custom resources |
```

Why: The removal is done. The server makes only the five (`hop-backend/internal/app/db/db.go:850`). `remoteQuery` is left only in tests: as a name that is not a resource (`hop-backend/internal/app/rules/checks_test.go:141`, `hop-backend/internal/app/rules/definitions_test.go:39`), and as a made-up catalog entry in the parser's tests (`hop-backend/internal/app/ai/parser_test.go:42`).

Status: proposed on 2026-12-14. Not applied.

### P31. Decision 2, line 34 (group A, with two sentences of B)

Before:

```text
2. With no grant, a grant is requested. A rule that covers the moment answers for the owner. With no rule, the owner gets a prompt, as in classic Hop: approving makes a grant, and rejecting refuses the request and logs it. Neither creates a rule. Logging a rejection is new: today a rejection on the dashboard leaves the waiting request as it was.
```

After:

```text
2. With no grant, a grant is requested. A rule that covers the moment answers for the owner. With no rule, the owner gets a prompt, as in classic Hop: approving makes a grant, and rejecting refuses the request and logs it. Neither creates a rule. A rejection also refuses the requests still waiting on that ask, and the person hears "Denied by the owner." Approving runs nothing: the person sends the request again, and it goes through on the grant. An allow rule is different: its grant is made, and the same request goes through at once.
```

Why: The last sentence spoke about the code before the build. Rejecting is built: it refuses the waiting request and every repeat of it (`hop-backend/internal/app/repository/request.go:292`). The last two sentences are group B. An approval only makes the grant, and nothing is sent (`hop-backend/internal/app/repository/request.go:218`, `hop-backend/internal/app/mcp/hop_status.go:85`). An allow rule sends the same request at once (`hop-backend/internal/app/mcp/hop_send.go:246`). `03-grants.md` line 24 already says the first of the two, so drop both here if the overview should stay short.

Status: proposed on 2026-12-14. Not applied.

### P32. Decision 19, line 69 (group B)

Before:

```text
19. A blocked person sees "Denied by the owner", with no rule text. While a request waits, they see "Access request not approved yet".
```

After:

```text
19. A blocked person sees "Denied by the owner.", with no rule text. While a request waits, they see "Access request not approved yet." After the owner approves, the waiting request still does not run. If their agent asks about it, it sees "Access request approved." and is told to send the request again.
```

Why: The two old sentences end with a full stop in the code (`hop-backend/internal/app/db/types.go:199`, `hop-backend/internal/app/mcp/hop_send.go:946`). The third is new (`hop-backend/internal/app/mcp/hop_status.go:85`). In full it reads "Access request approved. <name> approved the <resource>/<action> access request. Resend the hop: this one was not sent." I chose these words in the build. Say other words, and the code changes with the note.

Status: proposed on 2026-12-14. Not applied.

### P33. Decision 20, line 70 (group B, screen)

Before:

```text
20. When a rule refuses a request, the owner's log says "Ashish tried to read your calendar but was denied by your rule", with a link to the rule. The link opens the rule's details: when it was created and what it says. That page still needs a design (`04-design.md`).
```

After:

```text
20. When a rule refuses a request, the owner's log says "Ashish tried to read your calendar but was denied by your rule", with a link to the rule. The link opens the rule's page. It shows what the rule says, what the owner typed, when it was created, when it ended once it has ended, whether it is active or revoked, a Revoke button while it is active, and the live grants the rule made. The page is built in a plain form. Its design is still to do (`04-design.md`).
```

Why: A plain page exists at `/rules/<id>` (`hop-frontend/src/pages/RulePage.tsx:44`). Its own code says it is plain until `04-design.md` gives it a design. P71 says the same in `04-design.md`.

Status: proposed on 2026-12-14. Not applied.

### P34. Decision 22, line 72 (group B, the code differs)

Before:

```text
22. The rules list shows each rule in the card's fixed wording, which is the combiner's sentence, and not the sentence the owner typed. Both sentences are stored with the rule.
```

After:

```text
22. The rules list shows each rule in the card's fixed wording, which is the combiner's sentence, and not the words the owner typed. Both are stored with the rule: the card's sentence, and the owner's messages in that conversation.
```

Why: The stored text is not one sentence. It is the owner's messages in that rule conversation: the first sentence, the answers to Hop's questions, and the changes after an Edit (`hop-backend/internal/app/rules/graph.go:348`). A message that got an error reply is not kept. The rule's page shows all of it after "You typed:". Other way: keep the note, and the code stores only the owner's first message. P54 and P57 are the same point in `01-policy-addition.md`.

Status: proposed on 2026-12-14. Not applied.

### P35. Decision 23, line 76 (group A)

Before:

```text
23. Rules are created, saved and checked in Hop Main. Creating a rule needs the LLM. Answering a grant request with a rule adds no LLM call. Every request is still read first by the request parser, which uses the LLM, so requests fail while the LLM is down. The policy service is not used for rules.
```

After:

```text
23. Rules are created, saved and checked in Hop Main. Creating a rule needs the LLM. Answering a grant request with a rule adds no LLM call. Every request is still read first by the request parser, which uses the LLM, so requests fail while the LLM is down. The old policy service is deleted.
```

Why: Build step 1 deleted the policy service and the server's client for it (`impl/10-plan.md`, step 1, lines 71 and 72). No code, deploy or CI file names it any more. Only the notes, `impl/` and `docs/research/` do. The old sentence reads as if the service still ran for other work.

Status: proposed on 2026-12-14. Not applied.

### P36. Decision 24, line 77 (group B)

Before:

```text
24. The daemon does not check rules any more. It runs the requests the server hands it, and the server hands it a request only when a grant exists. For a waiting ask it shows the owner a notification with Approve and Deny.
```

After:

```text
24. The daemon does not check rules any more. It runs the requests the server hands it, and the server hands it a request only when a grant exists. For a waiting ask, a daemon that polls the server, which is its default, shows the owner a card with Approve and Deny. The card says who asks and for what. It shows on a Mac, and on Linux with `zenity`. On a Mac a plain notification with no buttons comes with the card. The Return key never approves.
```

Why: Your choice of 2026-12-02: "so a notif with a popup seems best". The server hands a waiting ask only to a daemon that polls (`hop-backend/internal/app/daemon/jobs.go:146`), and polling is the daemon's default (`hop-daemon/daemon/config.py:178`). On a Mac the daemon posts a plain notification and then shows a small card (`hop-daemon/daemon/dialog.py:276`). On that card neither Return nor Esc answers (`hop-daemon/daemon/dialog.py:219`). On the two fallback cards Deny is the default button (`hop-daemon/daemon/dialog.py:310`, `:361`), so Return never approves anywhere. With no Mac and no zenity, no card shows (`hop-daemon/daemon/dialog.py:288`). Whether the asker's words may show before an approval is group C, point 2. This line says only what the card shows now. P73 and P74 bring the same word, card, into `03-grants.md`.

Status: proposed on 2026-12-14. Not applied.

### P37. Decision 25, line 78 (group B, screen)

Before:

```text
25. Revoking uses what exists today. A person's page lists their grants with Revoke, and one button there revokes all of them. Rules have Revoke in the rules list.
```

After:

```text
25. A person's page lists their grants with Revoke, and one button there revokes all of them. Each active rule has Revoke: in the rules list, on the person's page and on the rule's own page. Home shows the two newest active rules, each with Revoke. Revoking a grant does not touch the rules. If an allow rule may answer the person's next request, Hop says so after the revoke and points to revoking the rule.
```

Why: "Uses what exists today" spoke about the code before the build. The buttons: `hop-frontend/src/components/RuleRow.tsx:46` and `:66` (active rules only), `hop-frontend/src/pages/Person.tsx:211`. Home shows the two newest active rules (`hop-frontend/src/pages/Home.tsx:210`). The message after a revoke: `hop-frontend/src/lib/format.ts:54`, `hop-frontend/src/pages/Home.tsx:182`, `hop-frontend/src/pages/Person.tsx:128`.

Status: proposed on 2026-12-14. Not applied.

### P38. Decision 27, line 86 (group B)

Before:

```text
27. Only a connection can ask for access. A request from anyone else is refused at once with "You are not connected to this person", and the owner gets no prompt. Connecting works like social media: search a username, ask to connect, and the other person accepts.
```

After:

```text
27. Only a connection can ask for access. A request from anyone else is refused at once with "You are not connected to this person." The owner gets no prompt and sees nothing of it in their log. Connecting works like social media: search a username, ask to connect, and the other person accepts.
```

Why: The refused request is stored with no receiver, so it shows in the asker's log only (`hop-backend/internal/app/mcp/hop_send.go:865`). The sentence ends with a full stop in the code (`hop-backend/internal/app/db/types.go:200`). P72 is the same change in `03-grants.md`.

Status: proposed on 2026-12-14. Not applied.

## Round 2: 01-policy-addition.md

### P39. Header, line 3 (group A)

Before:

```text
Last discussed edit on 23-11-26.
```

After:

```text
Last discussed edit on 14-12-26.
```

Why: The note was changed again on 2026-11-24. Use the day these changes go in, in your own date form.

Status: proposed on 2026-12-14. Not applied.

### P40. Words used here, line 16 (group A)

Before:

```text
- **Connection:** a person the owner is connected to. It works like social media: you search a username and ask to connect, and once they accept you are connections. They are not called friends, because "friends" is a built-in group in today's code. It is removed in Version 1 and comes back with groups in Version 2.
```

After:

```text
- **Connection:** a person the owner is connected to. It works like social media: you search a username and ask to connect, and once they accept you are connections. They are not called friends. The old built-in "friends" group is gone in Version 1, and it comes back with groups in Version 2.
```

Why: "Today's code" meant the code before the build. No friends group is left. "friends" is only a reserved username (`hop-backend/internal/app/user/username.go:38`).

Status: proposed on 2026-12-14. Not applied.

### P41. The flow, step 3, line 73 (group B)

Before:

```text
3. **The card, and waiting.** The card has two buttons, Accept and Edit. Edit goes back to the LLM with what the owner said. This is loop 2. After an Edit, Hop asks what was wrong and what to change, and an answer may change any part of the rule.
```

After:

```text
3. **The card, and waiting.** The card has two buttons, Accept and Edit. Edit goes back to the LLM with what the owner said. This is loop 2. After an Edit, Hop asks what was wrong and what to change, and an answer may change any part of the rule. Typing a message while the card shows counts as an Edit too: the card loses its buttons, nothing is saved, and the message is taken as the change.
```

Why: `hop-backend/internal/app/rules/graph.go:308`. While a card waits, the box says "Or say what to change" (`hop-frontend/src/pages/Rules.tsx:224`).

Status: proposed on 2026-12-14. Not applied.

### P42. The flow, step 4, line 74 (group B)

Before:

```text
4. **Save.** On Accept, exactly the rule on the card is saved. Nothing is saved before this point.
```

After:

```text
4. **Save.** On Accept, the checks run once more. A start that has passed is fine, but the end must still be ahead, and the name must still match the same connection. If they pass, exactly the rule on the card is saved. If not, nothing is saved, Hop says why and asks what to change, and this counts as an Edit. Nothing is saved before this point.
```

Why: A card can be old when the owner clicks. A rule "until 6pm" accepted at 7pm is not saved (`hop-backend/internal/app/rules/graph.go:294`, `hop-backend/internal/app/rules/checks.go:110`).

Status: proposed on 2026-12-14. Not applied.

### P43. The flow, step 5, line 75 (group B)

Before:

```text
5. **Give up.** When a loop runs out of budget, Hop says "I could not understand the policy, sorry" and closes the conversation.
```

After:

```text
5. **Give up.** When a loop runs out of budget, Hop says "I could not understand the policy, sorry" and closes the conversation. A conversation also closes after 24 hours with no message or click, when the owner clicks New rule, or when a new Hop version changes the LLM's instructions. The next message starts a new conversation.
```

Why: 24 hours: `hop-backend/internal/app/repository/rule_conversation.go:113`. New rule: `hop-backend/internal/app/rules/conversation.go:109`. A new version: `hop-backend/internal/app/rules/prompt.go:106`. The next message starts a new conversation: `hop-backend/internal/app/rules/conversation.go:73`.

Status: proposed on 2026-12-14. Not applied.

### P44. Budgets, line 81 (group B, the code differs)

Before:

```text
- **The owner and the LLM talking:** no budget. Follow-up questions are free.
```

After:

```text
- **The owner and the LLM talking:** no budget inside a conversation, so follow-up questions are free. Two limits keep the model bill bounded. An owner can send 200 rule messages in 24 hours, counted over all their conversations. After that every message, Accept and Edit is refused, and the page shows "you can send 200 rule messages in 24 hours, try again later". One message or click gets at most 8 model calls. Past that Hop says "Something went wrong on my side. Please try again." If the calls run out while loop 1 runs, Hop gives up instead.
```

Why: `hop-backend/internal/app/rules/conversation.go:21` and `:25`, `hop-backend/internal/app/rules/graph.go:31` and `:171`. Sign-up is open and every message spends the server's model key, so the build added the two limits. New rule and Revoke still work past the limit. I chose these words in the build. Say other words, and the code changes with the note. Other way: keep the note and take the limits out, which leaves the model bill open.

Status: proposed on 2026-12-14. Not applied.

### P45. Budgets, line 82 (group A, with one sentence of B)

Before:

```text
- **Loop 1, combiner back to the LLM:** its own budget. A good starting value is 2, since this loop runs without the owner.
```

After:

```text
- **Loop 1, combiner back to the LLM:** its own budget, 2, since this loop runs without the owner. The third bad preset in a row gives up. The count starts again each time the owner writes or clicks.
```

Why: The value is set to 2 (`hop-backend/internal/app/rules/graph.go:29`, `:240`). The last sentence is group B: the count goes back to zero when the owner writes or clicks (`hop-backend/internal/app/rules/graph.go:151`).

Status: proposed on 2026-12-14. Not applied.

### P46. Budgets, line 83 (group B)

Before:

```text
- **Loop 2, Edit back to the LLM:** its own budget, 4.
```

After:

```text
- **Loop 2, Edit back to the LLM:** its own budget, 4. The fifth Edit in one conversation gives up, and this count never starts again. Typing a change while the card shows, and an Accept that fails the checks, count as Edits too.
```

Why: `hop-backend/internal/app/rules/graph.go:30`, `:293`.

Status: proposed on 2026-12-14. Not applied.

### P47. The checks, line 87 (group B)

Before:

```text
`valid_preset` and the combiner run the same list. The list is meant to grow.
```

After:

```text
`valid_preset` and the combiner run the same list. The combiner also checks the card as a whole: it holds one or two rules, and two rules about the same person and resource do not allow and block the same permission at the same time. The list is meant to grow.
```

Why: `valid_preset` looks at one preset. Only the combiner sees the whole card (`hop-backend/internal/app/rules/combiner.go:28`, `:61`).

Status: proposed on 2026-12-14. Not applied.

### P48. The checks table, line 94 (group B)

Before:

```text
| Time | A real moment that is not in the past, or `forever`. A `From` equal to the moment the owner typed counts as empty | | Missing, unclear, a wrong date, or already past |
```

After:

```text
| Time | A real moment that is not in the past, or `forever`. `Until` comes after `From`, and no moment is later than 2038-01-19 03:14 UTC. A `From` equal to the moment the owner typed counts as empty | | Missing, unclear, a wrong date, already past, an end not after the start, or too far away |
```

Why: `hop-backend/internal/app/rules/checks.go:35`, `:108`, `:128`. The database cannot hold a later moment. For a later end, Hop's code tells the LLM the latest end, or `forever`.

Status: proposed on 2026-12-14. Not applied.

### P49. Least access, line 110 (group B)

Before:

```text
| The permission | Hop blocks read. Blocking read always blocks write too | Hop gives read only, then asks: "Read is given. Do you also want to give write?" |
```

After:

```text
| The permission | Hop blocks read. Blocking read always blocks write too | Hop gives read only. When the resource also has write, Hop asks before it shows the card: "Read is given. Do you also want to give write?" |
```

Why: "Then asks" read as if the question came after the card. The LLM's instructions say to ask before it hands the preset over (`hop-backend/internal/app/rules/prompt.go:43`). It is an instruction, not a check: if the LLM skips the question, the card still gives read only (`hop-backend/internal/app/rules/checks.go:83`). Contacts has no write, so there is nothing to ask there.

Status: proposed on 2026-12-14. Not applied.

### P50. What Hop says, a new paragraph after line 131 (group B)

After this line:

```text
- Rules for everyone or for a group
```

Add:

```text
Code writes only these replies in the chat: the card, the "Done" reply, the give-up sentence, "Something went wrong on my side. Please try again." when a turn fails, and "I can only help with access rules." when the model declines. The LLM writes every other reply, so Hop's real words can differ from the sentences in the table above and from "Sorry, I can't do that yet".
```

Why: Most sentences in the table are examples in the LLM's instructions (`hop-backend/internal/app/rules/prompt.go:47` to `:55`). "Contacts only has read. Do you want read?" is not there: line 50 only says to list that resource's permissions. The two fixed lines: `hop-backend/internal/app/rules/conversation.go:26`. The give-up sentence: `hop-backend/internal/app/rules/graph.go:33`. I chose these words in the build. Say other words, and the code changes with the note.

Status: proposed on 2026-12-14. Not applied.

### P51. An example, a new paragraph after line 139 (group B)

After this line:

```text
- **Owner:** clicks Accept, and the rule is saved.
```

Add:

```text
The web app shows each time in the time zone and clock style of the owner's browser, and adds the day: "6 PM today", or "18:00 today" on a 24-hour clock.
```

Why: `hop-frontend/src/lib/format.ts:83`. A real run showed "until 6 PM today", where the example says "until 6pm today". The time zone saved on the owner's profile is not used for this.

Status: proposed on 2026-12-14. Not applied.

### P52. One sentence, two rules, line 143 (group B)

Before:

```text
"Sara can read my documents but never edit them" is an allow and a deny. The checks run once for each preset. The card lists both, and one Accept saves both or neither.
```

After:

```text
"Sara can read my documents but never edit them" is an allow and a deny. The checks run once for each preset. The card lists both, and one Accept saves both or neither. A card holds at most two rules. Two rules on one card about the same person and resource cannot allow and block the same permission at the same time: Hop asks which one holds when. For "Maya can add reminders but cannot read them", the block on read is saved first, so the newer allow answers write requests. The block's line on the card then drops "or write" when the allow covers all of the block's time.
```

Why: `hop-backend/internal/app/rules/combiner.go:29`, `:53`, `:61`, `:98`.

Status: proposed on 2026-12-14. Not applied.

### P53. After Accept, line 159 (group B)

Before:

```text
Hop replies "Done" and says what it will answer from now on: "Done. Until 11:00 I will approve Ashish's calendar read requests for you and refuse Ashish's write requests. From 11:00 to 13:00 I will refuse them all." It says the same after a rule is revoked, because an older rule may answer again.
```

After:

```text
Hop replies "Done" and says what it will answer from now on: "Done. Until 11:00 I will approve Ashish's calendar read requests for you and refuse Ashish's write requests. From 11:00 to 13:00 I will refuse them all." It says the same after a rule is revoked, because an older rule may answer again. When no rule answers any more, it says: "Done. From now on I will ask you about Ashish's calendar requests."
```

Why: The note did not say what Hop answers when no rule is left (`hop-backend/internal/app/rules/done.go:128`). I chose these words in the build. Say other words, and the code changes with the note.

Status: proposed on 2026-12-14. Not applied.

### P54. After Accept, line 161 (group B, the code differs)

Before:

```text
The rules list shows every rule in the card's fixed wording, which is the combiner's sentence, and not the sentence the owner typed. Both are stored with the rule.
```

After:

```text
The rules list shows every rule in the card's fixed wording, which is the combiner's sentence, and not the words the owner typed. Both are stored with the rule.
```

Why: The same point as P34 (decision 22): what is stored is the owner's messages in that conversation, not one sentence.

Status: proposed on 2026-12-14. Not applied.

### P55. How rules are stored, line 165 (group B)

Before:

```text
One row per accepted rule. A row is never edited, split or merged. It is only revoked, with the time, and stays as history. The row id is the order: a bigger id was said later.
```

After:

```text
One row per accepted rule. A row is never edited, split or merged. It is only revoked, with the time, and stays as history. The row id is the order: a bigger id was said later. The two rules of one card are said at once: Hop saves them in the order the card lists them, and lists a block on read before an allow on write for the same person and resource (see "One sentence, two rules").
```

Why: `hop-backend/internal/app/rules/combiner.go:53`, `hop-backend/internal/app/rules/graph.go:349`, `hop-backend/internal/app/repository/rule_conversation.go:269`.

Status: proposed on 2026-12-14. Not applied.

### P56. How rules are stored, line 167 (group A)

Before:

```text
The example from "When rules overlap", as stored. The table name is not decided, and `rules` is used here:
```

After:

```text
The example from "When rules overlap", as stored in the `rules` table. The columns `owner_id`, `sender_id` and `resource_type` are shown here as owner, sender and resource:
```

Why: The table is named `rules` (`hop-backend/internal/app/db/db.go:341`).

Status: proposed on 2026-12-14. Not applied.

### P57. How rules are stored, line 179 (group B, the code differs)

Before:

```text
- Each row also keeps two sentences: the one the owner typed, and the combiner's sentence from the card. They are left out of the table above to keep it narrow.
```

After:

```text
- Each row also keeps two texts: the owner's messages in that conversation, each starting on a new line, and the combiner's sentence from the card. A message that got an error reply is not kept. They are left out of the table above to keep it narrow.
```

Why: The same point as P34 (decision 22). The messages are joined with a line break (`hop-backend/internal/app/rules/graph.go:348`).

Status: proposed on 2026-12-14. Not applied.

### P58. How rules are stored, the query, lines 185 to 189 (group A)

Before:

```text
SELECT access FROM rules
WHERE owner = ? AND sender = ? AND resource = ?
  AND (permission = ? OR (? = 'write' AND permission = 'read' AND access = 'deny'))
  AND status = 'active' AND starts_at <= NOW() AND (ends_at IS NULL OR ends_at > NOW())
ORDER BY id DESC LIMIT 1;
```

After:

```text
SELECT id, access, UNIX_TIMESTAMP(ends_at) FROM rules
WHERE owner_id = ? AND sender_id = ? AND resource_type = ?
  AND (permission = ? OR (? = 'write' AND permission = 'read' AND access = 'deny'))
  AND status = 'active' AND starts_at <= NOW() AND (ends_at IS NULL OR ends_at > NOW())
ORDER BY id DESC LIMIT 1;
```

Why: The query as built (`hop-backend/internal/app/repository/rule.go:80`). Only the first two lines change: the column names, and it also reads the rule's id and end. A refused request records the id of the rule that refused it, and an allow rule makes a grant that keeps the rule's id (`hop-backend/internal/app/mcp/hop_send.go:245`, `:252`). The grant's end is copied from the rule's row inside SQL (`hop-backend/internal/app/repository/rule.go:124`).

Status: proposed on 2026-12-14. Not applied.

### P59. The three parts, line 203 (group B, the code differs)

Before:

```text
All three share one small package that defines the preset. They only touch a rule through that package, so the rule's format can be changed later by changing the package and the three parts that use it.
```

After:

```text
The preset is defined in one small package. The compiler's tools, the checks, the combiner and the save use it. On Accept, the save turns the preset into a row in the rules table. The attacher answers grant requests from that row, and the "Done" reply and the web app's rule screens are worked out from the rows. So changing the rule's format means changing the package and the parts that use it, and also the table, the answer query, the "Done" reply and those screens.
```

Why: The preset package is imported by `hop-backend/internal/app/rules/checks.go:12`, `hop-backend/internal/app/rules/combiner.go:8`, `hop-backend/internal/app/rules/tools.go:8` and `hop-backend/internal/app/rules/graph.go:19`, where the save turns each preset into a row (`hop-backend/internal/app/rules/graph.go:341`). The attacher's answer reads the rules table (`hop-backend/internal/app/repository/rule.go:75`). The "Done" reply reads rows (`hop-backend/internal/app/rules/done.go:21`), and so does the web app (`hop-frontend/src/lib/format.ts:54`). Other way: keep the note, and the answer query and the "Done" reply are changed to go through the package.

Status: proposed on 2026-12-14. Not applied.

### P60. The three parts, line 205 (group A)

Before:

```text
All three run inside Hop Main, as one flow. The tools, the checks and the save all read or write Hop's database, so no separate service sits in between, and the policy service is not used for rules. Answering a grant request with a rule needs no LLM. The request parser that reads every request before it still does.
```

After:

```text
All three run inside Hop Main, as one flow. The tools, the checks and the save all read or write Hop's database, so no separate service sits in between. The old policy service is deleted. Answering a grant request with a rule needs no LLM. The request parser that reads every request before it still does.
```

Why: The same point as P35 (decision 23). Only that one sentence changes.

Status: proposed on 2026-12-14. Not applied.

### P61. Tools table, line 217 (group B)

Before:

```text
| `submit_preset` | Hands a preset that passed `valid_preset` to the combiner. It carries the preset only, never the card's sentence |
```

After:

```text
| `submit_preset` | Hands one or two presets that passed `valid_preset` to the combiner, two when one sentence makes two rules. It carries the presets only, never the card's sentence |
```

Why: `hop-backend/internal/app/rules/tools.go:61`. Any other count is refused.

Status: proposed on 2026-12-14. Not applied.

## Round 2: 02-onboarding.md

### P62. Onboarding, a new paragraph after line 17 (group B)

After this line:

```text
Now when onboarding the agent of the person tells if he has access to these resources and also the permissions on them. And on frontend we show a red or green dot corresponding to it if the resource it has. Assume the onboarding will give you all these details. This part is not built yet and comes with the client side. Until then, Version 1 treats every owner as having all of these resources, and shows no dot.
```

Add:

```text
What is built in its place: an agent can list its tools with `hop_sync_capabilities`. Hop stores the list, and links a tool to a resource when its name contains a word such as "calendar" or "note". Nothing reads the list: no check uses it, and the website does not show it. The daemon asks at `hop init` which resources to share, and whether to share read or write, but it does not tell the server. So a request for a resource or a permission the daemon does not run is decided like any other, by a grant, a rule or the owner. Once it is let through, it fails at the daemon with "scope not handled".
```

Why: Line 17 is still true. This says what the build left in its place. The list is stored by `hop-backend/internal/app/mcp/hop_sync.go:115`, and a tool is linked to a resource by the name table at `hop-backend/internal/app/mcp/hop_sync.go:32`. Nothing calls `ListForUser` (`hop-backend/internal/app/repository/capability.go:55`). The daemon registers with its transport only and sends no scopes (`hop-daemon/daemon/register.py:123`). The request fails at `hop-daemon/daemon/dispatch.py:46`. The gap itself is group C, point 7.

Status: proposed on 2026-12-14. Not applied.

### P63. How rules use this, line 25 (group A)

Before:

```text
- For the build: today the descriptions are not stored anywhere, and the LLM is given the names only.
```

After:

```text
- The descriptions are kept in the server's code, word for word from this table. They are not in the database. The rule LLM gets them in its instructions, and again from the `get_resource_permissions` tool. The request parser gets the names, and not these descriptions.
```

Why: `hop-backend/internal/app/rules/definitions.go:20`, held to this table by `hop-backend/internal/app/rules/definitions_test.go`. The instructions are built from it at `hop-backend/internal/app/rules/prompt.go:65`, and the tool reads it at `hop-backend/internal/app/rules/tools.go:38`. The request parser lists only the names (`hop-backend/internal/app/ai/prompts.go:55`). So a change to a cell of the table must also be made in that file and in its test. It also changes the LLM's instructions, so the rule conversations that are open when it goes live are closed (`hop-backend/internal/app/rules/prompt.go:106`).

Status: proposed on 2026-12-14. Not applied.

## Round 2: 03-grants.md

### P64. Header, line 3 (group A)

Before:

```text
Decided between 2026-11-19 and 2026-11-21. Only a grant lets a request through. A rule never does that directly: it answers grant requests for the owner. Rules are described in `01-policy-addition.md`.
```

After:

```text
Decided between 2026-11-19 and 2026-12-14. Only a grant lets a request through. A rule never does that directly: it answers grant requests for the owner. Rules are described in `01-policy-addition.md`.
```

Why: The note's last decisions are from 2026-11-24 and 2026-11-25 (`b3da944`, `a5d5f0f`). Group B adds more: P68 is your "okay" of 2026-12-02, and P69 is a decision you take now. Use the day these changes go in, as P29 does. If only group A goes in, write 2026-11-25.

Status: proposed on 2026-12-14. Not applied.

### P72. How each request is decided, line 16 (group B)

Before:

```text
Only a connection can ask. A request from someone who is not the owner's connection is refused at once with "You are not connected to this person", and the owner gets no prompt. A request for your own resources needs no connection and no grant.
```

After:

```text
Only a connection can ask. A request from someone who is not the owner's connection is refused at once with "You are not connected to this person." The owner gets no prompt and sees nothing of it in their log. A request for your own resources needs no connection and no grant.
```

Why: The same change as P38 (decision 27). The sentence ends with a full stop in the code, as the table on line 55 already has it (`hop-backend/internal/app/db/types.go:200`). The refused request shows in the asker's log only (`hop-backend/internal/app/mcp/hop_send.go:865`).

Status: proposed on 2026-12-14. Not applied.

### P73. How each request is decided, line 24 (group B)

Before:

```text
     - Approve: a grant is made, on the dashboard or on the notification. Nothing runs at that moment: the person sends the request again and it goes through on the grant.
```

After:

```text
     - Approve: a grant is made, on the dashboard or on the card. Nothing runs at that moment: the person sends the request again and it goes through on the grant.
```

Why: Goes with P36. Since 2026-12-02 the buttons are on a card. On a Mac the notification that comes with it has no buttons (`hop-daemon/daemon/dialog.py:254`).

Status: proposed on 2026-12-14. Not applied.

### P65. How each request is decided, two lines after line 26 (group B)

After this line:

```text
     - Neither creates a rule.
```

Add:

```text
     - Where the prompt shows: always on the website. When the owner runs the hop daemon on a Mac, a card also comes up on that computer. On Linux the card needs zenity, and without it there is none. A daemon set to push, or the owner's own agent, gets no card.
     - The card comes once for each ask. It closes after 8 minutes with no answer. Nothing is sent, the card does not come back, and the ask still waits on the website.
```

Why: The server hands a waiting ask only to a daemon that polls, which is the hop daemon's default (`hop-backend/internal/app/daemon/jobs.go:145`, `hop-daemon/daemon/config.py:178`). It hands each ask out once (`hop-backend/internal/app/repository/request.go:328`). The daemon draws a card on a Mac, or on Linux with zenity, and shows none anywhere else (`hop-daemon/daemon/dialog.py:276`). The 8 minutes, and nothing sent after them: `hop-daemon/daemon/dialog.py:57`, `hop-daemon/daemon/poll.py:210`.

Status: proposed on 2026-12-14. Not applied.

### P74. How a grant is made, line 34 (group B)

Before:

```text
| How it starts | Someone asks, no rule covers it, and the owner allows it on the prompt (Allow or a time on the dashboard, Approve on the notification). | Someone asks, and an allow rule answers for the owner. |
```

After:

```text
| How it starts | Someone asks, no rule covers it, and the owner allows it on the prompt (Allow or a time on the dashboard, Approve on the card). | Someone asks, and an allow rule answers for the owner. |
```

Why: Goes with P36 and P73: the Approve button is on the card.

Status: proposed on 2026-12-14. Not applied.

### P66. How a grant is made, line 35 (group A)

Before:

```text
| How long it lasts | The time the owner picks. One hour if they pick nothing. The server and the notification do this. The Person page starts on 24 hours today, and that changes to one hour. | Until the rule ends. No end if the rule has none. |
```

After:

```text
| How long it lasts | The time the owner picks. One hour if they pick nothing. The server, the notification, Home and the Person page all start on one hour. | Until the rule ends. No end if the rule has none. |
```

Why: The change is built (`hop-frontend/src/pages/Person.tsx:63`, `hop-frontend/src/pages/Home.tsx:389`, `hop-backend/internal/app/access/service.go:22`). Home is where most asks are answered, so it is named too. If P36 goes in, write "the card" here in place of "the notification", as P73 and P74 do.

Status: proposed on 2026-12-14. Not applied.

### P67. What the person asking sees, four rows after line 56 (group B)

After this line:

```text
| Allowed | The result |
```

Add:

```text
| The owner approved the request that waited | "Access request approved." It names the owner and says to send the request again: the waiting one was not sent. |
| Their access ended before the owner's daemon picked the request up | "The access ended before this request was picked up. Send it again." |
| They sent 300 requests in the last 24 hours | "You have sent too many requests in the last 24 hours. Try again later." |
| The prompt-injection screen refused the message | "hop error: DENIED by", the owner's username, then "message contains a prompt-injection attempt (instruction-override pattern)". Asked later with hop_status, it is "DENIED" and the same reason. |
```

Why: Four answers the build added: `hop-backend/internal/app/mcp/hop_status.go:85`, `hop-backend/internal/app/db/types.go:209`, `hop-backend/internal/app/mcp/hop_send.go:49`, `hop-backend/internal/app/mcp/hop_send.go:285` (the reason is `hop-backend/internal/app/mcp/injection.go:23`, and hop_status gives it after "DENIED" at `hop-backend/internal/app/mcp/hop_status.go:97`). The cap of 300 is there because sign-up is open and every request spends the server's model key. I chose these words in the build. Say other words, and the code changes with the note. The table still has no row for an invalid request, a model that is down, a fault on hop's side, or a receiver that is missing or cannot be reached.

Status: proposed on 2026-12-14. Not applied.

### P68. What the person asking sees, a new paragraph below the table (group B)

After this line:

```text
| Allowed | The result |
```

Add:

```text
No answer Hop writes to the person asking holds an internal user id. People are named by their username.
```

Why: Your "okay" of 2026-12-02, built in `11768a2`: the "not approved yet" and "undeliverable" replies lost a block with both people's user ids. A test checks six replies of the hop tool for that block (`hop-backend/internal/app/mcp/hop_send_test.go:164`). The result from the owner's side is passed on as their receiver wrote it, so the line says "Hop writes". Put this after the table's last row, after P67's rows, with a blank line before it.

Status: proposed on 2026-12-14. Not applied.

### P69. Rules and grants that already exist, line 64 (group B, the code differs)

Before:

```text
- A rule change applies from the next request. One that is already in progress finishes.
```

After:

```text
- A rule change applies from the next request. A request the owner's receiver has already picked up finishes. A request still waiting for the owner's hop daemon is checked again when the daemon picks it up. If its grant has ended by then, for example because the rule that made it was revoked, it does not run. The person is told "The access ended before this request was picked up. Send it again."
```

Why: Row 14 of "Open on 2026-11-25, after the night's build" in `impl/10-plan.md` asked: is a waiting request "in progress"? Step 9 built it as no: the daemon's claim checks the grant again (`hop-backend/internal/app/repository/hop.go:402`, with the check at `:383`). Other way: keep the note, and a request that waits for the daemon still runs after its grant is revoked.

Status: proposed on 2026-12-14. Not applied.

### P75. Revoking, line 73 (group B)

Before:

```text
- **A grant:** the Revoke button, as today. The person's next request asks again.
```

After:

```text
- **A grant:** the Revoke button. The person's next request asks again. If an allow rule still covers them, that rule answers and makes a new grant, and Hop says so after the revoke.
```

Why: With an active allow rule the next request does not reach the owner: the rule answers at once. The web app says so after a revoke (`hop-frontend/src/lib/format.ts:54`, `hop-frontend/src/pages/Home.tsx:189`, `hop-frontend/src/pages/Person.tsx:142`). P37 says the same in `00-overview.md`. "As today" goes: the button is built.

Status: proposed on 2026-12-14. Not applied.

### P70. Revoking, line 76 (group A, screen)

Before:

```text
Revoking uses what exists today. A person's page lists their grants with Revoke, and one button there revokes all of them. Rules have Revoke in the rules list, where today's button is labelled Remove. A button that revokes all of one person's rules may be added.
```

After:

```text
A person's page lists their grants with Revoke, and one button there, Revoke everything, revokes all of them. Each active rule has Revoke: in the rules list, on the rule's own page, on the person's page, and on Home, which shows the two newest. A button that revokes all of one person's rules may be added.
```

Why: The rule button says Revoke now (`hop-frontend/src/components/RuleRow.tsx:46`). It shows only on an active rule (`hop-frontend/src/components/RuleRow.tsx:66`, `hop-frontend/src/pages/RulePage.tsx:61`). Home shows the two newest active rules (`hop-frontend/src/pages/Home.tsx:210`). The other button is `hop-frontend/src/pages/Person.tsx:211`.

Status: proposed on 2026-12-14. Not applied.

## Round 2: 04-design.md

### P71. Item 1, line 5 (group B, screen)

Before:

```text
1. **The rule page behind a log link.** When a rule refuses a request, the owner's log says "Ashish tried to read your calendar but was denied by your rule", and the word "rule" is a link. The page that link opens needs a design. At the least it shows when the rule was created and what it says.
```

After:

```text
1. **The rule page behind a log link.** When a rule refuses a request, the owner's log says "Ashish tried to read your calendar but was denied by your rule", and the word "rule" is a link. The page that link opens needs a design. At the least it shows when the rule was created and what it says. A plain page is built for now, at `/rules/<id>`. It shows the card's sentence, the words the owner typed, when the rule was created, and when it ended once it has ended. It says Active, or when the rule was revoked. An active rule has a Revoke button there. The page also lists the live grants the rule made. The same page opens from "by your rule" on a grant and from each rule in the rules lists.
```

Why: `hop-frontend/src/pages/RulePage.tsx:1`, `hop-frontend/src/router.tsx:84`. The links to it: the log line and "by your rule" (`hop-frontend/src/components/ui.tsx:116`), and each rule row (`hop-frontend/src/components/RuleRow.tsx:57`). The item stays open: the page still needs a design. One thing for that design: a rule whose end has passed still says Active, next to "ended" and the time (`hop-frontend/src/pages/RulePage.tsx:55`).

Status: proposed on 2026-12-14. Not applied.

## Round 2: decisions first (group C)

These came out of the same check. They are not proposals yet: each needs your decision before a line can be written.

| # | Where | What the check found | My pick |
|---|---|---|---|
| C1 | `00-overview.md`, a new decision | Zero trust between the asker and the owner is in no note | One decision line, after you answer the open question on the hop tool (`10-plan.md`, "Proposed next step") |
| C2 | `00-overview.md` decision 24 | The card hides the asker's words. The website's Activity page shows their first 200 characters when a row is opened, also for a request that still waits (`hop-backend/internal/app/access/service.go:303`, `hop-frontend/src/pages/Activity.tsx:124`). A request the server could not sort into one of the owner's resources never becomes an ask, and Home shows its words with no click (`hop-backend/internal/app/mcp/hop_send.go:183`, `hop-frontend/src/pages/Home.tsx:88`) | Hide them on the website until you approve |
| C3 | `00-overview.md` lines 24 and 91, `02-onboarding.md` line 23 | "Define a kind" on the Sharing page is live. The notes list custom resources as "Later". A grant can name such a kind, a rule cannot: `01-policy-addition.md` line 214 already says "Not custom kinds". The hop daemon runs none of them, so with the daemon a request for one fails with "scope not handled" even when it is let through | Keep the card, and say so in one line |
| C4 | `00-overview.md` lines 14 and 35, `03-grants.md` lines 9 and 23 | "Rules can be switched off" is true only as one server setting, `RULES_ENABLED`. An owner has no switch | Enough for Version 1. Say it in the notes |
| C5 | `02-onboarding.md` lines 8 and 12 | Of "Deleting or cancelling an event is refused", only deleting is a check in code, and only with the hop daemon's `claude-code` engine: the delete tool is never allowed. Cancelling is named nowhere in the code or in the agent's instructions. "Existing reminders are never removed" is only an instruction to the agent. The agent gets the same instruction for documents and notes, which lines 10 and 14 do not say. With the owner's own agent nothing is limited. Row 7 of "Open for Ashish after step 9" in `10-plan.md` is the same point | Say it as it is now. Real limits belong to the zero trust work |
| C6 | `02-onboarding.md` lines 11 to 15 | With the hop daemon's `claude-code` engine, reminder, notes and contacts are plain folders of files that the owner picks at `hop init`, like documents. They are not the Reminders, Notes or Contacts apps. With the `webhook` engine the owner's own agent decides what they are. The table says "address book" | Say it in the note |
| C7 | `02-onboarding.md` line 17 | The daemon does not tell the server what it shares. A request for a resource or a permission it does not run is still decided by a grant, a rule or the owner, then fails with "scope not handled". P62 says this as it is | A known gap. Fix it with onboarding |
| C8 | `00-overview.md` decision 3, `03-grants.md` line 10 | "A rule only does what the owner could do by hand: approve a request, reject a request, or revoke a grant." In Version 1 no rule revokes a grant: that is decision 12, marked version 2 | Drop "or revoke a grant" until Version 2 |

## Round 2: found and left alone

The check also found these. No change is proposed for them.

- `01-policy-addition.md` lines 33, 46 and 96: the note writes `Left over`, and the code names the field `left_over`. The note uses reading names for the fields.
- `01-policy-addition.md` line 20: the intents are written by hand in the LLM's instructions. Only two tests read them from the definitions file. One of them checks that the instructions name each intent.
- `01-policy-addition.md` line 41: both moments are kept to the minute. An empty `From` becomes the moment of Accept, to the second.
- `01-policy-addition.md` line 77: the app sends its time. The server keeps only its UTC offset, not a time zone name, and uses its own clock.
- `01-policy-addition.md` line 194, `03-grants.md` line 40: "as today" is still true.
- `01-policy-addition.md` line 205: "The tools, the checks and the save all read or write Hop's database" is a little too wide. Two tools and the checks also read the definitions file, which is code. And the attacher answers grant requests in the hop tool's own path, not in the rule flow. P60 changes only the sentence about the policy service.
- `00-overview.md` decision 15: a deny on read also answers a write request. `01-policy-addition.md` and `03-grants.md` already say it.
- `00-overview.md` decision 23: one finding said a request from a stranger is refused with no LLM call. That is wrong: the first LLM call finds the recipient. The note is right as it is.
- `03-grants.md` line 25: asking again after a rejection makes a new ask and a new prompt. That follows from line 40 already. You said on 2026-12-02 that it is fine.
- The version 2 idea of 2026-12-02, that the owner adds words to a request, stays in `TODO.md`.
