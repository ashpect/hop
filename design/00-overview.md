# Hop policy, Version 1: overview

Last Modified :  2026-12-15.<br>

For more details, read : 
- `01-policy-addition.md`: how an owner creates a rule
- `02-resources.md`: resource and actions on a resource, custom resources and proposal
- `03-client-execution.md`: how a resource defined is executed
- `04-grants.md`: how someone gets access, and how each request is decided
- `05-onboarding.md`: how a person onboards the flow
- `06-flow-diagram.md`: the four parts, the request flow and the connection flow as drawings
- `hop-design.md`: design specification for hop for ai agents
- The canvas "hop · the app": the screens of the owner's app, as designed


## The product in four lines

- **A grant** is the only thing that lets a request through. This is classic Hop: someone asks, the owner gets a notification and approves, and that makes a grant for a time.
- **A rule** is the owner's answer given in advance, so they do not have to click every time: this person, this resource, this action, allow or deny, for this time span. Rules can be switched off and Hop still works.
- **Creating a rule:** the owner types it in plain English. Hop asks if something is unclear, shows a card in fixed wording, and the owner clicks Accept. Nothing is saved without that click.
- **Each request:** a live grant → it goes through: the server sends it to the device that holds the resource, and the result goes back. No grant → a grant is requested, and the newest rule that covers the moment answers for the owner: allow → a grant is made, deny → refused and logged. No rule → the request waits and the owner is asked, in the app and in a notification. If the owner allows, a grant is made and the request goes through. If the owner denies, it is logged and denied. Allow and Deny never create a rule.

## Version 1 scope

| In Version 1 | Later |
|---|---|
| Rules about one named person, no sense of rules on groups yet | Rules for groups. Sets defined can be everyone, friends, group etc or can be created. A group rule is a rule applied to many people.|
| Policies written till fixed time. Eg : "Allow/deny till xyz time and date" | Repeating hours ("every night"), and other general recurring rules and with them daylight saving |
| The server takes any resource with any actions, files and custom alike, through the same endpoints | |
| Hop's own client: files and folders, run boxed; custom resources that Claude Code sets up on the same Mac, each action one call of one tool, run scoped | Custom resources from other agents, and open runs with the whole agent |
| The Mac app, with Claude Code as the agent | Other systems. The other agents. A phone, first as a place to allow and deny |

## Decisions

**How access works**

1. Only a grant lets a request through. A request from a connection first looks for a live grant, and when one exists no rule is looked at. If the request carries free text, which is the question of an ask or the instruction of a write, a prompt-injection screen checks that text first. The owner's request on their own resource needs no grant.
2. With no grant, a grant is requested. A rule that covers the moment answers for the owner. With no rule, the owner is asked, as in classic Hop: Allow makes a grant, and Deny refuses the request and logs it.
3. A rule only does what the owner could do by hand: approve a request, reject a request, or revoke a grant. With rules switched off, Hop works as before.

**What a request is**

29. A request is what a connection's agent sends when it wants something done. It names a resource, an action on it, and what that action needs (a question for ask, an instruction for write, parameters for a custom action). It also says for how long the asker wants access: once, a time span, or no end. That period is used only when a grant has to be requested.
30. The asker's agent builds the request from what the owner offers: the resources that have an action switched on, and only those actions. It never learns which device or which agent holds a resource.
31. The server keeps every request. With no grant it runs nowhere. Once a grant covers it, the server sends it to the device that holds the resource, that device runs it, and the result goes back to the asker. If the asker's agent was already told to wait, Hop pushes the result to it, where the agent has a way to be reached (to be tried: channels in Claude Code). Where the agent has no such way, it gets the result the next time it sends the request.
32. The owner is asked only when a grant is requested and no rule answers. The owner sees it as one sentence that Hop writes from its parts: "Dev Mehta's agent is requesting to read project-atlas for 1 hour". With it: the device that holds the resource, when it was asked, and the question if it is an ask. The buttons are Allow, Deny and Set a rule. Allow gives a grant for exactly the period that was asked.

