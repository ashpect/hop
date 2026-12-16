# Grants

Last Modified : 2026-12-15. Rewritten for resources, actions and devices, and in line with the decisions in `00-overview.md` as answered on that day. The few points still to decide are at the end, each with a proposed answer.

Only a grant lets a request through. A rule never does that directly: it answers grant requests for the owner. Rules are described in `01-policy-addition.md`. The same flow as a picture is in `06-flow-diagram.md`.

Requests, grants and rules are the same for every resource. The server does not tell a file from a custom resource. The examples here use files and folders, because that is what Hop's own client runs in Version 1.

## How to think about it

- **Classic Hop:** a request checks for a grant. If the person has none, a grant is requested. The owner is asked, and allows or denies. Allowing makes a grant for a time. Requests then succeed until it ends.
- **Rules:** the owner may not want to click every time for the same person. A rule is their answer given in advance. It automates the owner's part and nothing else.
- **Rules can be switched off.** Hop then works exactly as classic Hop, which is why rules and grants are kept separate.
- **A rule only does what the owner could do by hand:** approve a request, reject a request, or revoke a grant.

Later, groups build on this: a group rule is a rule applied to many people.

## A request and a grant are two things

- **A request is only the asking.** A connection's agent sends it when it wants something done.
- **A grant is the access.** One person, one action, one resource, for a time.
- **They are not one to one.** If the person already holds a live grant for that resource and action, the request goes through on it, and no new grant is made. One grant serves every request while it lasts.
- **A grant is requested only when there is none.** It is requested for a time period, and the asker names that period.

## What a request is

| Part | Example |
|---|---|
| Who it is from | Dev Mehta (dev) |
| Whose resource | Maya's |
| The resource | project-atlas |
| The action | read |
| What the action needs | Nothing for read. A question for ask. An instruction for write. Parameters for a custom action |
| The period the asker wants | Once, a time span such as 1 hour, or no end. It is used only when a grant has to be requested |

- The asker's agent builds the request from what the owner offers: the resources that have an action switched on, and only those actions (`02-resources.md`). It never names a device, a path or an agent.
- The request comes to the server, and the server keeps it.
- No LLM parses a request. It already names its resource and action. Only its free text, the question of an ask or the instruction of a write, is screened (`00-overview.md`, decision 23).

## What the owner is asked

The owner is asked only when a grant is requested and no rule answers.

- The owner sees one sentence: "Dev Mehta's agent is requesting to read project-atlas for 1 hour". Under it: which device holds the resource and when it was sent, as in "Home server · asked 2m ago". For an ask, the question is shown in quotes.
- Hop's code puts that sentence together from the parts of the request. A model does not word it.
- The buttons are Allow, Deny and Set a rule. Allow gives a grant for exactly the period that was asked.

## How each request is decided

Three checks come before anything else:

- **Only a connection can send a request.** One from anyone else is refused at once with "You are not connected to this person", and the owner is not asked. A request for your own resources needs no connection and no grant.
- **The action must be switched on.** A request for an action that is off is refused, and the owner is not asked.
- **Free text is screened.** The question of an ask, or the instruction of a write, passes a prompt-injection screen first. A clear attempt is refused, and the owner is not asked.

Then:

1. **The person holds a live grant** on that resource and action → the request goes through. Rules are not looked at, and no new grant is made.
2. **No grant** → a grant is requested, for the period the asker named.
   - **A rule covers this moment** → the newest one answers for the owner, and the owner is not asked.
     - Allow: a grant is made, and the request goes through.
     - Deny: the request is refused and logged. The owner's log says "Your rule denied Sana Kapoor read on project-atlas", and the words "Your rule" open the rule.
   - **No rule covers it, or rules are off** → the request waits, and the owner is asked. It shows in Requests, on Home, on the person's page, and in the notification on every device.
     - Allow: a grant is made for the period that was asked, and the request goes through.
     - Deny: the request is refused and logged.
     - Set a rule: this opens the rule screen and puts a short sentence about the request into the chat box. The click sets no rule. It is a shortcut (`01-policy-addition.md`).
     - Allow and Deny never create a rule.
3. **Then it runs.** The server sends it to the device that holds the resource. The device runs the action and the result goes back to the asker (`03-client-execution.md`).

"Covers this moment" means the same person, resource and action, with the current time inside the rule's time span. A deny rule on read also covers a write request, because blocking read blocks write. It does not cover an ask.

## While a request waits, and after

- While it waits, the asker's agent is told "Access request not approved yet." It does not hang. The server keeps the request, and nothing runs.
- When the owner allows it, the request runs by itself. The asker does not have to send it again to make it run.
- **The result is pushed to the asker's agent,** where the agent has a way to be reached. To be tried: channels in Claude Code.
- Where the agent has no such way, it gets the result of that run the next time it sends the request (open point 1).

## How long a grant lasts

The asker names the period. The owner's button repeats it: "Allow 1 hour", "Allow once".

| The asker names | The owner clicks Allow | An allow rule answers |
|---|---|---|
| Once | A grant for one run | A grant for one run |
| A time span, such as 1 hour | A grant for that time | A grant for that time, and never past the rule's end |
| No end | A grant with no end | A grant until the rule ends. No end if the rule has none |

