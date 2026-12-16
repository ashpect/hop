# Onboarding

Last Modified : 2026-12-15. Drafted from the app canvas (the first-run screen and the Devices room), the handwritten pages and the design conversation. Points still to decide are at the end, each with a proposed answer.

What a resource is: `02-resources.md`. What the client does on a device: `03-client-execution.md`.

## The idea

- **Setting up shares nothing.** Steps 1 to 7 below only add ways to share. The first thing is shared at step 8, when the owner clicks Allow.
- The first-run screen says it: "Your world is empty right now. No one can reach your stuff, and nothing can, until you say otherwise."
- Each step asks for one thing.
- One connection to an agent does both jobs: sending the owner's requests, and answering other people's.

## The steps

| Step | The person does | Hop does | Shared after this step |
|---|---|---|---|
| 1. Install | Installs the Hop app on the Mac | | Nothing |
| 2. Sign in | Signs in, and picks a username the first time | Makes the account. The username is how other people find them | Nothing |
| 3. The device | Nothing | Registers this Mac as a device, `hop@username-devicename`, and makes the hop folder (its place is open point 6) | Nothing |
| 4. Connect an agent | Clicks Connect next to an agent Hop found | Connects it, for both jobs | Nothing |
| 5. Add a resource | Puts a file or a folder in the hop folder | Lists it in Resources, with read, ask and write, all off | Nothing |
| 6. Switch an action on | Flips one switch | That action can now be requested | Nothing yet |
| 7. Connect a person | Searches a username and asks to connect. The other person accepts | Keeps the connection | Nothing yet |
| 8. The first request | Clicks Allow on the request card | Makes a grant, and the request runs | That one action, for the time on the card |

Step 4, steps 5 and 6 together, and step 7 can be done in any order, and any of them can be left for later.

## Step 4: connect an agent

Hop looks on the Mac and lists the agents it finds. The first-run screen:

- "Connect your agent. One connection does both jobs: sending your asks, and answering your friends'. hop looked on this Mac and found four. One click each. Nothing to copy, nothing to install."
- It lists Claude Code, Hermes, Codex and OpenClaw, each with Connect. Version 1 connects Claude Code. The others come later (`00-overview.md`, scope).
- Under "Other agents": "Not found on this Mac. hop looks again each time you open it."
- "Connecting shares nothing. Your agent can ask through hop, and it can answer for you only inside what you switch on later."

After the click:

- The agent can send requests to other people through Hop. The screen tells the owner how: "Say 'hop over to Ashish' in your agent to ask."
- The client can invoke the agent to answer an allowed request.
- An agent can be disconnected again, on the first-run screen or on the device's page.

## Steps 5 and 6: the first resource

- "Nothing is shared yet. Drop in a file or a folder when you're ready."
- Whatever is put in the hop folder shows in Resources under this device. Its three switches are off.
- Switching one on makes that action requestable. Nobody holds it yet. The app says: "Nobody yet. Switching an action on only makes it requestable."
- Hop's own client does not add a custom resource, such as a calendar, in Version 1. How a client lets an agent set one up is later and not decided. The design so far: the owner asks their agent to set it up, and approves its proposal (`02-resources.md`, "the proposal").

## Step 7: connect a person

- It works like social media: search a username, ask to connect, and the other person accepts (`00-overview.md`, decision 27).
- In the app this is "Connect a person" in the People room.
- A connection can send requests. It holds nothing until a grant is made.
- Connections go both ways. Each of the two can send requests to the other.
- Each sees of the other only the resources that have an action switched on, and only those actions (`00-overview.md`, decision 30). The first-run screen: "You'll see only what they choose to offer".

## Adding another device

The Devices room has "Add a device. Install hop and sign in."

1. **Install Hop there.** On the other computer.
2. **Sign in.** The same account. "Nothing to copy, no code to type."

- That sets the device up (`00-overview.md`, decision 40). No other device has to say yes.
- A new device starts with no agents and no resources. It can stay that way and only be used to allow and deny.
- Every device shows the same rooms. Resources are listed across all devices, grouped by device.
- The canvas still has a third step, "Say yes here", and a question in the Devices room and in the notification for a device that wants to join. Those no longer apply (`00-overview.md`, decision 40).

## What a device's page offers

| Part of the page | What it is for |
|---|---|
| Agents on this device | Which agents are connected, and what each serves. Connect, Disconnect, "Connect more agents" |
| Lives here | The resources this device holds, and which are on |
| Answer requests | One switch. "On. Requests for this device run." "Off. Everything on this device is halted." |
| This device | Rename. Remove this device |

"Removing takes its resources off your list, and the ones its agents serve. Nothing on the device is deleted."

## A person who only sends requests

Some people will never share anything. They only want their agent to request things from others.

- They need an account, so that others can find and connect to them.
- They need their agent connected to Hop.
- They need a connection with the owner.
- They do not need a resource or a rule.

Whether they need the app is open point 3.

## Leaving

| The person does | What ends |
|---|---|
| Disconnects an agent | That agent can no longer send requests through Hop, and the client can no longer invoke it |
| Switches "Answer requests" off on a device | Requests for that device's resources do not run, and the asker is told the device cannot be reached (`00-overview.md`, decision 38) |
| Removes a device | Its resources leave the list. Nothing on the device is deleted |
| Removes a connection | The grants each of the two holds on the other, and each one's rules about the other. Waiting requests between the two are denied (`00-overview.md`, decision 28) |

## Version 1 and later

| In Version 1 | Later |
|---|---|
| The Mac app | Other systems |
| Claude Code as the agent | The other agents on the first-run screen |
| Connect by username | Other ways to find people |

## Open points

Each has a proposed answer.

1. **An invite link.** Connecting is by username (`00-overview.md`, decision 27), as in the People room. The first-run screen also says "Invite a friend with a link." Proposed: a link is a shortcut for someone with no account yet. It leads them to sign up, and then opens the same question to connect.
2. **Words on the first-run screen.** The notes say connection, because "friends" will be a built-in group later (`01-policy-addition.md`, "Words used here"). They say request, because ask is one action on a file (`02-resources.md`, "Words used here"). The first-run screen says "your friends'", "Add a friend" and "sending your asks". Proposed: the screen changes to "connections", "Connect a person" and "sending your requests".
3. **Does a person who only sends requests need the app?** In your drawing the asker is only an agent that talks to the server over MCP. But the app is what connects an agent, and where a connection is accepted. Proposed: in Version 1 everyone installs the app. A way to take part with an agent alone comes later.
4. **Where the other person accepts a connection.** The canvas has no place for it. Requests has "From people" and "From your agents", and People has "Connect a person". Proposed: an ask to connect shows at the top of the People room and in the notification, with Accept and Decline.
5. **How sign in works.** Not decided in any source. Proposed: left to the build, with one rule: a new device never needs a code typed in.
6. **Where the hop folder goes.** Your page says a /hop desktop folder, made at init (`02-resources.md`, open point 9). This note follows that.
