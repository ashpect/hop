# Policy Addition

Last discussed edit on 2026-12-15.
The short version of the whole product is in `00-overview.md`. What a rule does once it exists is in `04-grants.md`.

## The idea

- The owner writes a rule in plain English.
- A fixed grammar cannot ask back. A sentence it does not understand is an error, and it stays an error. An LLM can ask a follow-up question, so the owner gets a conversation instead.
- The LLM does not decide what a rule looks like. It fills in a **preset**: a small fixed form with a person, a resource, an action, allow or deny, and a time span.
- The sentence the owner approves is not written by the LLM. A piece of code called the **combiner** writes it from the preset's fields and pushes it into the chat itself. The form is fixed, so that sentence always says exactly what will be saved.
- Nothing is saved until the owner accepts that sentence. So every rule in the database was approved by a human.

## Words used here

- **Connection:** a person the owner is connected to. It works like social media: you search a username and ask to connect, and once they accept you are connections. They are not called friends, because "friends" will be a built-in group in later versions.
- **Resource:** one thing the owner can share: a file or a folder in the hop folder, or something an agent set up (`02-resources.md`).
- **Action:** what can be done on a resource. A file or a folder has read, ask and write. A custom resource has its own list.
- **Access:** allow or deny.
- **Intent:** what the owner wants from a message, such as adding a rule or removing one.
- **Definitions file:** one file that lists the intents and the three actions of a file. The system prompt and the checks both read it. Which resources an owner has, and the actions of a custom resource, come from that owner's list, not from this file.

## The rule (the preset)

```
{
  "Name":       "Sara",
  "Username":   "",
  "Resource":   "calendar",
  "Action":     "read",
  "Access":     "deny",
  "From":       "2026-11-19T12:00:00Z",
  "Until":      "2026-11-19T12:30:00Z",
}
```

- `Name` is the name as the owner typed it.
- `Username` is empty at first. Code fills it when exactly one connection matches the name. The LLM never fills it.
- `Resource` and `Action` are identifiers (summary in "Words used here"). More details in `02-resources.md`.
- `Access` is `allow` or `deny`. If the owner asks for several rules in one sentence, several presets are made and sent to the combiner.
- `From` and `Until` are exact moments, stored in UTC.
- An empty `From` means the rule starts when the owner accepts.
- `Until` is a moment, or the word `forever`. The LLM writes `forever` only when the owner said always, never, forever or the like.
- An empty `Until` means no time was given. It fails the check, and Hop asks "For how long?".
- "Never" is `Access: deny` with `Until: forever`. "Always" is `Access: allow` with `Until: forever`. In the rules table, forever is stored as an empty end time. There is no special value such as -1 or 00:00 to 24:00.


| Owner says | Access | From | Until |
|---|---|---|---|
| "Never let Sara see my calendar" | deny | time rule is applied | forever |
| "Always let Dana read my notes" | allow | time rule is applied | forever |
| "Don't let Sara see my calendar until 6pm" | deny | time rule is applied | today 18:00 |
| "Dana can edit my calendar tonight from 9pm to 6am" | allow | today 21:00 | tomorrow 06:00 |

## Intents come first

Before anything else the LLM finds the intent of the message. The intents are listed in the definitions file.

| Intent | When | What happens |
|---|---|---|
| add_rule | The owner wants to allow or block someone | The flow below |
| remove_rule | The sentence talks about a rule itself: "remove my rule about Sara" | The LLM fetches the rules about Sara with the `fetch_rule` tool, fills a remove preset and sends it to the combiner. The combiner shows a revoke card in the chat. On Revoke the rule is revoked. On Edit, Hop asks what to change. |
| Something else | A question, or anything not about rules | Hop says what it can do |

"Don't let Sara see my calendar" is always add_rule with deny. It never means remove_rule.

`remove_rule` preset:
```
{
  "Rule": "sara_k-calendar-read-deny-12"
}
```

- `Rule` is the rule's name in English words. Code gives each rule its name when it is saved: the person's username, the resource, the action, allow or deny, and the rule's number. The number keeps two equal rules apart.
- The LLM gets the names from `fetch_rule`. It copies one from there and never writes one.
- "Remove my rules about Sara" can name several rules. Each gets its own preset, they go on one card, and one Revoke revokes all of them or none.

