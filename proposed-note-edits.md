# Proposed edits to the notes, from the build of 2026-12-16

For Ashish, to read after the overnight build. The notes `00` to `06` and `hop-design.md` were not changed by the build. Everything the build would change in them, or had to assume, is here. Say yes or no to each.

## 1. Open points the build had to assume

The build followed the proposed answer of each open point in the notes. The full table is in `impl/20-v1-build.md`, under "Assumed where a note leaves a point open". A no to any of them changes the code, not only the note.

## 2. Gaps: where the build does less than a note says

(The builders add to this list as they go. Each entry: the note and the line, what the note says, what the build does, and why.)

### From the contract (`impl/21-contract.md`)

**G1. No notification with Allow and Deny.**
- `00-overview.md`, decision 24: "A request that waits for the owner shows on every device of the owner, in Requests and as a notification with Allow and Deny."
- The build: every client can poll what waits (`GET /api/v1/requests`), and the app shows it in Requests on every device, where any device can answer. There is no notification with buttons.
- Why: it belongs to the native window and menu bar item, which `impl/20-v1-build.md` leaves out of this build.

**G2. The question budget is one setting, not a number on the resource's page.**
- `02-resources.md`, open point 1: "10 a week for each person on each resource, and the owner can change the number on the resource's page."
- The build: 10 a week for each person on each resource, from the server setting `ASK_BUDGET_PER_WEEK`. The page cannot change it.
- Why: `impl/20-v1-build.md` point 8 says "set in configuration".

**G3. A renamed file is a new resource on Hop's own client.**
- `02-resources.md`, open point 8: "A renamed file is the same resource and keeps its grants and rules."
- The build: the server keeps a resource when a client sends the same key with a new name. Hop's own client keys an item by its name, so a renamed item is a new resource, with every switch off, no grants, and no rules about it.
- Why: keeping a key across renames needs the client to track files by more than their name. The server already allows it, so only the client changes later.

**G4. "Lately" on a resource shows requests only.**
- `02-resources.md`, "A resource's page": "Lately | The last things that happened on this resource". The canvas has "You turned on Get ride status" in it.
- The build: the log is the list of requests. A switch turned on or off is not a line of it.
- Why: the smallest log that carries decisions 20, 31 and 39 is the requests themselves.

**G5. A read's file waits on the server until the asker's agent fetches it.**
- `03-client-execution.md`, open point 4: "A file from a read passes through and is not kept."
- The build: the bytes stay on the server until one hour after the asker's agent is given a download link, and at most 24 hours when it never comes back. The agent gets a link in the reply, not the file inside it.
- Why: with no push, the agent gets the result of a request that had to wait the next time it sends it (decision 31), so the file has to wait somewhere. A link keeps a 50 MB package out of the agent's context.

### From the app (`hop-frontend/`)

**GA1. The first run connects Claude Code only, and the other agents show as coming later.**
- `05-onboarding.md`, step 4: "It lists Claude Code, Hermes, Codex and OpenClaw, each with Connect. Version 1 connects Claude Code." and "Under "Other agents": "Not found on this Mac. hop looks again each time you open it.""
- The build: Claude Code has Connect when the client found it on the Mac ("found on this Mac", or "not found on this Mac" with no button). Hermes, Codex and OpenClaw are listed with "coming later" and no Connect. The "Other agents" row is left out, and so is "hop looked on this Mac and found four".
- Why: Version 1 connects Claude Code only (`00-overview.md`, scope), and the client looks only for Claude Code, so a Connect or a "found" on the others would promise what does not happen yet. When the app runs on its own, with no client, the row says "install hop on this Mac to connect it".

**GA2. No invite link on the first run.**
- `05-onboarding.md`, open point 1: "The first-run screen also says "Invite a friend with a link.""
- The build: the card says "Connect a person by their username" and its button "Connect a person" opens People.
- Why: connecting is by username (decision 27), and the proposed answer makes the link a later shortcut for someone with no account.

**GA3. A device's page shows each agent's state only, with no "Connect more agents".**
- `05-onboarding.md`, "What a device's page offers": "Agents on this device | Which agents are connected, and what each serves. Connect, Disconnect, "Connect more agents""
- The build: each agent with "connected" or "not connected". Claude Code has Connect or Disconnect on the device the app runs on, through the client. There is no "serves Calendar, Reminders" (`03-client-execution.md`, "Devices", puts that with the client side of custom resources, later) and no "Connect more agents" (`hop-design.md` 11.5: that card is not designed). On another device the page says "Connect or disconnect them on Home server itself."
- Why: the client connects one agent in Version 1, and only on its own device.