**What a grant is**

33. A grant lets one person do one action on one resource for a time. Read, ask and write are separate grants. A grant on ask does not let a read through.
34. A grant is requested only when the person holds none for that resource and action. It is requested for the time period the asker names: once, a time span, or no end. If the owner or a rule allows it, the grant is made for that period. While it lasts, every request from that person for that action goes through on it, and no new grant is made. A request is only the asking. A grant made by a rule never runs past the rule's end, and no grant runs into a time where a deny rule answers (decisions 10 and 11). Once is a grant too: it lets one run through and is used up.
35. A grant ends when its time runs out, when the owner revokes it, when the rule that made it is revoked, when a deny rule covers it, or when the connection is removed.
36. The owner sees every live grant with the time left and Revoke: under "Open now" on Home, on the person's page, and under "Shared with" on the resource.

**What a rule is**

4. A rule names one person and uses a one-off time span. "Never" and "always" are a rule with no end: the preset says `forever`, and the stored row has an empty end time.

**Creating a rule**

5. An LLM reads the sentence. There is no hand-written grammar.
6. The app sends the owner's current time with each message. Times are stored in UTC.
7. If any part of a sentence cannot be put into a rule, Hop asks. It never saves a rule with a part left out.
8. A sentence that can never become a rule gets "Sorry, I can't do that yet".
9. A sentence that needs two rules shows both on one card, and one Accept saves both or neither.

**Rules and grants**

10. An allow rule gives nobody access by itself. When the person holds no grant and sends a request, a grant is requested for the time period the asker names. The rule approves, and the grant is made for that period, and never past the rule's end. Example: the rule allows for 24 hours and the asker asks for one hour, so the grant is for one hour. While that grant lasts, the person's further requests go through on it, and no new grant is made. Revoking the rule revokes the grants it made (decision 14).
11. A grant never runs into a time where a deny rule answers. A new grant ends where such a deny starts. This is checked when a grant is made, and when a rule is added: a new deny rule revokes or cuts the grants for its time period (decision 12). When a grant exists, no rule is checked: the request goes through.
12. Saving a deny rule revokes the grants it covers that the person already holds. If the deny starts later, the grant is cut to end at that moment. The card shows this before saving.
13. After a timed block ends, the old grant does not come back. The person asks again. 
14. Revoking a rule also revokes the grants that rule made. A rule is always allow or deny, so revoking is the only way back to being asked each time.

**When rules overlap**

15. The newest rule wins. Where two rules about the same person, resource and action overlap, the one accepted later answers for the time it covers.
16. When a new rule changes what an older rule answers, Hop shows both on the card, and the owner confirms before saving. This holds both ways: an allow over a deny, and a deny over an allow. Example: an allow rule exists from 4 to 8, and the owner now asks for a deny from 7 to 10, for the same person, resource and action. The card says that from 7 the deny answers, not the allow. The older rule is not changed. By decision 15 it still answers from 4 to 7.

**Storage**

17. Every confirmed rule is stored as its own row. A row is never edited, split, merged or deleted, only revoked.
18. Rules and grants are stored separately and shown as separate lists. Each grant records how it was made: approved by the owner, or by a rule.

**What people see**

19. A blocked person sees "Denied by the owner", with no rule text. While a request waits, they see "Access request not approved yet".
20. When a rule refuses a request, the owner's log says "Your rule denied Sana Kapoor read on project-atlas". The words "Your rule" open the rule: when it was created and what it says.
21. "Open now" on Home lists grants only. Someone with an allow rule appears there after they first ask.
22. The rules list shows each rule in the card's fixed wording, which is the combiner's sentence, and not the sentence the owner typed. Both sentences are stored with the rule.

**Where things run**

