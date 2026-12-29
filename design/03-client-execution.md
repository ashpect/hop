# Client Execution

Last Modified : 2026-12-15. Drafted from the handwritten pages, the design conversation and the app canvas. Nothing here is built or tested yet. Points still to decide are at the end, each with a proposed answer.

What a resource and an action are is in `02-resources.md`. How a request is decided before it gets here is in `04-grants.md`.

## The idea

- Hop has four parts: the agent, the client, the UI for the client, and the server.
- The client is the part earlier notes called the daemon. One runs on each device of the owner.
- **The server decides whether a request is allowed. The client runs it, and only if it is one of its own registered actions.**
- The client is the only part that touches the owner's files. The server never holds a path or a prompt, and never runs an action.
- The client connects to the server, never the other way round. Nothing on the device listens for the outside.
- **The server treats every resource the same.** A file and a custom resource come through the same endpoints, from Version 1. What differs is only on the client: how a resource is defined there, and how its actions run.
- Anyone can write a client. This note is the contract every client keeps, and then how Hop's own macOS client keeps it.

## The four parts

```
  [Agent] - - [Client] - - [UI for client] - - [Server] <--- via MCP --- [Agent]
      ^           |                                                       (asker)
      +-----------+
  the client can invoke the agent,
  or ask it to do something and give the result
```

The first three boxes are the owner's. The server is shared by everyone. The last box is the asker's agent.

| Part | Where it is | What it does |
|---|---|---|
| Server | Hop Main | Keeps accounts, connections, devices and the server half of every resource. Keeps every request. Decides each request by a grant, a rule, or the owner's answer. Tells every client of the owner what is waiting. Hands an allowed request to the device that holds the resource, and passes the result back |
| Client | One on each device | Signs the owner in. Registers the device. Makes the hop folder. Keeps the device half of each resource. Runs actions, boxed or scoped. Sends results back |
| UI for the client | With the client, on each device | The rooms: Home, Requests, Resources, People, Rules, Activity, Devices. Takes the owner's clicks: Allow, Deny, a switch, Accept |
| Agent, owner's side | On the device, for example Claude Code | Does the thinking in a run when the client invokes it. Can propose custom resources. Also sends the owner's own requests to other people |
| Agent, asker's side | Anywhere | Talks to the server over MCP. It never learns the device, the path or the agent on the other side |

One install of the client is one device. In Hop's own build the client and its UI come as one app.

## What a client must do

From the handwritten "Client Specs":

1. **Authenticate the user.**
2. **Talk to the server.**
   - Define the resources at setup.
   - Make the hop folder at init. The page puts it on the desktop (`02-resources.md`, open point 9).
   - Give any file added to it the three actions: read, write and ask.
3. **Run commands on the files in sandbox mode.** This is "boxed", below. The page says "run tests to run commands". How to read that is open point 6.
4. **Take part in requests.**
   - A request for a person comes to Hop, and the server keeps it.
   - Any device of the owner can approve it.
   - On approval the server sends the request to the device the resource is on.
   - That device runs it and sends the result back.

And from the drawing above the list: the client can invoke the agent, or ask it to do one thing and give the result.

Every device has a unique identifier of the form `hop@username-devicename`, for example `hop@maya-macbook`.

## What the server gives a client

From the same page:

- A way to register a device.
- A way to define resources: add one, change one, remove one.
- A way for every client of a user to learn about waiting requests. The server keeps the requests of each user in one place. It either pushes a notification to the clients, or lets them poll.
- The connections. The server keeps who is connected to whom.
- Room for a device with no resources. Devices and clients are the same kind of thing, and a device with nothing on it is still a device.

## The contract

Everything a client and the server say to each other:

| What | Who starts it | What it carries |
|---|---|---|
| Sign in | Client | Who the owner is. Signing in on a new device sets it up as one of the owner's devices |
| Register | Client | Add, change or remove the server half of a resource |
| Waiting | Server pushes, or the client polls | The requests that wait on this owner |
| Answer | Client | The owner's Allow or Deny on a waiting request, from any device |
| Execute | Server | One allowed request: the resource, the action, and what the action needs |
| Result | Client | What came out. For a write, the name of the new version. Or that nothing ran, and why |

Register, execute and result are the three that run an action. The other three are about people and devices.

The contract is the same for a file and for a custom resource. The server cannot tell them apart, and it has all of this in Version 1. So a client written by someone else can register custom resources and run them its own way.

Before any run the client checks, by itself:

1. The resource is in this device's own list.
2. The action exists on that resource, and its switch is on. Nothing runs while an action is off, even for a person who holds a grant on it (`00-overview.md`, decision 24).
3. For a custom action, the prompt is the one the owner approved.
4. What the asker sent fits what the action needs.
5. This device's "Answer requests" switch is on.