- **Once is also a grant.** It is made, it lets one run through, and it is used up. It is recorded like any other grant.
- **While a grant lasts, every request from that person for that action goes through on it.** No new grant is made, whatever period a later request names. A person who holds read for one hour and wants it for longer sends a request again when the hour is over.
- The owner cannot change the period on the card. For a longer time or a lasting block, the owner sets a rule.
- **A grant never runs into a time where a deny rule answers.** A new grant ends where such a deny starts. A new deny rule revokes or cuts the grants that already exist for its time period. When a grant exists, no rule is checked: the request goes through.

## How a grant is made

| | Approved by the owner | Made by a rule |
|---|---|---|
| How it starts | The person holds no grant and sends a request, no rule covers it, and the owner clicks Allow in the app or on the notification | The person holds no grant and sends a request, and an allow rule answers for the owner |
| How long it lasts | The period the asker named, and never into a deny rule's time | The period the asker named, never past the rule's end, and never into a deny rule's time |
| How the app shows it | "You allowed Priya Nair to get ride status on Uber" | "Your rule allowed Aditya Rao to read event titles on Calendar". On the person's page the grant carries "by Your rule", which opens the rule |

- An allow rule gives nobody access by itself. A grant is made when the person sends a request and holds no grant.
- A grant is one per person, resource and action. Each grant records how it was made.
- A grant on one action is not a grant on another. Holding ask on a file does not give read.
- Each request is kept, marked waiting, allowed or denied. While a request waits, the same request sent again by the same person joins it and is not kept twice.

## Grants on ask

- With a grant on ask, the person's questions are answered without asking the owner each time (`00-overview.md`, decision 39).
- Each person has a weekly budget of questions. A question past the budget is refused until the week turns.
- Each question is run on the file inside a box, and only the answer goes back.
- Every question and answer is kept in the owner's Activity. The app shows the count, "4th of 10 questions this week", and the line "The file itself never left."

## What the owner sees

| Where | What it shows |
|---|---|
| Home | "Waiting on you": what the owner has to answer. "Open now": every live grant, the soonest to end first, each with Revoke |
| Requests | "From people", "From your agents", and "Answered today" |
| The notification | What waits on the owner, each with Allow and Deny |
| People | For each connection: what they hold now, what waits on the owner, and when they last sent a request |
| A person's page | "Waiting on you", "What Ashish holds on you", "What you hold of Ashish", "Hops", and "Your rules for Ashish" |
| A resource's page | "Shared with": who holds which action, and for how long |
| Rules | The answers given in advance: active rules, ended rules, and "Lately", what the rules did |
| Activity | "Hop in": what was requested of the owner. "Hop out": what the owner's agents requested of others |

- "Open now" lists grants only. Someone with an allow rule appears there after they first send a request and the rule approves.
- Grants and rules are shown as separate lists, as the two are stored.
- "What you hold of Ashish" has no Revoke. Those grants are his to revoke.
- A request that did not go through shows in Activity with what the asker was told, and "Nothing ran and nothing went back."
- "From your agents" is for an agent's proposal to add or change a custom resource. That is the client side of custom resources, which comes later (`02-resources.md`). With Hop's own client in Version 1 the list stays empty.

## What the person asking sees

| Situation | Their agent is told |
|---|---|
| Allowed | The result |
| Waiting for the owner | "Access request not approved yet." |
| A deny rule answered | "Denied by the owner." No rule text |
| The owner clicked Deny | "Denied by the owner." |
| They are not the owner's connection | "You are not connected to this person." |
| The device that holds the resource cannot be reached | That the owner's device cannot be reached. The agent sends the request again later |

The person never learns whether a rule or the owner answered.

## Rules and grants that already exist

- **An allow rule gives nobody access by itself.** It answers the next time a grant is requested.
- **Saving a deny rule revokes the grants it covers** that the person already holds. If the deny starts later, the grant is cut to end at that moment. Hop shows this on the card before the owner accepts: the grant that ends, and the time it had left.
- **After a timed block ends, the old grant does not come back.** The person sends a request again.
- **Revoking a rule also revokes the grants that rule made.** The owner may have forgotten the rule, sees in Activity that someone used it, and revokes it. That access ends at once. The app says so: "Revoked. Aditya's grant on Calendar ended with it."
- **A new allow rule changes no grant.**
- A rule change does not stop a request that is already running. It finishes. What a new rule does to a request that waits is open point 3.

## When rules overlap

- **The newest rule wins.** Where two rules about the same person, resource and action overlap, the one said later answers. The older one still answers for the rest of its time. `01-policy-addition.md` has the example.
- **The older rule is never changed.** The card says in words what changes: from when the new rule answers, and not the older one.
- **Hop asks first.** Before a new rule changes what an older rule answers, Hop shows both on the card and the owner confirms. This holds both ways: an allow over a deny, and a deny over an allow (`00-overview.md`, decision 16).
- When a rule ends or is revoked, an older rule answers again if one still covers the moment. Otherwise the owner is asked.

