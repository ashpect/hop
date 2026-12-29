# Resources

Last Modified : 2026-12-15. Drafted from the design conversation, the app canvas and the handwritten pages. Points still to decide are at the end, each with a proposed answer.

The short version of the whole product is in `00-overview.md`. How an action is run on a device is in `03-client-execution.md`. Who may use a resource is in `04-grants.md`.

## The idea

- People share things, not tools. "My project folder" or "my calendar", not "the bash tool". So the unit in Hop is a **resource**.
- A resource has **actions**: the named things another person may request on it. A file has read, ask and write. A cab app can have "get ride status" and "book a cab".
- Every request, grant and rule names the same three things: a person, a resource and an action.
- A resource has two halves. The **server half** says what the resource is and what may be done with it. The **device half** never leaves the device: where the resource lives and how an action is run.
- Three steps stand between a thing and another person. Nothing is a resource until the owner adds it. What the owner adds can be requested by their connections, unless the owner switches the action off. Nothing is given until a grant exists.

## Words used here

- **Resource:** one thing the owner can share: a file, a folder, or something an agent set up, such as a calendar.
- **Action:** one named thing that can be done on a resource. The first notes called this a permission. "Tool" is not used, because a tool is what an agent uses inside itself.
- **Ask:** in these notes, ask is the name of one action on a file. When a person's agent wants something, that is called a request, to keep the two apart.
- **Server half:** what the server holds about a resource: its name, what kind of thing it is, its actions and their switches, and which device it lives on. Other people see only a part of this.
- **Device half:** what stays on the device: the path of a file, the prompt of an action, how it is run.
- **Hop folder:** the folder the client makes on a device. Whatever is put in it becomes a resource.
- **Device:** a computer the owner signed in to Hop on. A resource lives on one device. A phone comes later.
- **Boxed, scoped, open:** the ways an action runs. Boxed runs on a copy inside a throwaway box. Scoped makes exactly one call of one tool, with arguments hop fills, and nothing else. Open runs with the owner's agent, later.
- **Proposal:** an agent's draft of a new resource, or of a change to one, waiting for the owner's yes.

## What a resource is

- One thing the owner can share. It lives on one of the owner's devices.
- It has a name, a kind, and a list of actions.
- It is stored with an English identifier, such as `client-notes.md`. Rules and requests use that identifier.
- The owner sees one list of resources across all devices, grouped by device.

| Kind | How it becomes a resource | Its actions | How its actions run |
|---|---|---|---|
| File | The owner puts it in the hop folder | read, ask, write | Boxed |
| Folder | The owner puts it in the hop folder | read, ask, write | Boxed |
| Custom | Claude Code proposes it on the device that will run it, and the owner approves it on any device or the web | Whatever the agent defined | Scoped |

**To the server a resource is a name and a list of actions.** It does not tell a file from something an agent set up. Requests, grants and rules work the same on both. So the server takes custom resources from Version 1, through the same endpoints as files.

**What Version 1 leaves out is on the client.** Hop's own client runs files and folders boxed, and custom resources that Claude Code sets up, scoped. Custom resources from other agents, and open runs, come later.

## Actions

An action has a name, what it needs from the asker, what comes back, and how it runs.

The three actions of a file or a folder:

| Action | The asker sends | What goes back | Changes anything |
|---|---|---|---|
| read | Nothing | The file itself, to keep | No |
| ask | A question | Only an answer. The file itself never leaves | No |
| write | An instruction | A new version is saved. The owner's version is never touched | Only a new version |

- **Ask is read plus thinking.** Inside the box the file is read and the question is answered from it. Only the answer leaves. So ask needs the file for the run, but the asker never gets the file.
- **Read and ask are separate actions with separate grants.** The owner can say no to "read my client notes" and still say yes to "what is client A's timeline?". Plain file sharing cannot do this.
- **A grant on ask covers many questions.** With it, questions are answered without asking the owner each time (`00-overview.md`, decision 39).
- **Ask is a slow read.** With enough questions a person can rebuild most of a file. So each person has a weekly budget of questions, and every question and answer is kept in the owner's Activity. The log shows the count: "4th of 10 questions this week".
- **The question is free text, and so is the instruction of a write.** These are where a stranger's words reach a model. A prompt-injection screen checks them before a run (`00-overview.md`, decision 1).
- **Write never overwrites.** The run works on a copy. The result is saved as a new version next to the owner's, so a bad write leaves the owner's version as it was.
- **An action never promises what the model will say.** Hop controls what data a run can reach and what it can change. It cannot enforce "summarize but do not reveal". If someone holds read, assume they have the whole file.