If one check fails, nothing runs, and the result says so. A mistake on the server cannot start something the device never registered.

Two things follow from "the client connects to the server":

- Execute and the news of waiting requests reach the client over its own connection to the server: pushed by the server, or picked up when the client polls.
- "Online" and "last seen 8h ago" in the app are about when the client last reached the server.

## The asker's side

The asker has no client in the picture. Their agent talks to the server over MCP and can do three things:

1. Read what a connection offers (`02-resources.md`, "What other people see").
2. Send a request: the person, the resource, the action, what the action needs, and the period the asker wants in case a grant has to be requested.
3. Get the answer: the result, "Access request not approved yet.", "Denied by the owner.", "You are not connected to this person.", or that the owner's device cannot be reached (`04-grants.md`, "What the person asking sees").

When a request had to wait for the owner and is then allowed, the result is pushed to the asker's agent, where the agent has a way to be reached. To be tried: channels in Claude Code. Where it has none, the agent gets the result with its next request (`00-overview.md`, decision 31).

The agent acts for one account. It gets that when its owner connects it to Hop (`05-onboarding.md`, step 4).

## Two ways an action runs

| | Boxed | Scoped |
|---|---|---|
| Used for | Files and folders: read, ask, write | Custom resources that Claude Code set up |
| What the run can reach | A copy of that one resource. No network | One call of one tool of one MCP server, with the arguments hop filled |
| What holds it in | The box | hop's check of the call, the approved prompt, typed parameters with limits, and stated fields |
| Who thinks | Nobody for read: the client hands back a copy. The agent for ask and write, with its hands inside the box | The agent, which may make only that call and write the fields |
| After the run | The box is destroyed | Nothing is kept from the run |

The asker never learns which of the two was used.

## Boxed

For each ask or write the client makes a fresh box: a throwaway sandbox that holds a copy of the resource and nothing else. It has no network. It is destroyed after the run. Each request gets its own box, so many can run at the same time.

- **read:** no model runs and no box is needed. The client hands back a copy of the file, or of the folder.
- **ask:** the agent answers the question from the copy in the box. Only the answer leaves, as plain text.
- **write:** the agent works on the copy with the instruction. The result is saved as a new version on the owner's device. The owner's version is never touched.

Where the agent is during an ask or a write:

- The agent thinks outside the box. Every command it runs happens inside the box.
- So the agent can read and compute only on the copy, and the box needs no key and no network.
- This is the design. It is not tested with Claude Code yet.

Why a box, and not a list of allowed commands:

- A command list on the real machine is not a limit. `cat` reads any file the process can reach, and commands can be chained.
- With a box the request text stops mattering. Whatever a request says, the run can only touch what was put in front of it.
- Nothing can leak outward. With no network the only way out is the reply.
- The request card the owner sees is put together by Hop's code from the parts of the request: who, which resource, which action, for how long. A model does not word it.

What a box does not solve:

- A poisoned file can still produce a wrong or misleading answer.
- A run costs money and time. Each run has a time limit.
- Many answers add up to the file. That is why ask has a question budget (`02-resources.md`).

**The result passes through the server** on its way to the asker: the file of a read, the answer of an ask. The server does not run anything, but it does carry what leaves.

## Scoped

A calendar is a live account and cannot be copied into a box. A custom action runs scoped:

1. The client checks the request against its own definition and the limits.
2. It fills the tool's arguments from the asker's values.
3. It starts the agent with only that MCP server and that tool, and a check of its own that lets exactly that call through, once, before it is sent.
4. It checks the run's record and sends back only the stated fields.

What it does not give: what the call returns passes through the agent, which writes the fields.

## Open (client side, later)

Not decided. Hop's own client does not do this in Version 1. This is the design so far, kept here so that the contract above already fits it.

A calendar or a cab app is a live account. It cannot be copied into a box. So a custom action runs with the agent that set it up.

1. The client takes the prompt the owner approved.
2. It hands the agent the prompt and the asker's values for the `{placeholders}`.
3. The agent runs it, in a fresh run started by the client.
4. The client takes the answer in the stated fields and sends it back.

What holds an open run in:

- **The client starts the run.** A long-running agent that is asked to hold itself back is not held back. A fresh run for each request also means nothing carries over from one asker to the next.
- **The owner approved the prompt.** A changed prompt is off until approved again.
- **Parameters are typed.** A date, a number, or one of a short list. Never free text.
- **The response has stated fields.**
- **Fewer tools, where the agent allows it.** The client can start the run with only the tools that one action needs. The design conversation called this "scoped" and rated it as proven for Claude Code.

What it does not give:

- An open run can reach whatever the agent can reach. A boxed run is safe by how it is built. An open run is not.
- Not checked: whether a run that the client starts can use the accounts the agent is already signed in to, such as the calendar.
- On a phone, an open run is blocked for apps from the stores, as far as the research found. The iPhone half of that is not verified.