## Revoking

- **A grant:** Revoke, on Home, on the person's page, on the resource's page, in "Answered today", or on an exchange in Activity. The person's next request finds no grant, so a grant is requested again. The newest rule that covers the moment answers, and with no rule the owner is asked. To stop access that a rule gives, the owner revokes the rule.
- **A rule:** a rule is always allow or deny, so no new rule can take the owner back to being asked each time. Revoking does. The rule stops answering and stays as history, and the grants it made are revoked with it. The app says what follows: "Dev's requests will come to you again."
- **Revoke everything,** on a person's page: it ends that person's access. Every grant they hold is revoked, and every allow rule about them. Deny rules about them stay.
- **Removing a connection** revokes the grants each of the two holds on the other, and each one's rules about the other. Requests still waiting between the two are denied, in both directions.

## Devices

- Any device of the owner can be used to allow or deny. The run happens on the device that holds the resource.
- The card names that device: "Home server · asked 2m ago".
- **When that device cannot be reached, nothing runs.** The asker is told so, and their agent sends the request again later (`00-overview.md`, decision 38). A grant that was made stays.
- A device that is offline, or halted with its "Answer requests" switch, cannot be reached.

## Examples

Maya is the owner. project-atlas is a folder on her Home server. The other files are on her MacBook.

| Situation | Request | Result |
|---|---|---|
| No rule about Dev, and no grant | Dev's agent requests read on project-atlas, and names 1 hour as the period | A grant is requested for 1 hour. Maya is asked |
| Maya clicks Allow 1 hour | | Dev gets a grant for one hour. The request runs on the Home server and the folder goes back |
| The same grant, 30 minutes later | Dev requests read again, this time naming no end | Goes through on the grant. No new grant is made, and Maya is not asked |
| Two hours after the grant was made | Dev requests read again | The grant has ended. A grant is requested, and Maya is asked again |
| No rule about Priya, and no grant | Priya's agent requests read on resume-2026.pdf, once | Maya clicks Allow once. A grant for one run is made and used up. The next request finds no grant, and Maya is asked again |
| Rule: Aditya can read design-drafts until 6 PM today | Aditya requests read at 5 PM, and names 2 hours | The rule approves. Aditya gets a grant until 6 PM |
| The same rule | Aditya requests read at 7 PM | The rule has ended. Maya is asked |
| Rule: Sana cannot read or write project-atlas, with no end | Sana requests read | Refused with "Denied by the owner." Logged |
| Maya said "deny Dev read on project-atlas until 1 PM". After that she said "allow Dev read on project-atlas until 11 AM", and confirmed it on the card | Dev requests read at 10:30 AM, and names 2 hours | The newer rule approves. Grant until 11 AM |
| The same two rules | Dev requests read at 11:30 AM | The older rule answers. Refused, logged |
| Ashish holds ask on client-notes.md with 6 days left | His agent sends "What is client A's timeline?" | Runs in a box. Only the answer goes back. Logged as the 4th of 10 questions this week |
| The same grant. Maya says "don't let Ashish ask about my client notes for 3 hours" | | The card says the rule ends Ashish's grant now. On Accept the grant is revoked |
| Three hours later | Ashish sends a question | The block has ended and the old grant does not come back. Maya is asked |
| Maya revokes the "deny Sana" rule | Sana requests read on project-atlas | Maya is asked |
| Maya revokes the "allow Aditya" rule at 5:30 PM | Aditya requests read at 5:45 PM | His grant ended with the rule. Maya is asked |
| The Home server is switched off. Dev holds no grant | Dev requests read on project-atlas, and Maya clicks Allow on her MacBook | The grant is made. Nothing runs. Dev's agent is told the device cannot be reached, and sends the request again later |
| Someone who is not Maya's connection sends a request | | "You are not connected to this person." Maya is not asked |

## Not in Version 1

- A notification when someone is refused. For now it is a line in the log.
- Access that repeats ("every night"), and access for a group or for everyone.
- Changing the period on the card. The card allows what was asked, or the owner sets a rule.
- Running a custom action in Hop's own client. The server already takes custom resources, and decides requests for them like any other.

## Open points

Each has a proposed answer.

1. **No push, so the agent gets the result with its next request.** You said the push is the aim, and this is the fallback. Proposed: the result of the request that already ran is handed over, and the action is not run a second time.
2. **How long a request waits.** Proposed: 24 hours. Then it lapses, and it is logged as lapsed, not as denied.
3. **A rule accepted while a request waits.** Proposed: the new rule answers the waiting request at once.
4. **Sentences for the asker's agent** in four cases. Proposed: "The question was refused." when the screen refuses. "No questions left this week." past the budget. "The owner's device cannot be reached right now." for the device. "The request could not be completed." for a run that failed.
5. **Edit on a saved rule.** The canvas has Edit beside each rule on a person's page, and decision 17 says a saved rule is never edited. Proposed: Edit saves a new rule and revokes the old one in one step.
6. **An action switched off, or a resource that goes away, while people hold grants on it** (`02-resources.md`, open points 3 and 4).