| Check | Yes | No | Follow-up |
|---|---|---|---|
| Rule | The name is an active rule of this owner | No such rule, or it has ended or was revoked | Several rules fit what the owner said |

The card shows each rule in its fixed wording, with Revoke and Edit. Under it the combiner says what follows:

- If the rule made a grant that is still live: "Sara's grant on calendar ends with it."
- Otherwise: "Sara's requests will come to you again."
- If an older rule still covers that time, the card names it, because it answers again from now on.

On Revoke the rule stops answering and stays as history, and the grants it made end (decision 14 in `00-overview.md`). Revoke in the rules list does the same with one click.

## The flow

1. **LLM.** It reads the conversation, finds the intent, and fills the preset. It talks with the owner and asks follow-up questions for as long as it needs. The LLM can use the tools listed under Tools. When the preset is filled to the best of its knowledge, it calls the `valid_preset` tool. If the tool says the preset is bad, it gives the reason, and the LLM decides whether to fix it or to ask the owner.
2. **Combiner.** It checks the preset again with the same code as `valid_preset`.
   - **Bad preset:** it goes back to the LLM with the reason and the valid choices. This is loop 1.
   - **Good preset:** the combiner writes the card's sentence in fixed wording and pushes it into the chat itself. The LLM does not write that sentence and does not call a tool for it.
3. **The card, and waiting.** The card has two buttons, Accept and Edit. Edit goes back to the LLM with what the owner said. This is loop 2. After an Edit, Hop asks what was wrong and what to change, and an answer may change any part of the rule.
4. **Save.** On Accept, exactly the rule on the card is saved. Nothing is saved before this point.
5. **Give up.** When a loop runs out of budget, Hop says "I could not understand the policy, sorry" and closes the conversation. A button to start a new conversation appears.

The app sends the owner's current time with every message, so "6pm" and "tomorrow" can be turned into exact moments.

A rule can also start from a request. "Set a rule" on a request card opens the rule screen and puts a short sentence about that request into the chat box. The click sets no rule. The owner sends the sentence or changes it, and the flow above runs as always. It is only a shortcut in the app.

### The card's wording

The card is headed "This is what will be saved". The combiner writes the sentence from the fields, always in the same order: the name and username, can or cannot, the action, the resource, and the end.

| Rule | The card says |
|---|---|
| Allow read | "Dev Mehta (dev) can read your project-atlas until 14 March." |
| Deny read | "Sana Kapoor (sana) cannot read or write your project-atlas, with no end." |
| Allow ask | "Aditya Rao (aditya) can ask about your project-atlas until Friday 18 Dec." |
| Deny write | "Dev Mehta (dev) cannot write to your project-atlas, with no end." |
| An action of a custom resource | "Aditya Rao (aditya) can read event titles on your Calendar until 6 PM today." |

`forever` reads "with no end". The rules list shows the same sentence. A rule that starts later puts the start before the end, as in "from 9 PM today until 6 AM tomorrow".

### Budgets

- **The owner and the LLM talking:** no budget. Follow-up questions are free.
- **Loop 1, combiner back to the LLM:** its own budget. A good starting value is 2, since this loop runs without the owner.
- **Loop 2, Edit back to the LLM:** its own budget, 4.

## The checks

`valid_preset` and the combiner run the same list. The list is meant to grow.
For the add_rule check : 

| Check | Yes | No | Follow-up |
|---|---|---|---|
| Person | Exactly one connection matches, and the name is a word the owner typed | No connection has that name | Several connections match |
| Resource | It is one of the owner's resources | No such resource | A similar one exists and the LLM wants to confirm |
| Action | The resource has it | The resource does not have it | It is unclear which one is meant |
| Time | A real moment that is not in the past, or `forever`. A `From` equal to the moment the owner typed counts as empty | | Missing, unclear, a wrong date, or already past |
| Access | `allow` or `deny` | | `unclear` |

If a rule names an action that is switched off, Hop says so before the card: "Write is off on project-atlas, so nobody can request it yet. Save the rule anyway?"