## The common layer and the connectors

The client has two layers.

**The common layer** is the same for every agent:

- The contract above.
- The hop folder and the box.
- The checks before a run, and the limits during it.

**A connector** is the small piece that knows one kind of agent:

| A connector knows | In the app |
|---|---|
| How to find the agent on the device | First run: "hop looked on this Mac and found four" |
| How to connect it | "One click each. Nothing to copy, nothing to install." |
| How to start a fresh run with a prompt, and get the answer back | |
| How to keep that run narrow | |
| How the agent hands in a proposal | `02-resources.md`, "the proposal" |

One connection does both jobs: it lets the agent send the owner's requests to other people, and it lets the client invoke the agent to answer theirs.

**The Claude Code connector** comes first. The design, not tested:

- Connecting adds Hop to Claude Code, so it can send requests to other people.
- For a run, the client starts Claude Code by itself, without a window, for that one request.
- Boxed: its commands run in the box.
- Scoped: the run gets only the one tool its action calls.

The first-run screen also lists Hermes, Codex and OpenClaw. Their connectors follow the same table.

## Hop's macOS client

- A native app. One window with the rooms, and an item in the menu bar.
- The menu bar item shows how many requests wait, and lists them with Allow and Deny.
- It makes the hop folder and watches it.
- It builds the box with what macOS offers. The research rated this as feasible with effort, and with no admin rights needed.
- The research rated Linux the same as the Mac, and Windows as hard: every route there needs an admin prompt.

## Devices

- **Online, or last seen.** The app shows "online" or "last seen 8h ago".
- **Joining.** A device joins when the owner installs Hop on it and signs in. That sets it up (`00-overview.md`, decision 40).
- **Answer requests.** Each device has this switch. The app: "On. Requests for this device run." and "Off. Everything on this device is halted." The device list then shows "requests halted".
- **Any device approves, one device runs.** The owner can click Allow on one device for a file that lives on another. The run happens where the file lives.
- **A device that cannot be reached.** When the device that holds the resource is offline or halted, nothing runs. The asker is told so, and their agent sends the request again later. Hop does not queue the run (`00-overview.md`, decision 38).
- **Agents on a device.** The device's page lists them, each with its state. An agent can be disconnected there. What an agent serves, as in the canvas's "connected · serves Calendar, Reminders", is not shown yet.
- **Removing a device** takes its resources off the list, and the ones its agents serve. "Nothing on the device is deleted."

## Version 1 and later

| | In Version 1 | Later |
|---|---|---|
| The server | The whole contract, for any resource with any actions | |
| Hop's own client | macOS. Files and folders: read, and boxed runs for ask and write. Custom resources that Claude Code sets up, run scoped | Other agents, open runs. Other systems |
| Agents | Claude Code | The other agents on the first-run screen |

Version 1 keeps the client small on purpose: one kind of resource and one way to run, so there is less to test.

## Open points

Each has a proposed answer.

1. **A run fails or runs out of time.** Proposed: the asker is told "The request could not be completed." The owner sees it in Activity.
2. **Limits for each run.** Proposed: two minutes for a run, and no network in a box. A network switch for one resource, for things like running a project's tests, can come later.
3. **How many runs at once.** You said many requests must be able to run together. Proposed: a device runs a few at a time, the rest wait their turn, and nobody is refused for that.
4. **What the server keeps of a result.** The server keeps every request, so it keeps the question of each ask (`00-overview.md`, decision 31). Every question and answer is in the owner's Activity (decision 39). Proposed: a file from a read passes through and is not kept. A folder goes as one package, with a size limit to be set.
5. **Who pays for the thinking in an ask.** The agent is the owner's, so the owner pays. Proposed: accept this for Version 1, with the time limit and the question budget.
6. **"Run tests to run commands."** Your page says the client "should run tests to run commands on the files with sandbox mode". I read it as: the client runs a request's commands inside the sandbox. If you meant a test run of the sandbox itself at setup, that is a step to add. Proposed: my reading.
7. **The device's identifier and its name.** The identifier holds the device name, a device can be renamed, and two devices can have the same name. Proposed: the identifier is fixed when the device joins. Rename changes only the name shown. A second "macbook" gets a number.
8. **What the asker's agent can call.** The three things under "The asker's side" are the design. Their exact names, and how "Ashish" in "hop over to Ashish" is matched to one connection, are not decided. Proposed: the agent names a username, and with two matches it is told both.
9. **Who may use an open action, later.** Your idea in the design conversation: things that run outside a sandbox are for friends or trusted members only. Proposed: when open runs arrive, the owner marks which connections are trusted, and only they can request an open action.