## How an action runs: boxed and open

This is the short version. `03-client-execution.md` has the whole of it.

| | Boxed | Scoped | Open (client side, later) |
|---|---|---|---|
| Used for | Files and folders: read, ask, write | Custom resources that Claude Code set up | Custom resources |
| How it runs | For ask and write, the device makes a throwaway box that holds a copy of that one resource and nothing else, with no network. The run happens there, and the box is destroyed after. A read runs nothing: the device hands back a copy | The device starts the agent with one MCP server and one tool, fills the call's arguments itself from the asker's values, and lets only that call through, once. The agent writes the stated fields from what the call gave back | The device hands the prompt the owner approved to the agent that set the resource up. The agent runs it |
| What the run can reach | Only the copy | One call of one tool | Whatever that agent can reach |
| What holds it in | The box itself | The exact call the owner approved, hop's check of the call, typed parameters with limits, and the stated fields | The approved prompt, typed parameters and a stated response |

- A boxed run is safe by how it is built. Whatever the request says, there is nothing else in the box to reach.
- An open run is as safe as its prompt and its agent. A calendar or a cab app is a live account, and it cannot be copied into a box.
- The device and the server use three messages for all of this: the device registers what it has, the server sends one allowed request to execute, and the device sends the result. They are the same for both kinds.
- The asker never learns which of them ran.

## On and off

- Every action has a switch. Every switch starts on, so connections can see it and ask. Putting a folder in the hop folder still shares nothing: only a grant does.
- **A switch says what can be requested. It does not say who.** Who gets it is decided by grants and rules (`04-grants.md`).
- The app says it in these words: "Nobody yet. Switching an action on only makes it requestable."

| What the owner sees | What it means |
|---|---|
| Off | The action cannot be requested |
| Can be requested | The action is on. Nobody holds a grant on it right now |
| Actively shared | The action is on, and at least one person holds a grant on it |
| Off until you approve it | For custom actions: an agent changed the action's prompt. It stays off until the owner approves the new prompt |

A resource with every action off shows "Nothing is accessible" and sits under the Off filter of the list.

## The two halves

The server half of a file. This is an example of the shape, and the field names are not decided:

```
{
  "resource": "client-notes.md",
  "kind":     "file, 14 KB",
  "device":   "hop@maya-macbook",
  "actions": [
    { "action": "read",  "on": false },
    { "action": "ask",   "on": true,  "needs": "a question",     "returns": "an answer in plain text" },
    { "action": "write", "on": false, "needs": "an instruction", "returns": "a new version is saved" }
  ]
}
```

The device half:

```
{
  "resource": "client-notes.md",
  "path":     "where the file sits in the hop folder",
  "runs":     "boxed"
}
```

The server half of a custom resource has the same shape. Only the actions differ:

```
{
  "resource": "Uber",
  "kind":     "custom, set up by Hermes",
  "device":   "hop@maya-macbook",
  "actions": [
    { "action": "get ride status", "on": true,  "needs": "nothing",                                         "returns": "status: one line of text. eta: minutes" },
    { "action": "book a cab",      "on": false, "needs": "pickup, drop: each one of Home, Office, Airport", "returns": "fare: an amount. driver: a name. eta: minutes" }
  ]
}
```

Its prompts are in the device half and never reach the server.

- The app says the same on a resource's page: "Its path stays on this device." For a custom resource: "Prompts stay on this device."
- The server half is what lets the owner see one list on every device, also while the device that holds a resource is offline.

## What other people see

A connection's agent can read what the owner offers: every resource that has an action switched on, and only those actions (`00-overview.md`, decision 30). It gets one line for each action that is on:

| Resource | Action | Needs | Gives back |
|---|---|---|---|
| client-notes.md | ask | A question | An answer in text |
| Calendar (custom) | find a free slot | day: a date. length: one of 15, 30 or 60 minutes | slots: a list of start and end times |
| Uber (custom) | get ride status | Nothing | status: one line of text. eta: minutes |

What it never sees:

- An action that is off. Read and write on client-notes.md are off, so they do not appear above.
- Which device holds the resource, which agent serves it, and whether a run is boxed, scoped or open.
- The path of a file, or the prompt of an action.
- The contents, the size, or a preview.
- Who answered. A refusal says "Denied by the owner." whether a rule or the owner refused.

The app tells the owner the same thing at the top of the list: "Others see only what a resource is and what they may do with it."

## Files and folders: the hop folder

