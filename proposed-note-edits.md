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

### From the server, step 1

**G-S1. A run's failure detail does not reach the owner.**
- `03-client-execution.md`, open point 1: "Proposed: the asker is told 'The request could not be completed.' The owner sees it in Activity."
- The build: the owner sees the failed request in Activity with what the asker was told, "The request could not be completed." The client's own reason for it (for example "The run took more than 2 minutes.") goes to the server's log only.
- Why: the stored request has no place for the client's detail (`impl/21-contract.md`, part 2). A column for it is a small addition if you want the detail on the exchange page.

(G-S2, the rule conversation of before, was closed by the server's step 2: the preset names an action, least access is as 01 says, the card has its new wording and notes, and `remove_rule` is built.)

### From the server, step 2

**G-S3. Two rules on one card that overlap each other get no note between them.**
- `01-policy-addition.md`, "When rules overlap": "Hop shows this before the second rule is saved. The card has two statements: the new rule, and what changes for the older one."
- The build: the card compares each new rule with the rules already saved, and says what changes for them. The two rules of one card are compared only for their wording: "Maya can add reminders but cannot read them" says "cannot read" when the allow on write covers all of the block's time, and "cannot read or write" otherwise. When the allow on write covers only part of it (deny read until 13:00, allow write until 11:00), the card shows both sentences with no note on the part they share, and the line after Accept says each stretch exactly ("Until 11:00 hop will refuse Maya's read requests ... and approve Maya's write requests. From 11:00 to 13:00 hop will refuse Maya's read and write requests.").
- Why: the note's words, "not your rule that blocks ...", speak of a rule that is saved. A rule on the same card is not yet the owner's rule. Two rules of one card that cover the same action at the same time with opposite answers are refused, and the model asks which holds when.

**G-S4. The live test of the rule conversation is a sample, not a proof.**
- `00-overview.md`, decision 5: "An LLM reads the sentence."
- The build: the conversation is tested end to end with the fake model (`HOP_FAKE_MODEL`), which proves everything after the model: the checks, the card, its notes, Accept, the grants a deny ends or cuts, and the requests a new rule answers. The real model was run once on ten conversations, three times each (`go test -tags live`); its result is in the server's report of step 2.
- Why: the model's answers vary from run to run, so only the code after it can be proven.

### From the client build (`hop-client/`)

**GC1. The Claude Code run in a box is proven against a fake model, not yet against the real one.**
- `03-client-execution.md`, "Boxed": "This is the design. It is not tested with Claude Code yet."
- The build: the connector starts `claude -p` in the box, wrapped in `/usr/bin/sandbox-exec`. With the real CLI (2.1.323) pointed at a local fake model, an ask and a write ran to the end inside the sandbox: the CLI listed and read the copy, edited it for the write, and a path outside the box and a link to it were refused. Both runs against the real model stopped at sign in, before any model call: "Failed to authenticate: this login reached its time limit and cannot be renewed." The Claude Code login on this Mac has ended.
- To finish it: `claude auth login` (or `claude setup-token`, and start `hop run` with `CLAUDE_CODE_OAUTH_TOKEN` set, which suits a client that runs unattended), then `cd hop-client && HOP_REAL_MODEL=1 go test -tags claude -run TestClaudeRealModel -v ./internal/agent`.

**GC2. A run's process can reach the network on port 443.**
- `03-client-execution.md`, "Boxed": "It has no network." and "the box needs no key and no network."
- The build: the run's tools have no network: no shell, no web tools, no MCP server. But Claude Code runs its tools in the same process that calls the model, so the sandbox lets that process connect out on port 443 (and on the port of `ANTHROPIC_BASE_URL` when the owner set one), and it uses the owner's Claude Code sign in.
- Why: "The agent thinks outside the box" needs the model call and the tools in two processes. With Claude Code they are one.

**GC3. The sandbox lets a run read Claude Code's own state.**
- `impl/20-v1-build.md`, "The client", point 4: "so that it can read only the box and what the CLI itself needs, and write only the box."
- The build: a run can also read and write `~/.claude`, `~/.claude.json` and the login keychain, where the CLI keeps its sign in and state. `~/.claude/projects` (the owner's Claude Code sessions) and `~/.claude/history.jsonl` (typed prompts) stay closed, and a run cannot write the files that decide how the owner's own Claude Code starts (`settings.json`, `CLAUDE.md`, hooks, agents, skills, commands, plugins). `~/.claude.json` holds the owner's MCP settings, which can carry keys: only the CLI itself reads it, since its `--restricted` check keeps the run's tools inside the box. Names and sizes of files can be looked up anywhere (not their contents, not folder listings), as macOS's own base profile allows, so that paths can be walked.
- Why: without them the CLI cannot sign in or start.

**GC4. A box copy has a size limit no note sets.**
- `03-client-execution.md`, open point 4 sets 50 MB for a folder's package. Nothing sets a limit for the copy an ask or a write works on.
- The build: a copy of at most 500 MB; a bigger resource fails with "The request could not be completed.", and the owner's log says why.
- Why: each request copies the whole resource, and a run has two minutes.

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

### From the server, step 1

**P-S1. Allow on a question past the budget.**
- `04-grants.md`, "Grants on ask": "Each person has a weekly budget of questions. A question past the budget is refused until the week turns."
- Proposed: "Each person has a weekly budget of questions. A question past the budget is refused until the week turns, also when the owner clicks Allow on it: the grant is made, and the question is refused."
- Why: a question can wait while the person's other questions go through on a grant and spend the budget. When the owner then clicks Allow, the build makes the grant the owner gave, and refuses only that question with "No questions left this week."

**P-S2. A once grant whose run never started is not used up.**
- `04-grants.md`, "How long a grant lasts": "Once is also a grant. It is made, it lets one run through, and it is used up."
- Proposed, added: "When the device cannot be reached, or is halted, and nothing ran, the once grant is not used up, and the next request goes through on it."
- Why: decision 38 keeps a grant when the device cannot be reached. A once grant used up by a run that never happened would leave the person with nothing, and the owner would be asked again for a run the owner already allowed.


### From the server, step 2

**P-S3. A remove card says "requests will come to you again" only when no older rule answers.**
- `01-policy-addition.md`, "Intents come first": "If the rule made a grant that is still live: 'Sara's grant on calendar ends with it.' Otherwise: 'Sara's requests will come to you again.' If an older rule still covers that time, the card names it, because it answers again from now on."
- Proposed: "If the rule made a grant that is still live: 'Sara's grant on calendar ends with it.' Otherwise, when no older rule covers that time: 'Sara's requests will come to you again.' If an older rule still covers that time, the card names it: 'This older rule answers again: <its sentence>', because it answers from now on."
- Why: when an older rule covers that time, Sara's requests do not come to the owner: the older rule answers them. The build says the older rule's line in place of "will come to you again".

**P-S4. The line after a revoke, when no rule answers any more.**
- `01-policy-addition.md`, "After Accept": "Hop says the same after a rule is revoked, because an older rule may answer again."
- Proposed, added: "When no rule answers any more, the line is 'Dev's requests will come to you again.' (04, 'Revoking'). When the rule's grant was live, the line starts with 'Aditya's grant on Calendar ended with it.'"
- Why: the line after Accept has nothing to say when no rule covers any time from now on. 04 already has both sentences; this puts them where 01 describes the line.

**P-S5. "See" is read.**
- `01-policy-addition.md`, "When something is left out: least access": "The action | Hop blocks every action of the resource | ..."
- Proposed, added under the table: "Words that name an action count as naming it: to see, look at, open or download is read; to ask questions about it is ask; to edit, change or add to is write. 'Don't let Sara see my calendar' is a deny on read, which blocks write too and not ask. 'Block Dev from project-atlas' names no action, so it blocks every action."
- Why: the note's own example card for "Don't let Sara see my calendar" says "cannot read or write", so "see" is read; the model needs the line to tell a sentence that names an action from one that names none, since the two give different rules.

### From the client build (`hop-client/`)

**PC1. A write that changes nothing saves no version.**
- `02-resources.md`, "Actions", the write row: "An instruction | A new version is saved. The owner's version is never touched".
- Proposed, added under the table: "If the run changes nothing, no version is saved, and the asker is told 'The request could not be completed.'"
- Why: an unchanged copy saved as a new resource clutters the hop folder, and telling the asker a version was saved would be false.

**PC2. What in the hop folder is never a resource.**
- `02-resources.md`, "Files and folders: the hop folder": "Anything put into it becomes a resource with three actions: read, write and ask."
- Proposed: "Anything put into it becomes a resource with three actions: read, write and ask. Hidden items (a name that starts with a dot) and links do not."
- Why: a link can point anywhere on the Mac, and hidden items are files like `.DS_Store`. The same holds inside a folder: a copy or a package leaves links out, beside `.git`, `.env` files and what `.gitignore` excludes.
