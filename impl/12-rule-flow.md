# Build: the rule conversation

Written 2026-11-23. This is how the flow in `01-policy-addition.md` gets built. Where this file and the notes disagree, the notes win.

## What is fixed for the build

| Choice | Decision |
|---|---|
| Where it runs | Inside Hop Main, as one flow (overview decision 23) |
| Engine | Eino (`github.com/cloudwego/eino`, v0.9.23 was tried). The graph is written in Go code, not stored as data. As built in step 5, `go.mod` pins v0.9.23 |
| Model | Claude Haiku 5.5, id `claude-haiku-5-5`. Set by a new setting, `RULES_MODEL`. The request parser keeps its setting, `ANTHROPIC_MODEL`, and is not touched. Today the old compiler shares that setting, and it goes with the old layer. As built in step 5, `config.go` gives `claude-haiku-5-5` when `RULES_MODEL` is unset, and `sample.env` has the line |
| How Claude is called | The Claude API with the server's own key, from our own Go code, using the SDK hop already has (`anthropic-sdk-go` v1.52.0). Not Eino's Claude adapter, not Claude Code. As built in step 5, this is `AnthropicRuleModel` in `llm/rules.go` |
| Viewer | Phoenix, on our own server |

Both pieces were tried before this was written. The code is in `impl/trials/`:

- `eino-trial/`: the graph with fake nodes. Loops, pauses, resume from MySQL and the two budgets all worked. It needs a MySQL database `eino_trial` with a table that no file creates: `CREATE TABLE checkpoints (id VARCHAR(191) PRIMARY KEY, data MEDIUMBLOB NOT NULL)`.
- `claude-node-test/`: the real Claude node on Haiku 5.5 with tools. Results are at the end of this file.

The local test run of 2026-11-23 also ran the whole flow, with the real model and MySQL, in `impl/trials/flow-spike/`. That trial still adds a second row, deny write, for a block on read. The build does not. The Phoenix test is in `phoenix-spike/` and the SQL checks are in `sql-checks/`. What it found is in this file, marked "tested", and in detail in `15-local-test-results.md`.

## Where the code lives

| Path in `hop-backend/` | What |
|---|---|
| `internal/app/rules/` | New. The definitions, the checks, the combiner, the "Done" sentence, the graph, the tools, the service and the HTTP handler. As built in step 5: `model.go` (the port onto Claude, `Model`), `prompt.go` (the system prompt, the tool definitions and `prompt_hash`), `graph.go` (the graph, the budgets and the save), `tools.go` (the five tools) and `conversation.go` (the service `Conversations`) |
| `internal/app/rules/preset/` | New and small. The preset and the stored rule's format. The note says the compiler, the combiner and the attacher touch a rule only through one small package. So the Claude node, the combiner, the save, the rule check in `mcp/hop_send.go` and the rule repository all use it. It is its own package because `repository` cannot import `rules` (an import cycle). As built in step 4, it holds only `Preset` and `Forever`, and only `rules` uses it so far. Step 5 did not change that: the graph hands presets over in it, but the rule check in `mcp/hop_send.go` and the rule repository still do not use it |
| `internal/app/llm/` | The Claude call with tools. This stays the only package that imports the Anthropic SDK. As built in step 5, `AnthropicRuleModel` in `llm/rules.go` implements the port `rules.Model`. So `llm` imports `rules`, and `rules` has no SDK type (my pick) |
| `internal/app/repository/` | New files for rules and for rule conversations, next to the existing ones. As built in step 4, `AnswerAt`, the answer query in Go, is in `rule.go` next to the SQL (my pick). As built in step 5, `rule_conversation.go` holds the two conversation tables, and its `Finish` also inserts the rules at Accept |
| `internal/server/routes.go` | Builds and registers all of it, like every other feature. As built in step 5, it builds the model from `ANTHROPIC_API_KEY` and `RULES_MODEL` |

The **definitions** are one Go file in `internal/app/rules/`: the five built-in resources of `02-onboarding.md` (calendar, documents, reminder, notes, contacts) with their permissions and descriptions, and the intents. The system prompt and the checks both read it. Version 1 rules cover the built-in resources only. Custom kinds made on the Sharing page keep working for grants, and rules for them come later.

## The graph

Six nodes. Each node ends with an **outcome**, and the outcome decides the next node.

| Node | What it does | Outcomes |
|---|---|---|
| `llm` | Claude reads the conversation, uses the tools, and either writes to the owner or hands over a preset | `ask`, `ready` |
| `wait_reply` | Pauses until the owner sends a message | `message` |
| `combiner` | Code. Checks the preset again and writes the card | `card`, `bad_preset`, `give_up` |
| `wait_decision` | Pauses while the card is shown | `accept`, `edit`, `give_up` |
| `save` | Code. Saves the rule or rules and replies "Done" | end |
| `give_up` | Says "I could not understand the policy, sorry" and closes the conversation | end |

Routing, as one table in code:

| From | Outcome | To |
|---|---|---|
| `llm` | `ask` | `wait_reply` |
| `llm` | `ready` | `combiner` |
| `wait_reply` | `message` | `llm` |
| `combiner` | `bad_preset` | `llm` (loop 1) |
| `combiner` | `card` | `wait_decision` |
| `combiner` | `give_up` | `give_up` |
| `wait_decision` | `accept` | `save` |
| `wait_decision` | `edit` | `llm` (loop 2) |
| `wait_decision` | `give_up` | `give_up` |

A message typed while a card is showing counts as Edit, with that text as what to change.

As built in step 5 (`rules/graph.go`): the graph is named `rule_flow`, and each node is a plain Go function (an Eino lambda node). The routing table is one map in code, and an outcome that no edge leaves is an error. The graph has cycles, so a node starts when any one node before it ends (`compose.AnyPredecessor`). Text that Claude writes next to a tool call is not shown to the owner. Only a reply with text and no tool call is `ask` (my pick).

## Budgets and limits