- At init the client makes one folder on the device, the hop folder. Your page puts it on the desktop (open point 9).
- Anything put into it becomes a resource with three actions: read, write and ask. All three start on.
- Each item at the top of the hop folder is one resource. **A folder is one thing. Whatever is inside comes with it.** This fits a code project: the whole repo is one resource.
- For different settings on a sub-folder, make it its own item at the top of the hop folder.
- The app shows it under its device, with what it is: "File · 14 KB" or "Folder · 128 files".
- The list starts on what is switched on, shows four files per device, and has "Show all" and a search. Most things in the hop folder stay off.

## A resource's page

Clicking a resource opens its page. It has three parts:

| Part | What it shows |
|---|---|
| What others may do | Each action with its switch and one line on what it does |
| Shared with | Each person who holds an action, how long is left, and Revoke. With nobody: "Nobody yet. Switching an action on only makes it requestable." |
| Lately | The last things that happened on this resource |

## Custom resources

Some things cannot be put in a folder: a calendar, a cab app, reminders. They are live accounts that an agent already knows how to use.

The server's part of this is in Version 1: it holds a custom resource's name, its actions, what each needs and what each gives back, and it decides requests for them like any other. The client's part, the draft and the run, is in Version 1 for Claude Code.

- In the design so far, a custom resource is set up by an agent the owner connected to Hop. The app shows who: "Set up by Claude Code".
- The agent defines the actions. They do not have to be read or write. "Find a free slot" is an action.
- **Narrow actions are the point.** The prompt of "Find a free slot" says "Never return titles". The owner can give that to many people and give "read event titles" to one.

Each action has four parts:

| Part | Example: Uber, "Book a cab" | Who sees it |
|---|---|---|
| Name | Book a cab | The owner and other people |
| Required parameters | pickup: one of Home, Office, Airport. drop: one of Home, Office, Airport | The owner and other people |
| Prompt | "Open Uber. Book a ride from {pickup} to {drop}. Stop at the confirmation screen and report the fare and driver." | The owner only: "Agent's internal prompt visible only to you". It stays on the device |
| What the agent responds with | fare: an amount. driver: a name. eta: minutes | The owner and other people |

- **Parameters are typed and limited:** a date, a number, or one of a short list. No free text, so a value cannot carry instructions.
- **The `{placeholders}` in the prompt name which value goes where.** How the values are handed to the agent is open point 11.
- **The response has stated fields.** They say what kind of thing comes back. They cannot promise what the text in a field will say.
- In the app's example, "Book a cab" is written to stop at the confirmation screen and report. Whether every action that changes something must stop like this is open point 12.

More examples from the app:

| Resource | Action | Needs | Gives back |
|---|---|---|---|
| Calendar | Read event titles | day: a date | events: a list of title and time |
| Calendar | Find a free slot | day: a date. length: one of 15, 30 or 60 minutes | slots: a list of start and end times |
| Uber | Get ride status | Nothing | status: one line of text. eta: minutes |
| Reminders | See my reminders | day: a date | reminders: a list of titles |
| Reminders | Mark one as done | which: one of the reminders due today | result: done or not found |

## How an agent registers a resource: the proposal

Claude Code does it through hop-device on the device that will run it. Other agents come later.

The same four steps hold for a person and for an agent. That is why this is a protocol and not only a screen.

1. **Pick.** The owner tells their agent what to share: "share my calendar". Nothing is imported in bulk. A resource starts from the owner's wish.
2. **Draft.** The agent drafts the resource: its name, its actions, and for each action the prompt, the parameters and the response. It hands the draft to the client on its device.
3. **Confirm.** The owner reviews it in the app. The draft waits in Requests under "From your agents": "Claude Code is requesting to add Notion", with Approve and Review. Review opens the resource's page, where each action shows its prompt, its parameters and its response.
4. **Register.** The device keeps the device half and sends the server half to the server.

Rules that hold for every proposal:

- **The owner approves every action.** The card says in one line what each action does, and an owner who wants to can open the prompt under it. It stays a human step even when an agent drafts. In version 2 the client will show prompts where reading them is natural.
- **Any change needs approval again.** If the agent rewrites a prompt, the action goes off: "Hermes changed this prompt on 6 Dec. It stays off until you approve it." The request reads "Hermes is requesting to change Uber", and the page offers Approve and "See what changed".
- **Approved is not switched on.** After approval the actions exist, and their switches are still off.
- **The device only runs what is registered.** A request for an action that is not in the device's own list does nothing (`03-client-execution.md`).

## How rules and requests name a resource