**GA4. "Add a device" shows a command, not a link to copy.**
- `05-onboarding.md`, "Adding another device": "1. Install Hop there. On the other computer." The canvas has a button "Copy the link" under it.
- The build: step 1 says "On the other computer. Then run:" with `hop init --server <the server's address>` and Copy. Step 2: "Sign in as Maya. The same account. Nothing to copy, no code to type." There is no step 3 (decision 40).
- Why: Version 1 has no installer and no download page. The client is the `hop` binary, and `hop init` is how a device signs in.

**GA5. Activity holds the newest 200 of each side.**
- `hop-design.md` 2.9: "Lists must scale."
- The build: the room reads the newest 200 of Hop in and the newest 200 of Hop out, and searches those. A person's page and an exchange's page read their own exchanges, older ones too.
- Why: 200 is the most one read returns (`impl/21-contract.md` 3.9). Paging comes when a log outgrows it.

## 3. Proposed changes to a line of a note

(Each entry: the note, the line as it is, the line as proposed, and why.)

### From the contract (`impl/21-contract.md`)

**P1. A sentence for a run that outlasts the agent's call.**
- `04-grants.md`, "What the person asking sees". The table has no row for this.
- Proposed row: "The request was allowed and is still running | 'The request is still running. Send the same request again to get the result.'"
- Why: a run may take two minutes, and the agent's call waits at most 110 seconds. With no push, the same request sent again picks the result up and nothing runs twice.

**P2. The result sentences of a write and a read.**
- `04-grants.md`, "What the person asking sees": "Allowed | The result".
- Proposed: "Allowed | The result. For a write: 'A new version was saved as client-notes.v2.md.' For a read: 'Here is project-atlas.zip. Download it within 1 hour: <link>'"
- Why: `02-resources.md` open point 7 says the asker is told a new version was saved, and G5 needs a link. Also kept from today's server, and not in any note: "You have sent too many requests in the last 24 hours. Try again later." (300 a day for each asker, to protect the model's bill).

**P3. The screen's sentence for a write.**
- `04-grants.md`, open point 4: "'The question was refused.' when the screen refuses."
- Proposed: "'The question was refused.' when the screen refuses a question, and 'The instruction was refused.' when it refuses the instruction of a write."
- Why: the screen also checks a write's instruction (decision 1), and "question" is the wrong word there. The build uses "The question was refused." for both until you say yes.

**P4. The budget comes before the owner is asked.**
- `06-flow-diagram.md`: "With a grant on ask, a question past the person's weekly budget is refused." `04-grants.md`, "Grants on ask": "A question past the budget is refused until the week turns."
- Proposed: "A question past the person's weekly budget is refused, with or without a grant, and the owner is not asked."
- Why: the build checks the budget right after the screen, so the owner is never asked about a question that could not run.

**P5. The after-Accept line repeats the name.**
- `01-policy-addition.md`, "After Accept": "Until 11:00 hop will approve Ashish's calendar read requests for you and refuse his write requests. From 11:00 to 13:00 hop will refuse his read and write requests."
- Proposed: "Until 11:00 hop will approve Ashish's read requests on calendar for you and refuse Ashish's write requests. From 11:00 to 13:00 hop will refuse Ashish's read and write requests."
- Why: code cannot know a person's pronoun, and it keeps one word order, the one of "hop will approve Dev's read requests on project-atlas for you."

**P6. A deny that names no action, as one rule.**
- `01-policy-addition.md`, "When something is left out: least access": "The action | Hop blocks every action of the resource".
- Proposed, added under the card's wording: "A deny with no action is one rule about every action: 'Sana Kapoor (sana) cannot read, ask about or write to your project-atlas, with no end.' For a custom resource it lists the actions: 'cannot read event titles or find a free slot on your Calendar'."
- Why: one row per accepted sentence keeps decision 17 simple. The row also blocks an action an agent adds later.

**P7. The card's notes about grants and older rules.**
- `01-policy-addition.md`, "When rules overlap" and "Intents come first", have the facts but not all the words.
- Proposed wording: "This rule ends Ashish's grant to ask about client-notes.md now. It had 6 days left." / "This rule cuts Dev's grant to read project-atlas to end at 1 PM." / "This older rule answers again: <the older rule's sentence>".
- Why: the combiner writes them, so they are fixed words like the card's sentence.

**P8. A request with no period is once.**
- `04-grants.md`, "What a request is": "The period the asker wants | Once, a time span such as 1 hour, or no end."
- Proposed: "... or no end. Once when the agent names none."
- Why: least access, as `hop-design.md` open question Q10 suggests.

**P9. A request for something not offered.**
- `04-grants.md`, "How each request is decided": "The action must be switched on. A request for an action that is off is refused, and the owner is not asked."
- Proposed: "A request for an action that is off, or for a resource or action the owner does not have, is refused with 'Denied by the owner.', and the owner is not asked."
- Why: the asker sees only what is on (decision 30), so a name it was never offered looks the same as an action that is off, and the refusal tells it nothing more.

### From the app (`hop-frontend/`)