Three rules hold for every check:

- **The LLM may ask a follow-up at any time. Only code says yes.** The LLM uses its own judgment to fill the preset, for example that "schedule" means calendar. Code then confirms each field is real.
- **An unclear value never passes.** It always leads to a follow-up.
- **The name must be a word the owner typed.** With two Saras, the LLM cannot make the preset pass by picking one. It has to ask.

## When something is left out: least access

Hop gives the least, and gives more only when a human confirms.

| The owner left out | In a deny | In an allow |
|---|---|---|
| The action | Hop blocks every action of the resource | Hop gives read only, then asks: "Read is given. Do you also want to give write?" On a resource that has no read, Hop asks which action is meant |
| The time | Hop asks: "For how long?" | Hop asks: "For how long?" |

A deny that names read blocks write too. It does not block ask: the owner can refuse the file and still answer questions about it.

Code enforces the time question: an empty `Until` never passes the check.

## What Hop says

| The sentence has | Hop does |
|---|---|
| Something it cannot track ("until I come online next", "unless I'm home") | Says it cannot track that and asks for a specific time |
| Several connections with that name | Lists them: "Which Sara do you mean: sarahhh or sara_k?" |
| A name no connection has | Says so: "I don't find Sarah among your connections." |
| No resource it knows | Names the closest ones: "I don't find 'meetings'. Did you mean meeting-notes.md or calendar?" |
| An action the resource does not have | Lists that resource's actions: "Contacts only has read. Do you want read?" |
| A time that makes no sense ("until 6pm" typed at 7pm) | Asks whether today or tomorrow is meant |
| No clear allow or deny | Asks: "Do you want to allow Sara, or block her?" |

Some sentences cannot become a rule however they are reworded. Asking again does not help, so Hop says "Sorry, I can't do that yet" and says what it can do.

- Rules about content: "nothing about Project Falcon"
- Repeating times: "every night", "weekdays only"
- Rules for everyone or for a group

### An example

- **Owner:** "Don't let Sara see my calendar until I come online next."
- **Hop:** "I can't track when you come online. Can you give me a specific time?"
- **Owner:** "6pm."
- **Card:** "Sara Khan (sara_k) cannot read or write your calendar until 6pm today", with Accept and Edit.
- **Owner:** clicks Accept, and the rule is saved.

## One sentence, two rules

"Sara can read my documents but never edit them" is an allow and a deny. The checks run once for each preset. The card lists both, and one Accept saves both or neither.

## When rules overlap

**The newest rule wins.** Where two rules about the same person, resource and action overlap in time, the one accepted later answers. The older rule still answers for the time the newer one does not cover.

Example: at 10:00 the owner says "Don't let Ashish read my calendar for 3 hours" and then "Let Ashish read my calendar for 1 hour". If Ashish sends a request before 11:00, the allow rule approves, and he gets a grant for the period his agent names, never past 11:00. From 11:00 to 13:00 his requests are refused. Said in the other order, they are refused for all three hours.

Hop shows this before the second rule is saved. The card has two statements: the new rule, and what changes for the older one ("Until 11:00 this rule answers, not your rule that blocks Ashish until 13:00"). The older rule itself is not changed. If the owner clicks Edit, Hop asks what to change.


- A new deny rule ends a grant the person already holds. If the deny starts later, the grant is cut to end when the deny starts. The card shows this before the owner accepts. Showing what follows from a rule is the combiner's job.
- A new rule that repeats an older one is saved as it is.

## After Accept

After Accept the new rule shows at the top of the active rules with "Added just now." and one line on what Hop will answer from now on: "hop will approve Dev's read requests on project-atlas for you." When rules overlap, that line covers each stretch of time: "Until 11:00 hop will approve Ashish's calendar read requests for you and refuse his write requests. From 11:00 to 13:00 hop will refuse his read and write requests." Hop says the same after a rule is revoked, because an older rule may answer again.

The rules list shows every rule in the card's fixed wording, which is the combiner's sentence, and not the sentence the owner typed. Both are stored with the rule.

## How rules are stored

One row per accepted rule. A row is never edited, split or merged. It is only revoked, with the time, and stays as history. The row id is the order: a bigger id was accepted later.