- A rule's preset holds the resource's identifier and one of its actions (`01-policy-addition.md`). Example: `"Resource": "client-notes.md", "Action": "ask"`.
- The checks in `01-policy-addition.md` read the owner's list: the resource must be one of the owner's, and the action must be one that resource has.
- A rule may name an action that is switched off. Hop says so before the card, because nobody can request that action yet.
- A request carries the same two names, plus what the action needs: the question for ask, the instruction for write, the parameters of a custom action. It also names the period the asker wants, used only if a grant has to be requested (`00-overview.md`, decision 29).

## Resources and devices

- A resource lives on one device. A request for it can only run there.
- A device can hold no resources at all. It can still be used to allow and deny, and an agent connected on it can still send the owner's own requests.
- When a device is offline or halted, its resources stay in the list. A request for one of them does not run, and the asker is told the device cannot be reached (`00-overview.md`, decision 38).
- Removing a device takes its resources off the list, and the ones its agents serve. "Nothing on the device is deleted."

## Version 1 and later

| | In Version 1 | Later |
|---|---|---|
| The server | Any resource with any actions, files and custom alike, through the same endpoints. Requests, grants and rules for all of them | |
| Hop's own client | Files and folders in the hop folder, with read, ask and write, run boxed. Custom resources that Claude Code sets up, run scoped | Custom resources from other agents, and open runs |
| Adding a resource | The owner puts a file or a folder in the hop folder | An agent proposes a resource and the owner confirms |

Because the server already takes both kinds, a client written by someone else can register custom resources against the Version 1 server.

## Open points

Each has a proposed answer. A yes or no on each is enough.

About files, for Version 1:

1. **The question budget.** The canvas shows "10 questions this week". Proposed: 10 a week for each person on each resource, and the owner can change the number on the resource's page.
2. **The words on the Ask switch.** The canvas says "Sends back only an answer. It passes by you first, and each person has a weekly budget of questions." Decision 39 says answers go out under a grant, without asking the owner each time. Proposed: the switch reads "Sends back only an answer. Each person has a weekly budget of questions."
3. **Switching an action off while people hold grants on it.** Nothing runs while it is off (`00-overview.md`, decision 24). Proposed: the grants stay and keep running down, and the asker is told "Denied by the owner."
4. **A resource that goes away:** a file taken out of the hop folder, a device removed, an agent disconnected. Proposed: the resource leaves the list, the grants on it end, and the rules about it stay as history and answer nothing.
5. **The "Add resource" button.** The Resources room has it, and no source says what it does. Proposed for Version 1: it opens the hop folder. Later: it can add a folder that stays where it is, so a working project does not go stale as a copy.
6. **Folders that hold secrets.** A code project carries `.env` files, keys and git history. Proposed: a read, and the box of an ask or a write, leave out what `.gitignore` excludes, and Hop warns when a folder looks like it holds secrets.
7. **A new version after a write.** Proposed: the asker is told that a new version was saved. The owner sees it on the resource's page and chooses to keep it or drop it.
8. **Names.** Two devices can each have a `drafts` folder, and a file can be renamed. Proposed: a name is unique for an owner, and the second `drafts` shows as "drafts (Home server)". A renamed file is the same resource and keeps its grants and rules.
9. **Is the hop folder on the desktop?** Your page says "Create a /hop desktop folder (/init)". I read it as a folder named hop on the desktop, made at init. Proposed: yes.
10. **What the server holds for an action.** The endpoints take custom resources from Version 1, so this shape has to be fixed now. Proposed: a name, what the action needs (free text, or typed parameters: a date, a number, one of a list), what it gives back (text, a file, or named fields), and its switch. A prompt never goes to the server.

About the client side of custom resources, for later. You said these are not to be decided now. They are kept here so they are not lost:

11. **How the asker's values reach the agent.** They can be written into the prompt where each placeholder is, or handed over beside the prompt. The design conversation had them in the prompt first, and its research then said never to put them there. Proposed: beside the prompt.
12. **Actions that change something,** such as "Book a cab". The design conversation said they should be asked each time. Proposed: such an action can only be allowed once at a time, and its prompt must stop before the last step.
13. **Where the owner approves a prompt.** Prompts stay on the device that holds them, but any device can be used to allow and deny. Proposed: a new resource or a changed prompt can be approved only on the device that holds it. Other devices show "Review on MacBook".
14. **A description.** In the design conversation each resource had a line of description for others to read. The canvas has none. Proposed: files show only their name. A custom resource carries one line that the agent drafts and the owner approves.
15. **Editing a prompt.** The design conversation has the owner editing an agent's prompt by typing. The canvas shows reading and approving. Proposed: reading and approving first, editing after.