**PA1. The first run's words for connecting an agent.**
- `05-onboarding.md`, step 4, as it is: "Connect your agent. One connection does both jobs: sending your asks, and answering your friends'. hop looked on this Mac and found four. One click each. Nothing to copy, nothing to install."
- Proposed: "Connect your agent. One connection does both jobs: sending your requests, and answering your connections'. One click. Nothing to copy, nothing to install."
- Why: the words of open point 2 ("connections", "requests"), and Version 1 finds and connects one agent (GA1). The app already says it this way.

**PA2. A wish to connect, and your own wishes that wait.**
- `05-onboarding.md`, open point 4: "Proposed: an ask to connect shows at the top of the People room and in the notification, with Accept and Decline."
- Proposed: "A wish to connect shows at the top of the People room, under "Wants to connect", as "Zara Ali wants to connect with you", with Accept and Decline. The wishes you sent that wait show under the list, under "Waiting for them to accept", with Withdraw."
- Why: it is what the app does. "Ask" stays the name of an action, and Withdraw keeps "Cancel" out (`hop-design.md` 3.2).

**PA3. Removing a connection or a device asks once.**
- `05-onboarding.md`, "Leaving", and the Devices canvas: Remove is one click.
- Proposed, added to "Leaving": "Removing a connection or a device asks once, in place: "Remove Dev Mehta? It ends what each of you holds of the other, and each one's rules about the other." Removing the device the app runs on also says: "This is the device you are on: hop stops working here until you sign in on it again.""
- Why: nothing can be undone in Version 1, and these two end the most at once.

**PA4. Words for what the notes leave unworded in Activity and a person's Hops.**
- `04-grants.md`, "What the owner sees": "A request that did not go through shows in Activity with what the asker was told, and "Nothing ran and nothing went back.""
- Proposed: an allowed request on its way: "Running on MacBook."; a request that lapsed (open point 2): "Nobody answered it within 24 hours."; a read: "Handed over project-atlas.zip."; a write: "A new version was saved as client-notes.v2.md."; a request with no question: "Get ride status. No question with it."; an exchange's page is headed "Ashish Gupta's question." for an ask, "...'s instruction." for a write, "...'s request." otherwise; a line in a person's Hops ends in "answered", "waiting on you", "waiting on Ashish", "running" or "did not go through".
- Why: these are the app's own words today, and they belong with the others.

**PA5. The remove card's heading.**
- `01-policy-addition.md`, "Intents come first": "The card shows each rule in its fixed wording, with Revoke and Edit."
- Proposed: "The card is headed "This is what will be revoked" and shows each rule in its fixed wording, with Revoke and Edit."
- Why: the add card has its heading, "This is what will be saved".

**PA6. Starting over in the rule conversation.**
- `01-policy-addition.md`, "The flow", step 5: "A button to start a new conversation appears."
- Proposed, added after step 5: "After Hop gives up the button reads "Start a new rule". While a conversation is open, "Start over" beside Send closes it."
- Why: without it, a conversation the owner left sits there for a day.

**PA7. "Set a rule" on a person's page and on an exchange.**
- `01-policy-addition.md`: "A rule can also start from a request. "Set a rule" on a request card opens the rule screen and puts a short sentence about that request into the chat box."
- Proposed, added: ""Set a rule" on a person's page puts "Let Ashish Gupta " into the chat box. On an exchange in Activity it puts the sentence of that request, as from its card."
- Why: `hop-design.md` 7 has "Set a rule" in both places, and the notes word only the card's.

**PA8. What you hold of a person shows your requests that wait on them.**
- `04-grants.md`, "What the owner sees": "A person's page | ... "What you hold of Ashish" ...". The canvas has "waiting for his approval" in that list.
- Proposed: ""What you hold of Ashish" also lists your agents' requests that wait on him, each "waiting on Ashish"."
- Why: Hop does not know a person's pronoun, and "approve" is for an agent's own request (`hop-design.md` 3.2).

**PA9. Lines of `hop-design.md` the notes overrule, to fold in when you next edit it.**
- 3.2 "Revoke, then "Revoked" with "Undo"", 5.6 "After Revoke the line dims and reads "Revoked" with "Undo".", 6.5 "...with a green strip saying what hop will now do, and Undo.", 8 "Revoke is reversible for a moment." and "...and offers "Undo"." The build has no Undo (`impl/20-v1-build.md`, "The app"). Proposed: drop the Undo from each.
- 6.7 "Add a device: three steps (install hop there, sign in with the same account, say yes here)." and "A device asking to join is a request: an amber row on top of the list with Allow and Deny, and a row in the menu bar notification." Decision 40 overrules both. Proposed: "Add a device: two steps (install hop there, sign in with the same account). Signing in sets it up."
- 6.4 "Under a rule the unlimited case reads "forever"." The build shows "forever" under a rule and keeps "with no end" inside the fixed sentence (11.1). No change proposed, only noted.