| Limit | Value | Whose |
|---|---|---|
| Owner and LLM talking | none | the note |
| Loop 1, combiner back to the LLM | 2 | the note's starting value |
| Loop 2, Edit back to the LLM | 4 | the note |
| Loop 1 counts again from zero each time the owner speaks | | my pick |
| Model calls for one owner message | 8 | my pick |
| Time for one owner message | 100 seconds | my pick: under the two-minute dead-turn rule (`11-data.md`) and the server's 150-second write limit |
| Owner messages per user, over the last 24 hours | 200 | my pick, so nobody can run up the API bill |
| A conversation with no activity closes after | 24 hours | my pick |
| One open conversation per owner | | my pick. The table holds it (`11-data.md`) |

- **How a budget counts:** with loop 1 at 2, the third bad preset in a row gives up. With loop 2 at 4, the fifth Edit gives up. My pick, as built in the test run.
- **At 8 model calls** for one owner message the turn stops. Hop says "Something went wrong on my side. Please try again." and the conversation stays open.
- **At 200 owner messages** the message endpoint refuses the message and makes no model call. A retried message counts too.
- **As built in step 5,** the limits are constants in code (`graph.go` and `conversation.go`), not settings. Only `RULES_MODEL` is a setting (my pick). Loop 1 counts again from zero on every entry to `llm` that does not come from the combiner: a message, an Edit click, or an Accept that fails the re-check (my pick). The 8 model calls hold for one click too. The fifth Edit gives up with no model call. `WithMaxRunSteps` is 40. The daily limit is checked before anything else and answers 429. Clicks do not count for it, and a message whose turn failed still does.

## What the server does for one owner message

1. Find the owner's open conversation, or start one. First close a dead turn (`11-data.md`). A conversation whose prompt hash differs from the running server's is closed, and a new one starts (see "Rules that keep Claude's memory valid").
2. Take the conversation's turn. One SQL update claims it. Accept and Edit also match the card id, so a double click or a stale card does nothing (see "Gotchas").
3. Load the saved state into a store that lives in memory for this one request, and resume the graph with the owner's input. Eino is never called for a conversation that is not open.
4. The graph runs until it pauses again or ends. A pause comes back from Eino as an error, so check `compose.ExtractInterruptInfo` first.
5. In one transaction: save the new state with the new pause id, the card id and `waiting_for`, add the new chat messages, and save any rule rows. The nodes write nothing to the database themselves.
6. Return the new messages to the app.

Nothing here needs the conversation to stay in memory. A restart between two messages loses nothing.

As built in step 5 (`rules/conversation.go` and `repository/rule_conversation.go`):

- Step 1 is one statement that closes a dead turn, a conversation idle for 24 hours, and one begun under another prompt hash (`CloseStale`). It runs silently, also on the GET.
- A new conversation is inserted with no pause id, so the insert itself holds its first turn. When two first messages come at once, the second fails on the `open_owner` key and gets 409.
- The store for one request is `rowStore`, and the checkpoint id is the conversation id. The turn runs apart from the HTTP request (`context.WithoutCancel`), so a closed tab does not stop it halfway, and it has 100 seconds.
- Step 5 is `Finish`. It writes the conversation row first, and only while the row is still open with its turn running. A conversation closed while its turn ran saves nothing. The owner's message is still kept, so the daily count holds, and the reply shows the conversation as `closed`.
- Step 6: every reply carries the whole conversation with all its messages, not only the new ones (my pick).

## State kept for one conversation