23. Rules are created, saved and checked in Hop Main. Creating a rule needs the LLM. Answering a grant request with a rule adds no LLM call. A request names its resource and action itself, so no parser reads it. Only free text in a request, the question of an ask or the instruction of a write, is screened, and that screen uses the LLM. The policy service is not used for rules.
24. The client on a device checks no rules. Every access check and every decision is the server's. Before a run the client checks only that the request fits what this device registered and switched on. The client runs the requests the server hands it, and the server hands it a request only when a grant exists or the request is the owner's own, and only for a resource on that device. A request that waits for the owner shows on every device of the owner, in Requests and as a notification with Allow and Deny. Any of them can answer.
25. Every place that shows a grant the owner gave has Revoke, such as "Open now" on Home, the person's page, and "Shared with" on the resource. "Revoke everything" on a person's page ends that person's access: every grant they hold, and every allow rule about them. Deny rules about them stay. Rules have Revoke in the rules list.

**Creating a rule, continued**

26. Creating a rule is a normal conversation. The LLM sends the rule to the combiner only when every part fits. After an Edit it asks what to change, and an answer may change any part of the rule. The card is the check.

**Connections**

27. Only a connection can ask for access. A request from anyone else is refused at once with "You are not connected to this person", and the owner is not asked. Connecting works like social media: search a username, ask to connect, and the other person accepts.
28. Removing a connection revokes the grants each of the two holds on the other, and each one's rules about the other. Requests still waiting between the two are denied, in both directions.

**Resources and devices**

37. To the server a resource is a name and a list of actions, whatever it is. A file or a folder in the hop folder has three: read, ask and write. A custom resource has the actions its agent defined. Every action starts switched on, which only makes it requestable: nothing runs without a grant. When the owner adds a custom resource, the actions they did not pick start switched off. Switching one off hides it from other people.
38. A resource lives on one device, and its requests run there. Any device of the owner can answer a request. When the device that holds the resource cannot be reached, nothing runs, and the asker is told so. The asker's agent sends the request again later.
39. Ask sends back only an answer, and the file never leaves. With a grant on ask, questions are answered without asking the owner each time. Each person has a weekly budget of questions, and every question and answer is in the owner's Activity.
40. A device joins when the owner installs Hop on it and signs in. That sets it up. A device may hold no resources and be used only to allow and deny.
41. The server takes files and custom resources from Version 1, through the same endpoints. Hop's own client runs files and folders, boxed, and custom resources that Claude Code proposes and the owner approves: each action one call of one tool, run scoped. Open runs with the whole agent come later.

## Who does what, so the parts can be swapped

Hop has four parts: the owner's agent, the client, the UI for the client, and the server. The asker's agent talks to the server only, over MCP. The server stays the same whatever the client is. Anyone can write a client, as long as it keeps the duties below.

| Part | Where | Does | Never |
|---|---|---|---|
| Server | Hop Main | Keeps accounts, connections, devices, requests, grants and rules, and what others may see of each resource. Decides every request. Runs the rule conversation. Sends an allowed request to the device that holds the resource, and the result back to the asker. Tells every client of a person what waits on them | Runs an action. Holds a file path, or the prompt of an action |
| Client | Each device of the owner | Signs the owner in. Registers the device as `hop@username-devicename`. Makes the hop folder. Runs the requests the server sends it, on this device's resources. Sends the result back | Decides who may do what. Runs an action that is switched off or is not on this device |
| UI for the client | Each device of the owner | The app: Home, Requests, Resources, People, Rules, Activity, Devices. An answer given on one device counts on all | Decides anything by itself |
| Owner's agent | The owner's device | Does the thinking in a run when the client invokes it. Sends the owner's own requests to other people. Proposes custom resources on its own device, through hop-device | Switches an action on, or approves its own proposal. Only the owner does that |
| Asker's agent | The asker's machine | Reads what a connection offers, sends requests, gets results | Learns which device or agent holds a resource |

The server takes any resource with any actions. Which kinds a client can define and run is the client's own matter. Hop's own client starts with files and folders, boxed.

The full contract is in `03-client-execution.md`.