The example from "When rules overlap", as stored. The table name is not decided, and `rules` is used here:

| id | owner | sender | resource | action | access | starts_at | ends_at | status |
|---|---|---|---|---|---|---|---|---|
| 1 | you | ashish | calendar | read | deny | 2026-11-20 04:30 | 2026-11-20 07:30 | active |
| 2 | you | ashish | calendar | read | allow | 2026-11-20 04:30 | 2026-11-20 05:30 | active |

- Times are UTC. For an owner in India, row 1 is 10:00 to 13:00 and row 2 is 10:00 to 11:00.
- Row 1 blocks read, and blocking read blocks write. So row 1 also answers write requests, and there is no second row for write. For a write request, row 1 and any rule about write are compared, and the newest wins as always. It does not answer ask requests.
- `starts_at` and `ends_at` are the preset's `From` and `Until`. An empty `From` is filled with the moment the owner accepted. `forever` is stored as an empty `ends_at`, which means no end.
- `sender` is the preset's `Username`. `owner` and `sender` are stored as user ids, and names are shown here for reading.
- Resources are stored with an English identifier.
- Each row also keeps two sentences: the one the owner typed, and the combiner's sentence from the card. They are left out of the table above to keep it narrow.
- The table lives in Hop Main.
- Saving a rule is one insert. Saving a deny rule also ends or cuts the grants it covers (decision 12 in `00-overview.md`).
- Answering a grant request is one query: among the rows that are active and cover this moment, take the one with the biggest id. `status` is `active` or `revoked`. The query runs only when the person holds no grant.

```sql
SELECT access FROM rules
WHERE owner = ? AND sender = ? AND resource = ?
  AND (action = ? OR (? = 'write' AND action = 'read' AND access = 'deny'))
  AND status = 'active' AND starts_at <= NOW() AND (ends_at IS NULL OR ends_at > NOW())
ORDER BY id DESC LIMIT 1;
```

- No row means no rule covers this moment, so the owner gets the notification (`04-grants.md`).
- What the rules answer over time ("approve until 11:00, then refuse until 13:00") is not stored. One function works it out from the rows. It is used for the line shown after Accept, and to end a grant where a later deny starts (decisions 11 and 12 in `00-overview.md`). A rule-made grant is made for the period the asker names, and never past its rule's end.
- Grants are stored separately, as today (`04-grants.md`).
- Splitting the older row on save was considered and dropped. It gives the same answers, but it needs 2 to 4 writes per save, MySQL has no built-in split and cannot reject overlapping rows, and it cannot handle repeating hours later.

## The three parts and where they run

- **Compiler:** the LLM that finds the intent, turns the owner's sentence into the preset's fields, and asks when something is missing.
- **Combiner:** the code that checks the preset, writes the card's sentence from its fields, and pushes the card into the chat.
- **Attacher:** the code that saves the accepted rule and answers grant requests with it.

All three share one small package that defines the preset. They only touch a rule through that package, so the rule's format can be changed later by changing the package and the three parts that use it.

All three run inside Hop Main, as one flow. The tools, the checks and the save all read or write Hop's database, so no separate service sits in between, and the policy service is not used for rules. Answering a grant request with a rule needs no LLM.

## Tools

The LLM has these in Version 1:

| Tool | What it gives |
|---|---|
| `check_if_connection` | Whether a name is one of the owner's connections, and which ones match |
| `get_user_resource` | The owner's resources (`02-resources.md`), found by name, custom ones too |
| `get_resource_actions` | The actions of one resource, each with a short description |
| `valid_preset` | Whether a preset passes the checks, and if not, why |
| `submit_preset` | Hands a preset that passed `valid_preset` to the combiner. It carries the preset only, never the card's sentence |
| `fetch_rule` | The owner's active rules about a person or a resource, each with its name and its card sentence |

These two exist for later. The LLM does not get them in Version 1:

| Tool | What it gives |
|---|---|
| `check_if_exists_in_previous_grant` | Whether the owner gave this username a grant before, with a little detail about it |
| `check_global_valid_username` | Whether a username exists on Hop at all |