- **Claude's history:** every message sent to and received from Claude, as a list of strings. Each string is the SDK's JSON for one message (`resp.ToParam()` for Claude's replies). It only ever grows. Nothing in it is edited or removed. `json.RawMessage` cannot be used (the run cannot pause), and `[]byte` came out 18 times bigger (both tested).
- **All the owner's words so far:** for the check "the name must be a word the owner typed".
- **The presets on the card,** when a card is showing.
- **The two loop counters.**
- **The owner's UTC offset is not needed for any sentence.** Since step 4 the server writes each moment as a token and needs no time zone (Ashish, 2026-11-24). So Accept and Edit, which carry no time, need no offset kept here. The app's current time is still sent with each owner message (decision 6). Its offset goes into the owner's message to Claude, because Claude needs the owner's "now" to turn "6pm" into an exact moment (see "Rules that keep Claude's memory valid"). The checks take "now" from the server's clock.
- **As built in step 5,** the state is `FlowState` in `rules/graph.go`: `History`, `OwnerWords`, `Card` (its id, sentences and presets), `BadPresetLoops`, `EditLoops`, and `Typed`. `Typed` is the moment the owner's latest message reached the server, in Unix seconds. `Check` needs it on a click too, when no message comes in (my pick). The three registered names are `hop_rule_flow_state`, `hop_rule_step` and `hop_rule_owner_input`.

## The Claude node

### Settings

| Setting | Value | Why |
|---|---|---|
| Model | `claude-haiku-5-5` | Ashish's choice. Tested |
| Effort | `low` | A chat with short lookups. Tested at low |
| Thinking | left unset | On by default on this model. Its blocks are passed back unchanged |
| Temperature and the like | not sent | This model answers 400 to any value but the default (from the API docs, not tested) |
| `max_tokens` | 4096 | Leaves room for thinking plus a short reply |
| Tools | strict | The arguments always match the schema |
| Cache marker | on the end of the system prompt, plus the top-level marker the trial used | With the top-level marker alone, every new conversation paid again to cache the same 2,400 tokens. Tested in step 5 with both markers: the first call of a live run wrote 3,072 tokens to the cache. The first call of every later conversation read the system prompt and the tools from it, about 2,960 tokens, and wrote at most the owner's new message, about 110 tokens |

As sent in step 5 (`llm/rules.go`, held by `TestRuleModelSendsTheSettings`): `model` is `RULES_MODEL`, `max_tokens` 4096, `output_config` `{"effort":"low"}`, no `thinking`, no temperature or other sampling setting, the system prompt as one text block with a cache marker, the top-level cache marker, and each tool with `"strict": true` and `"additionalProperties": false`. No beta header. The SDK retries twice, its default. The time limit is the flow's 30 seconds on each call (see "When the API fails"). A reply is stored as `json.Marshal(resp.ToParam())`, thinking blocks included.

### Rules that keep Claude's memory valid

Newer accounts get an error if an earlier part of a conversation changes after Claude has thought about it. So:

- The system prompt and the tool list are the same bytes for the whole conversation. A hash of both is stored with the conversation (`prompt_hash`). A deploy that changes either makes Claude answer 400 to every open conversation's history (tested). So a conversation whose hash differs from the server's is closed, and the owner starts again. My pick: closing is the simplest. Taking the thinking blocks out of the history also worked once in the test.
- The history is append-only. A reply is stored with the SDK's own conversion (`resp.ToParam()`), thinking blocks included, even when their text is empty.
- The owner's current time, which is the server's clock shown in the owner's UTC offset, goes in the owner's message, never in the system prompt. Each owner message is stored exactly as it was sent, time included, and is never rebuilt.
- Anything Hop itself needs to tell Claude (the check failed, the owner clicked Edit) is added as a new message at the end, in its own text block, apart from the owner's words.
- **As built in step 5:** `prompt_hash` is SHA-256 over the system prompt and the tool definitions as JSON (`hashOf` in `rules/prompt.go`). `strict`, `additionalProperties` and the model id are sent but are not in the hash, so they change only together with the prompt (a comment in `llm/rules.go` says so). The owner's message to Claude is "Owner's current time: 2026-11-24T18:00:00+05:30", a blank line, then the owner's words. Hop's own words start with "Hop note (from Hop's code, not from the owner): ". A change typed while a card shows sends the owner's words and the note as two blocks of one message. Every tool use gets its result in the next message, also when `submit_preset` ends the node.

### Tools

Claude gets the five tools from the note. They are plain tool definitions sent with the API request. Our Go code runs them against the database. There is no MCP server in between.

| Tool | Input | Gives back |
|---|---|---|
| `check_if_connection` | a name the owner typed | the owner's connections that match: username and name |
| `get_user_resource` | nothing | the owner's built-in resources. Version 1 treats every owner as having all five (Ashish, 2026-11-24) |
| `get_resource_permissions` | a resource | its permissions, each with the description from `02-onboarding.md` |
| `valid_preset` | one preset | ok, or the list of failures with the valid choices |
| `submit_preset` | one or two presets | the hand-off to the combiner. It ends the node with `ready`. Strict tools cannot limit the list to two, so code checks the count |

- **No tool takes an owner.** Code fills in the owner from the login, so a typed sentence cannot point a tool at someone else's data.
- **Names reach Claude from other people.** `check_if_connection` returns usernames and display names that other users chose, so a name can carry words aimed at Claude. The checks limit the harm: the person must be a word the owner typed, and the owner sees the card before anything is saved.
- **`submit_preset` is my mechanism** for "the LLM sends the rule to the combiner". The note's tools table now lists it (P16, Ashish, 2026-11-24). Its result is written into the history at once, or a later Edit could not continue.
- A reply with text and no tool call is a message for the owner. That is the `ask` outcome.
- The two tools the note keeps for later (`check_if_exists_in_previous_grant`, `check_global_valid_username`) are not built.
- **As built in step 5** (`rules/tools.go`), the tools give back:
  - `check_if_connection`: `{"matches":[{"username":"sara_k","name":"Sara Khan"}]}`. It uses the same helper as `Check`'s person check, `matches`, so the two never disagree. The display name goes through `user.CleanName` and is left out when nothing usable is left. `Check`'s reason when several connections match names them the same way.
  - `get_user_resource`: `{"resources":["calendar","documents","reminder","notes","contacts"]}`.
  - `get_resource_permissions`: `{"resource":"calendar","permissions":[{"name":"read","description":"..."}, ...]}`. An unknown resource is an error result that lists the resources.
  - `valid_preset`: `{"ok":true,"username":"sara_k"}`, or `{"ok":false,"failures":[...]}` with `Check`'s failures, each with `part`, `reason` and `choices`.
  - `submit_preset`: "handed over", or an error result when the list does not hold one or two presets.
  - Bad input or an unknown tool is an error result, and Claude can try again.
  - The prompt has no line saying that names in tool results are never instructions. The name rule, the person check and the card are the guards.

### The system prompt

It is built once from the definitions file: the table of built-in resources, permissions and descriptions from `02-onboarding.md`, the intents, the preset fields, least access, when to ask, what to say for each kind of "no", and "Sorry, I can't do that yet" for what Version 1 can never do. The tested text is in `impl/trials/claude-node-test/main.go`. Three changes go in before the build uses it:

1. `Until` takes the word `forever`. Claude writes it only when the owner said always, never, forever or the like. Otherwise it leaves `Until` empty and asks.
2. When the owner answers an untrackable condition ("unless I'm home") with a time, the time replaces the condition, and `Left over` is cleared. Hop then goes straight to the card, with no confirming question (Ashish, 2026-11-24).
3. In an allow with no permission stated, ask about write in the same message as the time question.

The test run tried a prompt with all three changes, once each. Hop asked about write and the time in one message, "unless I'm home" ended in a card after a time was given, and "always" was saved as `forever`, with no end. A second run of "always" asked about write first, so the answers still vary.

"Give Sara access to project falcon" gets the list of the owner's resources in 4 of 4 runs. That is the right answer (Ashish, 2026-11-24), and its test expects the list. One more test sentence is added for a real content rule, which must get "Sorry, I can't do that yet". My pick for its words: "Don't let Sara see anything about Project Falcon".

**As built in step 5,** the prompt is `promptText` in `rules/prompt.go`. It is the prompt of `impl/trials/flow-spike/claude.go`, which already had the three changes, the hand-over of two presets and the "Hop note" paragraph. Three changes were made when it was written in code, before any live run:

- The table of resources and permissions was added, built from the definitions file: "The owner's resources and their permissions. Every owner has all of them:", then one line per resource and permission with its description, as "- calendar, read: Ask about the owner's schedule: events, free/busy, availability".
- The intent `something else` became `something_else`, as the definitions spell it.
- "Blocking read always blocks write too, and code adds that." lost "and code adds that", because since step 4 a block on read is one preset and one row.

Nothing was changed after the live runs. The first one passed every conversation 3 of 3, so nothing was tuned. The five tool descriptions are the trial's, word for word.

### When the API fails

- **An error or a timeout:** the SDK retries connection errors and 408, 409, 429 and 5xx replies, twice by default. It does not retry a timeout: when the call's own deadline passes, the SDK returns at once. So Hop sets its own time limit on each call (my pick: 30 seconds, inside the 100 seconds of the turn), and treats a timeout as a failed call. In every failed case Hop says "Something went wrong on my side. Please try again." The old pause id is written back, so the conversation stays open and no budget is used. A failure on the very first message has nothing to go back to, so that conversation is closed.
- **Claude declines** (stop reason `refusal`): Hop says it can only help with access rules.
- **The reply is cut off** (stop reason `max_tokens`): treated as an error.
- **As built in step 5:** the flow sets the 30 seconds on each call, and the turn has 100 seconds. `llm` adds no second limit: a call ends when its time does, after one request and no retry (`TestRuleModelStopsAtTheDeadline`). "Something went wrong on my side. Please try again." comes for an API error, a timeout, the 8-call limit, `max_tokens`, an empty reply, and a content block the pinned SDK does not know (its `ToParam` would panic on it). A refusal gets "I can only help with access rules." (my pick for the words). Any other stop reason is read by what came back: text asks, tool calls run. Hop's line is stored in the chat, with the owner's message. The old pause id is written back, and the saved state is as it was, so the same question or the same card shows again. The error goes to the server log.

## The preset and the checks

The preset is the form in `01-policy-addition.md`. In code and in the tool schema its fields are `name`, `resource`, `permission`, `access`, `from`, `until`, `left_over`. `username` is not in the tool schema, because code fills it.

`valid_preset` and the combiner call the same Go function. As built in step 4, it is `Check` in `rules/checks.go`. It returns the preset as it will be saved, with the username filled by code, and a list of failures. The failures come in the order of the note's table: person, resource, permission, time, access, left over.

| Check | Passes when |
|---|---|
| Person | Each part of `name`, split on spaces, is a whole word in the owner's messages, and exactly one connection matches |
| Resource | It is one of the owner's resources and one of the built-in resources in the definitions file |
| Permission | The resource has it |
| Access | `allow` or `deny` |
| Time | `until` is a moment after now, after `from` and not after 2038-01-19 03:14:07 UTC (where TIMESTAMP ends, see `11-data.md`), or the word `forever`. `from` is empty, the moment the owner typed, or in the future, and not after 2038-01-19 03:14:07 UTC either. A `from` equal to the moment the owner typed, compared to the minute, counts as empty. An empty `until` fails. Both are kept to the minute: the seconds are cut off |
| Left over | Empty |

- **A word may contain `_`, `.` or `-`,** so "Sara Khan" and `sara_k` both pass the Person check. The trial looked for the whole name as one word, so a two-word name could never pass.
- **A connection matches a name** when the name equals the username, the full display name, or one word of the display name. Case does not matter. This is my pick. As built in step 5, a username is one match among the others: a name that is one connection's username and a word of another's display name matches both, and Hop asks. Step 4 let the username win. The note's checks table has "Several connections match" as a follow-up, and the note wins (my pick). One helper, `matches` in `rules/checks.go`, serves `Check` and `check_if_connection`.
- **A `from` that is the owner's current time counts as empty.** Haiku wrote the owner's current time into `from` in 5 of 12 presets, and that moment is already past when the owner clicks Accept. Counting it as empty starts the rule at Accept, and the card does not show a start the owner never asked for. Ashish agreed on 2026-11-24 (P11), and it was built this way in the test run. As built in step 4, the moment the owner typed is when the owner's latest message reached the server (`Env.Typed`), and a `from` counts as empty when it is in the same minute. This file first said "up to two minutes before now". The note says "equal to the moment the owner typed", and the note wins (my pick: to the minute).
- **Each failure names the valid choices,** so Claude can list them to the owner. The reasons are for Claude only, and write times as RFC 3339 in UTC, not as tokens (my pick).
- **An empty permission becomes `read`** in code, which is least access (`01-policy-addition.md`). It is not refused. In an allow, asking about write is Claude's job (my pick, step 4).
- "Now" is the server's clock, and so is the moment the owner typed. The app's time is used only for the owner's UTC offset in the message to Claude. No sentence needs it.

## The combiner and the card

1. Run the checks on each preset. Any failure goes back to Claude as `bad_preset`, with the reasons. With two presets, each reason starts "preset N: ".
2. **Blocking read blocks write.** A deny on `read` is one preset and becomes one row. That row also answers write requests (`11-data.md`), so the combiner adds no second preset for `write` (Ashish, 2026-11-24: "One record").
3. Write the card's sentence from the fields, in fixed wording. As built in step 4, this is `Combine` in `rules/combiner.go`. Each moment is a token: the exact moment in UTC, to the second, between two pairs of square brackets, as `[[2026-11-19T12:30:00Z]]`. The server needs no time zone. The web app finds each token and shows it in the viewer's own time zone and words (Ashish, 2026-11-24: "time conversion should be done on frontend to show better cards"). A sentence has no full stop at the end, as in the note's example. In the table the owner is in India, it is 10:00 on Thu 19 Nov, and the browser is set to US English:

| Rule | The server writes | The owner sees |
|---|---|---|
| Deny, on a resource with read only | "Sara Khan (sara_k) cannot read your contacts until [[2026-11-19T12:30:00Z]]" | "Sara Khan (sara_k) cannot read your contacts until 6 PM today" |
| Deny on read, on a resource with write | "Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T12:30:00Z]]" | "Sara Khan (sara_k) cannot read or write your calendar until 6 PM today" |
| Allow, with a start and an end | "Dana Mehta (dana_m) can write your calendar from [[2026-11-19T15:30:00Z]] to [[2026-11-20T00:30:00Z]]" | "Dana Mehta (dana_m) can write your calendar from 9 PM today to 6 AM tomorrow" |
| Forever | "Sara Khan (sara_k) can never read or write your calendar" and "Dana Mehta (dana_m) can always read your notes" | the same |
| Forever with a start (my pick) | "Dana Mehta (dana_m) can always read your notes from [[2026-11-19T15:30:00Z]] on" | "Dana Mehta (dana_m) can always read your notes from 9 PM today on" |
| A block on read and an allow on write, same person and resource (Ashish, 2026-11-24) | "Maya Rao (maya_r) cannot read your reminders until [[2026-11-19T12:30:00Z]]" and "Maya Rao (maya_r) can write your reminders until [[2026-11-19T12:30:00Z]]" | the same two lines, each "until 6 PM today" |
| Another day | "Dana Mehta (dana_m) can read your notes until [[2026-11-27T04:30:00Z]]" | "Dana Mehta (dana_m) can read your notes until Fri, Nov 27 at 10 AM" |
| No usable display name (my pick) | "kim_t cannot read or write your calendar until [[2026-11-19T12:30:00Z]]" | "kim_t cannot read or write your calendar until 6 PM today" |

Another locale shows its own form, such as "18:00 today" in British English. The year shows only when it is not this year.

The card names the person by the connection's full display name and the username, "Sara Khan (sara_k)", not by the name the owner typed (Ashish, 2026-11-24). As built, the display name first goes through the name rule (`user.CleanName` in `user/name.go`). When nothing usable is left, the card names the person by username alone (my pick, D3 in `10-plan.md`). A deny on read says "cannot read or write" when the resource has write (Ashish, 2026-11-24), except on a card that also allows write to the same person on the same resource (below). It is still one preset and one row.

4. Give the card an id, store its presets, and add the card to the chat. A `from` that counted as empty is stored as empty in the card's presets. The trial kept the `from` that Claude wrote. The card has Accept and Edit.

As built in step 5 (`combinerNode` in `rules/graph.go`): a bad preset goes back to Claude as a Hop note with `Check`'s failures as JSON. A good card gets a new UUID as its id, is kept in the saved state, and is stored in the chat as a `card` message with its sentences and presets. The web app gets only the id, the sentences, and whether it is the card now showing.

One sentence that needs two rules puts both sentences on one card (overview decision 9). For example, "Sara can read my documents but never edit them" is an allow on read and a deny on write: two presets, two rows, and one card that lists both.

- **A block on read is one line on the screen and one row.** The rules list, the Person page and the rule page show one line for a block on read, the card's sentence: "Sara Khan (sara_k) cannot read or write your calendar until [[2026-11-19T12:30:00Z]]", shown as "... until 6 PM today", with one Revoke (Ashish, 2026-11-24). It is stored as one row, a deny on read, with the card's sentence in `card_sentence`. That row also answers write requests (`11-data.md`). One Revoke revokes that one row (Ashish, 2026-11-24: "One record").
- **A block on read and an allow on write for the same person and resource** (Ashish, 2026-11-24: "Card says exactly that"). "Maya can add reminders but cannot read them" gives two lines: "Maya Rao (maya_r) cannot read your reminders until [[T]]" and "Maya Rao (maya_r) can write your reminders until [[T]]". The block's line says "cannot read", not "cannot read or write". `Combine` puts the block first, whichever order the two presets come in, and Accept saves the card's presets in that order. So the block gets the smaller id, the newer allow answers write requests, and both lines are true. A block on read with no allow on write for the same person and resource on its card still says "cannot read or write". Known gap: when the allow on write ends before the block, write requests are refused in between, and the card's "cannot read" line does not say so. The "Done" sentence does.
- The overlap example in `01-policy-addition.md` stores two rows: deny read, then allow read (P26, Ashish, 2026-11-24). The three rows that P14 showed before were my reading, not his words.

## Accept, Edit and give up

- **Accept** carries the card's id. The claim update checks it is the card now showing (`11-data.md`). The server runs the time check once more, and saves every rule on the card in one transaction: both or neither. At Accept a `from` that has passed is fine. Only `until` must still be ahead. The trial did the same: its check has an `AtAccept` field, set on Accept, and then it skips the test that `from` is not in the past (`impl/trials/flow-spike/checks.go`). As built in step 4, `Check` has the same field, `Env.AtAccept`. Step 5 sets it.
  - The card's presets are saved in the card's order, so a bigger id is the later line. On a card with a block on read and an allow on write for the same person and resource, the block is first (see "The combiner and the card").
  - An empty `from` becomes the moment of Accept. `forever` becomes an empty end time.
  - Both sentences are stored: what the owner typed, and the card's sentence for this rule. On a card with two rules, each row keeps its own sentence.
  - If `until` has passed while the card sat there, nothing is saved. Hop says so and asks for a new time. That counts as one Edit.
  - **As built in step 5** (`wait_decision` and `saveNode` in `rules/graph.go`, `Finish` in `repository/rule_conversation.go`):
    - The re-check is `Check` with `AtAccept` on each preset of the card. Each preset must also still name the same connection: if "Sara" now names someone else, nothing is saved (my pick). Accept saves the card's presets, never the re-checked copies.
    - When the re-check fails (an `until` that passed, a person no longer a connection, a name that now names someone else), Claude gets a Hop note with the reasons, says so and asks what to change. The note does not say "ask for a new time", because a removed connection needs another question. That counts as one Edit.
    - Each rule is inserted only while the two are still connected: the insert reads their connection row with a shared lock (`FOR SHARE`). A Remove connection at the same moment either goes first, and nothing is saved, or waits and then revokes the new rule (decision 28). When the insert finds no connection, the turn fails: Hop says "Something went wrong on my side. Please try again." and the same card shows again. The next Accept then fails the re-check (my pick).
    - `typed_sentence` is all the owner's messages in the conversation, joined with a new line. When that is over 65,535 bytes, the size of a TEXT column, only the newest part that fits is kept (my pick). `conversation_id` is set.
    - `Done` runs inside the transaction, on the rows read back from it, so it sees their real `starts_at`.
- **After saving,** Hop replies "Done" and says what it will answer from now on: "Done. Until 11:00 I will approve Ashish's calendar read requests for you and refuse Ashish's write requests. From 11:00 to 13:00 I will refuse them all." The sentence repeats the person's name. Code never writes "he", "she", "his" or "her" (Ashish, 2026-11-24, P25). One function works this out from the rule rows. To know which rules answer a request, it uses one shared helper with the same rule as the answer query: a deny on read also covers a write request. A test compares the helper with the query in `11-data.md` on the same cases (my pick). This is the overlap example with its two rows (P13, P26). The reply does not add "After that I will ask you again." (Ashish, 2026-11-24).
  - As built in step 4, the function is `Done` in `rules/done.go`, and the helper is `AnswerAt` in `repository/rule.go` (my pick). The server writes each moment as a token, as on the card: "Done. Until [[2026-11-20T05:30:00Z]] I will approve Ashish's calendar read requests for you and refuse Ashish's write requests. From [[2026-11-20T05:30:00Z]] to [[2026-11-20T07:30:00Z]] I will refuse them all." An owner in India with a US English browser sees "Until 11 AM today ... From 11 AM today to 1 PM today ...". The wording beyond the note's example is listed in `10-plan.md`, step 4.
  - Step 5 calls `Done` with a "now" that is not earlier than the saved rows' `starts_at`. An empty `from` is filled by the database's `NOW()`, which can be a second ahead of Go's clock.
- **Edit** goes back to Claude, which asks what to change. As built in step 5, Claude gets the Hop note "The owner clicked Edit on the card. Nothing was saved. Ask what to change."
- **Give up** closes the conversation. The owner can start a new one. As built in step 5, Hop's line is stored as a `give_up` message, the conversation becomes `given_up`, and its saved state is cleared.

## What the Haiku test showed

Run on 2026-11-23: 7 conversations, 24 model calls, no API errors. The local test run ran the same trial three more times (70 calls), and the whole flow once with the prompt changes (51 calls).

| | Result |
|---|---|
| SDK v1.52.0, the version hop pins | Worked unchanged. No upgrade needed |
| Cost | About a tenth of a cent per rule |
| Speed | 1.2 to 1.4 s per model call in the middle case, over four runs. One owner message took 1 to 4 calls, so about 1 to 7 s. The first call after a start was slower, 8.8 to 9.9 s, so the first message took 12 to 15 s |
| Thinking blocks | Came back with empty text. Passing them back unchanged worked, also after the history was saved as JSON and loaded again, and in the flow test across separate processes |
| Right first time | Plain deny, missing time, two people with one name, a question off the topic, "remove my rule" |
| Never as the trial expected | Conversation 4 ("unless I'm home") and conversation 5 ("project falcon"), in 4 of 4 runs of the trial prompt. For conversation 5 the trial's expectation was wrong: listing the resources is right (Ashish, 2026-11-24) |
| Needs prompt work | Changes 2 and 3 under "The system prompt" (conversations 4 and 2). Change 1 comes from the prompt's own rule, not from a run |

The outcome and the handed-over preset were the same in every run. The wording was not: the question about write came in 2 of 4 runs. So a test checks outcomes and presets, and a wording check needs several runs.

One gap is in the tested prompt and check, not in a run. "Always" and "no time given" were both written as an empty `until`, and the check accepted an empty `until`, so code could not catch a forgotten time. That is why `until` now takes the word `forever` and an empty `until` fails the check.

**Left for later:** a full rule takes about 4 model calls in a row. Giving Claude the owner's connections and resources up front would cut that to about 2. Letting `valid_preset` hand over on ok would save one more: in 12 of 12 finished rules, `submit_preset` repeated the preset `valid_preset` had just passed. It is not needed at this cost and speed.

## Tracing

- Eino calls a hook when a node starts and another when it stops: the end hook when it returns, the error hook when it pauses or fails, and a fresh start hook when a paused node resumes. One file turns those into OpenTelemetry spans and sends them to Phoenix. It was about 180 lines in the test. A pause reaches it as an error (`compose.IsInterruptRerunError` on the node, `compose.ExtractInterruptInfo` on the graph), so the span is closed and marked OK, not failed. As built in step 6, the file is `rules/tracing.go`, 195 lines. A paused span's output is `{"paused":"wait_decision"}` or `{"paused":"wait_reply"}`. Confirmed in the local check: in a trace that ends in a pause, every span is OK, and the resumed wait node gets a span of its own in the next trace.
- Model calls and tool runs do not come from Eino's hooks, because they are plain Go code inside the `llm` node. The node raises them itself: `callbacks.ReuseHandlers` with a `RunInfo` of `ComponentOfChatModel` or `ComponentOfTool`, then `callbacks.OnStart`, `OnEnd` or `OnError`. That is about three lines per call site. As built in step 6 (`rules/graph.go`), a model call's span is named `claude`, and a tool run's span is named after the tool. A tool run has only `OnStart` and `OnEnd`: an error result is Claude's to read, so its span is OK with the text (my pick).
- One trace per owner message. Inside it: one span per node, one per model call (model, tokens, time, tool calls), and one per tool run. Every span carries `session.id`, set to the conversation id. That ties the traces of one conversation together in Phoenix (tested). On a resume the owner's input is passed to `Invoke`, so the trace shows what the owner sent. Span names come from `compose.WithNodeName` and `compose.WithGraphName`. As built in step 6, Accept and Edit make a trace too, so it is one trace per owner message or click. The root span is `rule_flow`. `turn.invoke` passes what the owner sent as the input, on a resume too, where Eino gives it only to the hooks. Confirmed in the local check: four owner actions gave four traces in one Phoenix session, each root showed what the owner sent, and every span had the conversation id.
- On the server Phoenix runs as a container, next to Hop's own container (Ashish, 2026-11-25). Nothing was built for the server in step 6. The setup is step 6b in `10-plan.md`. While its sign-in is off, Phoenix listens on its own machine only (localhost), has no public address and is not put behind Caddy (Ashish, 2026-11-24). Once one domain serves both Hop and Phoenix, its sign-in is on and Hop sends a key with its spans (Ashish, 2026-11-25). As built in step 6b, the container setup is in `deploy/docker/`, and the server container sends its spans to `http://phoenix:6006/v1/traces` on the private network. In the domain way, `compose.domain.yaml` sets `OTEL_EXPORTER_OTLP_TRACES_HEADERS` to `Authorization=Bearer%20` plus `PHOENIX_API_KEY` from `.env`, a system key made once in Phoenix's page, and OpenTelemetry sends it with every export, with no Go change.
- **Phoenix settings that worked locally** (image `arizephoenix/phoenix:version-22.0.1`):
  - The port is published as `-p 127.0.0.1:6006:6006`. The docs' `-p 6006:6006` listens on every interface. Step 6 used `-p 127.0.0.1:6116:6006`, and Phoenix did not answer on the computer's network address (confirmed).
  - One port is enough. The collector is at `/v1/traces` on the web port. Confirmed in step 6.
  - This image turns sign-in on by default, and then refuses every span with 401. So sign-in is turned off with `PHOENIX_ENABLE_AUTH=false` (Ashish, 2026-11-24). That is safe only because the port is on localhost. Confirmed in step 6: the page Phoenix serves says sign-in is off, and the spans were taken.
  - Phoenix 22 also switches on web analytics, an agent assistant, an MCP server and code sandboxes. Four settings keep the data on our server: `PHOENIX_TELEMETRY_ENABLED=false`, `PHOENIX_DISABLE_AGENT_ASSISTANT=true`, `PHOENIX_ENABLE_MCP_SERVER=false`, `PHOENIX_ALLOWED_SANDBOX_PROVIDERS=NONE`. In step 6 the page Phoenix serves showed the agent assistant and the MCP server off. Telemetry and the sandboxes were set, but what Phoenix does with them was not checked. Found later in Phoenix's source: Phoenix 22 also downloads web fonts, model prices and its sandbox runtime from the internet unless `PHOENIX_ALLOW_EXTERNAL_RESOURCES=false`. These are downloads, not trace data. The container setup sets it to `false` (step 6b).
  - Phoenix keeps traces for 30 days (Ashish, 2026-11-24). By default it keeps them forever. The Phoenix spike's report names the setting from Phoenix's docs: `PHOENIX_DEFAULT_RETENTION_POLICY_DAYS`, where 0 means forever. So it is set to 30. The spike did not test it. Step 6 confirmed what can be seen at once: Phoenix's own API shows the policy "keep 30 days" on every project. Not confirmed: that a trace is deleted after 30 days. The sweep runs once a week (Sunday 00:00 UTC), so a trace lives 30 to 37 days. Phoenix reads the setting only when it creates its database the first time (Phoenix's source, not tried), so it must be set before the first start.
- **Hop's setting** is `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`, with the full address including `/v1/traces`. Without the path the spans are lost (405). Tracing is off when the setting is empty. It must also be off when the setting is not a valid address, so the file checks the address itself. Without that check the exporter quietly sent to `https://localhost:4318` instead (tested). The check was not built in the test. As built in step 6, `StartTracing` in `rules/tracing.go` checks it: `http` or `https`, a host, and a path that ends in `/v1/traces` (my pick: the end of the path, so a Phoenix behind a longer path works too). Empty is off with no log line. Anything else is off with one warning that does not repeat the value. `config.go` reads the setting, trimmed, and the exporter gets the checked address (`WithEndpointURL`), so it sends there and nowhere else. `TestTracingChecksTheEndpoint` refuses 10 bad values and takes 3 good ones.
- Tracing never slows a request: with the collector down or hanging, the flow gave the same output at the same speed. At shutdown the flush waits for its deadline, so the server gives it about one second (my pick). As built in step 6, spans leave through OpenTelemetry's batcher with its defaults, and `main.go` gives the flush one second, then logs "tracing: spans lost at shutdown". `TestTracingNeverSlowsATurn` holds it with the fake model: with tracing off, with a closed port and with a collector that takes the request and never answers, the output is the same and the turns take the same time. With the hanging collector the flush stops at one second. Confirmed in the local check with Phoenix stopped. `main.go` itself has no test.
- OpenTelemetry is pinned at v1.46.0, the newest that keeps `go 1.25`. v1.47.0 needs Go 1.26. It moves `golang.org/x/crypto` and `golang.org/x/text` up and adds about 9 MB to the binary. As built in step 6: `otel`, `otel/sdk`, `otel/trace` and `otlptracehttp` at v1.46.0, and `go.mod` still says `go 1.25.0`. `golang.org/x/crypto` moved from v0.46.0 to v0.55.0. `golang.org/x/text` came back as an indirect line, v0.41.0, after step 1 had removed it. The binary grew by 7.9 MB.
- Traces hold rule sentences and connection names. They stay on our server. As built in step 6, a trace holds what the owner typed, Claude's replies, Hop's notes, the presets, and the usernames and display names that `check_if_connection` returns. The card's sentence and the "Done" sentence are not in a span (seen in the local check). The system prompt and the tools are left out. No key or password: a test holds the spans and the log to it, and the local check found none. The address check takes any host, so "on our server" rests on the setting's value.
- Each step is also written to the normal log with `slog`. As built in step 6, it is one Info line, "rule flow step", per span, with tracing on or off: the conversation id, the step, `ok`, `paused` or `error`, and the milliseconds. A model call adds the model and Anthropic's four token counts, and a failed step adds the error. No owner words and no names.

The span fields are the OpenInference ones (`openinference.span.kind`, `llm.model_name`, `llm.token_count.*`, `tool.name`, `input.value`, `output.value`). Phoenix read all of them back in the test. As built in step 6, there are also `session.id`, `input.mime_type` and `output.mime_type`, `llm.provider` and `llm.system` (both `anthropic`), `llm.token_count.prompt_details.cache_read` and `cache_write`, and `llm.output_messages.0.message.*` with the tool calls. `llm.token_count.prompt` counts the cached part too, as OpenInference does (my pick). The project is `hop-rules`. The unit tests are the 12 in `rules/tracing_test.go`, with an in-memory span exporter and the fake model. Confirmed in the local check: Phoenix read all the fields back.

## Gotchas found in the trials

- **The pause id changes on every pause,** and also on a call with a wrong or old id: Eino pauses again, rewrites the state and returns a new id, so the live card stops working. So a non-matching id is turned away in SQL before Eino is called. After every call that pauses, store the id that call returned (`InterruptContexts[0].ID`).
- **A pause comes back from `Invoke` as an error.** Check `compose.ExtractInterruptInfo` first.
- **Eino writes the saved state once, at the pause,** never when the graph ends, and nothing on a failed turn. So the old state stays valid for a retry.
- **A finished run's saved state is not deleted by Eino,** and using an id again quietly continues the old state. Use a new id per conversation and delete the state when the conversation ends. Never call Eino for a conversation that is not open: after the state is deleted, a late call starts a new run and saves a new state.
- **The saved state holds a second, graph-level id.** Resuming with it replaces the whole state with no error. Resume only with `InterruptContexts[0].ID`.
- **`WithMaxRunSteps` counts per call and fails hard** with "exceeds max steps". Set it well above the budgets, as a last guard.
- **State types must be registered by name** (`schema.RegisterName`), or the first pause fails with "unknown type" and nothing is saved. The name is permanent: another name makes every open conversation fail to load. Adding a field is safe. Removing a field drops its data silently. Never change a field's type under the same name.
- **A saved state is tied to the graph's name and the wait nodes' names.** Renaming either breaks open conversations, so close them when a name changes.
- **On resume the paused node gets an empty input,** not its first one. Keep what it needs in the state.
- **`compose.WithForceNewRun()` only works as the last option.** Given earlier, it is ignored.
- **The saved state is readable JSON,** with keys in a new order on every save. So two saves cannot be compared by bytes or hash.
- **Double clicks:** Eino does not guard them. Two resumes of one pause both run in full. The turn is claimed with one SQL update that only succeeds when the pause id still matches (tested: two clicks at the same moment, exactly one won).
- **As built in step 5,** each of these is handled in code. The pause id comes from the row, never from the app, and the claim runs before Eino is called. The conversation id is the checkpoint id, and the saved state is cleared when the conversation ends. `WithForceNewRun` is not used, because every conversation has a new id. `WithMaxRunSteps` is 40. The names that must not change are the graph's, `rule_flow`, the wait nodes', `wait_reply` and `wait_decision`, and the three state types' (see "State kept for one conversation"). A comment at the top of `rules/graph.go` says so.
- **A content block type the pinned SDK does not know** makes its `ToParam` panic. Found in step 5. So `llm` fails such a call before `ToParam`, and the owner gets "Something went wrong on my side. Please try again."

## Tests

- **The checks, the combiner and the "Done" sentence:** plain unit tests. No model, no database. A block on read gives one preset and one row, not two. As built in step 4: `TestCheck` (every row of the checks table and of the least-access table), `TestCombine` (every row of the card table and every example card in the notes), `TestCardWithABlockOnReadAndAnAllowOnWrite`, `TestABadStoredNameGivesTheUsernameAlone`, and `TestDone` (the overlap example and more, each with the rows newest first and oldest first). `TestEverySentenceWritesTimesOnlyAsTokens` checks that no sentence holds a time outside a token, for every resource, permission, access and kind of time span.
- **What a rule covers:** a write request is refused by a deny on read, and a newer allow on write wins over it. The same cases run through the Go helper and through the answer query on the test database, and both must agree (my pick). As built in step 4, the MySQL test `TestRuleAnswerQueryPicksTheNewestCoveringRule` runs `AnswerAt` on the rows `List` returns, on its 14 cases, and requires the same answer as the SQL for read and for write.
- **The graph:** a test with a fake Claude node that walks every route, both budgets and give up, with the state saved in the test database. It also covers the guards: a double click, a stale card, a dead turn and a failed call.
  - As built in step 5, seven MySQL tests in `rules/conversation_test.go` drive the service and the handler with a scripted fake model: `TestRuleConversationWalksEveryRoute`, `TestRuleConversationGivesUp`, `TestRuleConversationBudgets`, `TestRuleConversationFailedTurnsGiveTheTurnBack`, `TestRuleConversationGuards`, `TestRuleConversationAcceptSavesTheCard` and `TestRuleConversationEndpoints`. `TestRuleConversationFinishSavesBothOrNeither` in `repository` shows that a card whose second rule cannot be saved saves nothing. All eight are in CI's list of required MySQL tests. Besides the routes and the budgets, they cover a double click, a stale card, a dead turn, a restart between two messages, one open conversation per owner, only the owner, the daily limit, every kind of failed turn, a late Accept, a connection removed while the card sat or while Accept ran, and over 64 KB of owner words.
  - Unit tests with no database: `TestToolsAnswerFromTheOwnersData`, `TestSystemPromptHoldsTheDefinitions`, `TestPromptHashFollowsThePromptAndTheTools`, `TestRuleConversationBodiesAreChecked`, `TestRuleEndpointsWhenOffOrWithNoIdentity` (now with the five endpoints), and new cases in `TestCheck`. The four tests of `llm/rules_test.go` run against a stand-in for the Claude API on this machine, with no key: `TestRuleModelSendsTheSettings`, `TestRuleModelHistoryRoundTrip`, `TestRuleModelErrors` and `TestRuleModelStopsAtTheDeadline`.
- **The real node:** the eight test conversations, run only when a key is set. They are the seven of the trial, with the expected answers settled by Ashish on 2026-11-24, and the new content rule above. Each runs three times and is judged on the outcome and the preset (my pick). A wrong outcome ends with a non-zero exit. The trial always exits 0, so it cannot fail. Three runs cost about 1.5 cents. It is not part of CI.
  - As built in step 5, it is `TestLiveRuleConversations` in `rules/live_test.go`, behind the build tag `live`, so `go test ./...` and CI never see it. Not "when a key is set": a test that skips would fail CI. How to run it is at the top of the file: a fresh `hoptest` and a clean environment. It reads the key and `RULES_MODEL` through `config.LoadConfig` and refuses any model but `claude-haiku-5-5`. It uses only `hoptest`, fixes the owner's clock at 10:00 +05:30 on the next day, and stops at 150 model calls in one run (my picks). "Card" means the state is `waiting_for_decision` with one preset, whose username, resource, permission, access and `until` are as expected, with `from` and `left_over` empty. "Ask" means the state is `waiting_for_owner` and the last message is not a failure line. Conversation 5 must name all five resources, and conversation 8 must say "do that yet".
  - It passed in all four live runs of the build: 24 of 24 conversation runs each time, 60 to 62 model calls and 100 to 120 seconds per run. Seen in the runs: conversation 2 asked about write and the time in one message, conversation 4 went straight to the card after "until 6pm today", and once Claude wrote the owner's current time into `from` and `Check` cleared it.
