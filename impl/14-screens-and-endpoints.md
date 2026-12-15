# Build: screens and endpoints

Written 2026-11-23. What changes in the web app, the HTTP endpoints, the MCP tool and the daemon. The daemon is changed last, in its own step, to fit the server (step 7 in `10-plan.md`). The look stays the one in `design/hop-final.dc.html`.

The new endpoints follow the style of the signed-in web API already in `internal/server/routes.go`: each path starts with `/api/v1`, the caller comes from the login token, and an action is a POST with a small JSON body.

## Endpoints

### New

| Method and path | Does |
|---|---|
| `GET /connections` | The caller's connections, the requests waiting on them, and the requests they sent. As built, this is one list, ordered by username, with a state on each row: `connected`, `received` or `sent` (my pick) |
| `POST /connections/request` | Ask a username to connect |
| `POST /connections/accept` | Accept a request |
| `POST /connections/decline` | Decline a request, or cancel one you sent |
| `POST /connections/remove` | Remove a connection, with everything `13-requests-and-grants.md` lists |
| `GET /rules` | The caller's rules, newest first. As built, active and revoked rules come in one list, `{"rules": [...]}`. Each rule has `id`, the person's `username` and `name`, `resource_type`, `permission`, `access`, `starts_at`, `ends_at` (empty means forever), `status`, `card_sentence`, `typed_sentence`, `created_at` and `revoked_at`. No owner or sender id, and no email (my pick) |
| `GET /rules/detail?id=` | One rule, for the rule page. As built, the same object as in the list, on its own. An unknown id and someone else's rule both answer 404 "rule not found", so nobody can probe whether a rule exists (my pick). The rule page takes the rule's live grants from `GET /grants` (my pick) |
| `POST /rules/revoke` | Revoke a rule. A block on read is one row, so one Revoke revokes that one row (Ashish, 2026-11-24). The reply carries Hop's sentence saying what it will answer from now on, made by the same function as after Accept. The screen where Revoke was clicked (the rules list, the rule page or the Person page) shows it once. As built in step 4, the body is `{"id": 12}` and the reply is `{"sentence":"Done. ...","status":"revoked"}`. The sentence is the "Done" sentence about the revoked rule's person and resource, with each moment as a token. The body carries no time, because the server needs no time zone (Ashish, 2026-11-24). A `time` that an older app still sends is ignored (my pick). The web app shows the sentence in a toast, through the renderer below. A second revoke gives the same reply and changes nothing. Someone else's rule answers 404 (my pick) |
| `GET /rules/conversation` | The caller's open conversation with its messages, or nothing. As built in step 5, `{"conversation": {...}}` or `{"conversation": null}`. It first closes a dead turn, a conversation idle for 24 hours, or one begun under another prompt, with no message. The conversation has `id`, `state` and `messages`, oldest first. `state` is `waiting_for_owner`, `waiting_for_decision`, `running`, `saved`, `given_up` or `closed`. Each message has `id`, `role` (`owner` or `hop`), `kind` (`text`, `card`, `done` or `give_up`), and `text`, or `card` with `id`, `sentences` and `showing`. `showing` is true only on the card now showing. The presets, the pause id, the saved state and Claude's history never leave the server (my pick) |
| `POST /rules/conversation/message` | Send an owner message. Starts a conversation when none is open. The body carries the text and the app's current time. As built in step 5, the body is `{"text": "...", "time": "2026-11-24T18:00:00+05:30"}`. The text is trimmed and may have 1 to 1000 characters. Only the time's UTC offset is used: the moment is the server's clock. A message while a card shows counts as Edit. The reply comes when Hop has answered, within 100 seconds, with the whole conversation. Errors, in this order: 400 "Invalid JSON payload", "text is required", "text must be at most 1000 characters", or "time must be the app's current time in RFC 3339 with its UTC offset, as 2026-11-24T18:00:00+05:30"; 429 "you can send 200 rule messages in 24 hours, try again later"; 409 "a turn is already running" |
| `POST /rules/conversation/accept` | Accept the card. The body carries the card's id. As built in step 5, the body is `{"card_id": "..."}`. It saves exactly the rules of the card now showing, and the reply has the state `saved` and Hop's `done` message. Errors: 400 "Invalid JSON payload" or "card_id is required"; 409 "a turn is already running"; 409 "not the card now showing", for no open conversation, a stale card, a second click, or another owner's card. As built in the Version 1 fix round, the daily limit is checked after the body and before the card, so a click also gets 429 "you can send 200 rule messages in 24 hours, try again later", and a click whose turn fails counts as one message |
| `POST /rules/conversation/edit` | Click Edit on the card. The body carries the card's id. As built in step 5, the same body and errors as Accept. Claude then asks what to change |
| `POST /rules/conversation/close` | Drop the open conversation, for "New rule". As built in step 5, it has no body and answers `{"conversation": null}`, also when nothing was open. While a turn runs it answers 409 "a turn is already running", so every message is counted and two turns never run side by side (my pick) |

As built in step 5, every reply of the five conversation endpoints carries the whole conversation (my pick). A turn that fails is still 200: Hop's last message is "Something went wrong on my side. Please try again.", or "I can only help with access rules." when Claude declines, and the state is as before. On a conversation's first message it is `closed`.

The four connection POSTs name the other person by `username` in the body. Each answers with that person's username, name and new state (my pick).

With `RULES_ENABLED=false` the three rule endpoints answer 503 "rules are off" (my pick). As built in step 5, the five conversation endpoints do too, before the body is read.

### Changed

| Path | Change |
|---|---|
| `POST /getUserByUsername` | Returns the username, the name and the connection state. **It stops returning the email.** Today any signed-in user can read anyone's email this way. As built, it also stops returning the id, and the state is one of `none`, `sent`, `received`, `connected`, or `self` for your own username (my pick) |
| `GET /grants` | Each grant says how it was made, and links its rule. No group grants. As built, each grant has `made_by`, `owner` or `rule`, and `rule_id`, which is empty unless a rule made it |
| `GET /hops` | On a hop the caller received, a request refused by a rule carries the rule's id. On a hop the caller sent it does not, so the sender sees only "Denied by the owner". The judge note goes. As built, a received, denied row also has `denied_by`: `rule` for a rule's deny, `owner` for the owner's reject, and empty otherwise, so the owner's log can tell the two apart (my pick). On a row the caller sent, `rule_id` and `denied_by` are always empty. `decision_basis` is never sent |
| `GET /requests`, `POST /requests/decide` | Only grant requests remain. Content reviews go |
| `GET /me`, `PUT /me` | No `policy_mode`. As built in step 4, `PUT /me` refuses a name that breaks the name rule with 400, and stores the cleaned name (D3 in `10-plan.md`) |
| `POST /register`, `POST /auth/clerk/complete` | As built in step 4, sign-up refuses a name that breaks the name rule with 400 "name must be 1-60 characters and use only letters, digits, spaces, dots, apostrophes or hyphens", and stores the cleaned name. Single sign-on cleans the name instead, stores it empty when nothing usable is left, and no longer names the account after its username |
| `POST /daemon/requests/{id}/decide` | The reply has no `kind`. As built in step 7b, the body is `{"decision": "approve", "ttl_hours": 1}` or `{"decision": "reject"}`, and the reply is `{"status":"ok"}`. It decides as the dashboard does, and nothing runs ("The daemon" below). The `hop_id` and the `run` answer of step 7 are gone |
| `GET /daemon/jobs` | The `honors_execute_authorization` flag is no longer read or stored. As built in step 7b, a job is only a request that may run, always `schema_version` 1, with no approval block. A poll that sends `asks=1` may get an ask instead: `{"ask": {"request_id", "sender", "sender_name", "scope"}}`, with no request in it |

### Removed

| Path | Why |
|---|---|
| `/policy`, `/policy/compile`, `/policy/rules`, `/policy/rules/revoke`, `/policy/rules/amend`, `/policy/feedback` | The old policy layer |
| `/groups` and everything under it | Groups return in Version 2 |
| `GET /daemon/policy/rules` | The daemon no longer checks rules |
| `POST /grants` | It was an in-memory mock. Access in advance is now an allow rule |
| `POST /requests` | It files a grant request against any username, with no connection check, and no page calls it (Ashish, 2026-11-24) |

## Screens

| Screen | Today | Version 1 |
|---|---|---|
| **Home** | "Needs you", "Who can reach you right now", last hops, a rail with two rules, and an "Ask my agent" tile | The same. Grants are labelled "approved" or "by your rule". Content-review cards go. "Add a friend" becomes a link to Discover. The "Ask my agent" tile goes: it is the built-in `remoteQuery`, which step 1 removes. As built, a grant's second line reads "approved" or "by your rule", then its age, and "rule" links to the rule page. A request your rule or you refused shows the log sentence in "What just happened". The rail "Your rules" shows your two newest active rules with Revoke and an "All rules" link, and is left out when there are none or rules are off (my pick). As built in the Version 1 fix round, the rail's "Asks you first" row, the ask card's "Just this once" pill and a fading grant's Extend button are gone: Version 1 has none of them. Revoking a grant says "Revoked. Your rule still answers {name}'s next request: revoke the rule to stop it." when a rule made it, or an allow rule about the same person, resource and action has not ended. As built in the last fix round, "What just happened" reads "sara wrote to your notes" for an answered write, and "didn't go through" for a failed request, sent or received. The rail "Your side" shows "Couldn't check your agent" or "Couldn't check your keys" whenever that load has no answer, through every poll, never "not connected" |
| **People** | A circle guessed from grants and hops, group pills with "+ new group", a friends toggle on each person, and an "Invite by link" button whose window shows the sign-in link to copy | Your connections, the requests waiting on you with Accept and Decline, and the requests you sent, with Cancel. "Invite by link" and its window go. A "Find someone" link to Discover takes their place (my pick). As built in the last fix round, the heading shows its count only once the list has loaded. A failed first load shows "Couldn't load this:" with the server's words, and Try again. A failed poll after that keeps the list on screen, with no error |
| **Discover** | An exact username search that links to the person | The same search, with the connection control on the result: Ask to connect, Request sent with Cancel, Accept and Decline, or Connected. A sent or a received request shows two controls, not one button, as the states table below says (my pick) |
| **Person** | Their grants, requests, hops, rules, a grant window and a rule-clash window | Their grants with Revoke and "revoke all", the requests waiting on you, recent hops, your rules about them with Revoke, and Remove connection. A block on read is one line, "cannot read or write", with one Revoke (Ashish, 2026-11-24). The two windows go. The request card's time choice starts on one hour, not 24 hours. As built, a grant reads "approved" or "by your rule", not "you allowed this". "Your rules about @x" lists your active rules about them with Revoke, and is hidden when the rules call fails, so with rules off the page says nothing about rules (my pick). "Between you lately" shows the log sentences. The Remove connection confirm and its toast also name the rules (my pick). As built in the Version 1 fix round, the page counts and lists live grants only, and "Revoke everything" is off when nothing is live. A revoke says the rule still answers, as on Home, and "Revoke everything" adds "Your rules about them still answer: revoke them to stop that." when a grant was a rule's or an allow rule about them has not ended. As built in the last fix round, "Between you lately" reads "wrote to" for an answered write they sent you and "didn't go through" for a failed request, as Activity does |
| **Rules** | A sentence box, verdict cards, and the active rules on the right | A conversation on the left and the rules list on the right. Step 3 builds the list alone: the active rules, newest first, with Revoke, and "History" below with the revoked rules, greyed. An active rule whose end has passed stays in the top part and reads "ended" with its end (my pick). With rules off the page says "Rules are off." (my pick). The conversation comes in step 5. As built in step 5, it is on the left, as in "The Rules screen" below |
| **Rule page** | Does not exist | New, at `/rules/<id>`. Opened from a log link, from a grant's "by your rule" label, or from the rules list. As built, a plain page with everything in "The rule page" below. Step 3 built it without Hop's sentence after Revoke, and step 4 added that sentence. An unknown rule, or someone else's, shows "No such rule.", and with rules off it shows "Rules are off." (my pick) |
| **Activity** | The hop log. A row you received that a content rule denied opens to a judge panel. Other blocked rows have no panel | The same log with the new sentences. In "Sara tried to read your calendar but was denied by your rule", the word "rule" links to the rule page. As built, the sentences use the username, because `GET /hops` has no name, and have no full stop (my pick). As built in the Version 1 fix round, the rule's line ends with a full stop right after the link: "sara tried to read your calendar but was denied by your rule.", and a received request reads "sara asked to read your calendar" until it was answered, "sara read your calendar" only after. They replace "✗ blocked" on a row your rule or you refused. Other refused rows, and rows you sent, keep "✗ blocked" (my pick). The row changed from a button to a block with its own arrow button, because a link cannot sit inside a button (my pick). As built in the last fix round, an answered write reads "sara wrote to your notes", and a failed request reads "didn't go through" for both sides, where it said that an agent was offline. The opened row still shows the reason |
| **Group** | Members, grants, rules | Removed |
| **Sharing** | The resource tiles, including "Ask my agent" (verb "ask"), which is the built-in `remoteQuery` under another name | The same, without the "Ask my agent" tile. It goes with the `remoteQuery` seed in step 1. No red or green dot per resource in Version 1: every owner counts as having all five built-in resources (`02-onboarding.md`; Ashish, 2026-11-24) |
| **Agent** | | Unchanged in the plan. As built in the Version 1 fix round, the made-up "How it behaves" card (Documents "asks you first", auto-run, pace limits) is gone. "Rotate its key" works only for a push daemon: for an agent the page says to connect it again with Reconnect, and for a pull daemon to run `hop init` again. As built in the last fix round, the agent card shows nothing while there is no answer yet, not "Your agent isn't set up.", and the agent chip at the top of every page shows nothing before the first answer, then "Agent · couldn't check" while it has none |
| **Device** | | Unchanged |
| **Landing** (public, at `/`) | Copy written for the old layer: a rule blocks a request inside a live grant, rules are "hard" or "judged", answers are redacted, a request goes to a friends group, and "nothing in the system can add an automatic yes" | The copy no longer matches Version 1, so its text is rewritten in step 8, with the docs. Ashish sees the new wording before it goes live (Ashish, 2026-11-24). As built in the Version 1 fix round, the page's words follow `17-landing-draft.md`, with option B for section 4. Ashish still reads it before it goes live |
| **Sign in**, **Claim username**, the Google sign-in pages | | Unchanged |

### Moments in the server's sentences

Since step 4 the server writes each moment in a sentence as a token, the exact moment in UTC, as `[[2026-11-24T12:30:00Z]]`. The web app turns each token into words in the viewer's own time zone and locale (Ashish, 2026-11-24). One renderer does it: `sentenceParts`, `momentWords` and `sentenceText` in `lib/format.ts`, and the `<Sentence>` component in `components/RuleRow.tsx`.

- In US English, a moment later today reads "6 PM today", tomorrow "6 PM tomorrow", and another day "Fri, Nov 27 at 10 AM". The year shows only when it is not this year. Another locale shows its own form, such as "18:00 today" (my pick).
- A token that is not in exactly this form, or names no real moment, stays as it was written (my pick).
- Each moment is a `<time>` element, with the full local date on hover (my pick).
- It is used for every rule sentence: the rules list and History, the Home rail, the Person page's rules, the rule page, and the revoke toast.
- What the owner typed ("You typed: ...") is plain text and never goes through it.

### The Rules screen

- **Left: the conversation.** The owner's messages, Hop's replies, and the card. The card shows the fixed sentence or sentences, with Accept and Edit. After Accept, Hop's "Done" message appears. The card and the "Done" message go through the renderer above. The owner's messages do not.
- **Right: the rules list.** Each rule in the card's wording, and Revoke. As built in step 4, the line under a rule no longer shows its time span, because the sentence says it. It shows "ended <date>" once the end has passed, or "revoked <date>" in History (my pick). A block on read is one line, "cannot read or write", with one Revoke (Ashish, 2026-11-24). Revoked rules sit in a "History" part below, greyed out.
- **"New rule"** closes the open conversation and starts a fresh one.
- With every message the app sends its own current time, so "6pm" and "tomorrow" mean the owner's day.
- The app has no chat component today. Two small ones are built: the message list and the card. They use the existing styles: `.card`, `.pill`, and the serif face for rule sentences.
- **As built in step 5** (`pages/Rules.tsx`):
  - The two columns are `.rules-layout` in `theme.css`, one column at 980 pixels and below. `MessageList` and `CardView` live in `pages/Rules.tsx`, because only this page uses them (my pick).
  - The owner's messages are right-aligned boxes in plain text, with their line breaks. Hop's text and the give-up line are plain text. The card shows each sentence on its own line, serif italic. Accept and Edit show only on the card now showing (`showing`). Older cards keep their sentences and lose their buttons.
  - While a turn runs, the list ends with "Hop is answering…", the box is read-only, and Send, Enter, Accept, Edit and "New rule" are off. A sent message shows at once. When the GET says `running` (a reload, or another tab), the page asks again every 4 seconds until the turn ends.
  - One action at a time: a fast double click sends one request. The server's claim is still the real guard.
  - 409, 502, 503, 504 and no answer reload the conversation, with no message. A 503 then shows "Rules are off." 400, 429 and 500 show the server's text in red under the box. A failed send puts the typed text back.
  - An ended conversation stays on screen until "New rule" or the next message, which starts a new conversation. A reload shows nothing, because the GET answers only an open conversation. After `saved` the rules list is loaded again.
  - The box takes up to 1000 characters. Enter sends, and Shift+Enter makes a new line. The app's words: "Send", the placeholder "Don't let Sara see my calendar until 6pm", and "Or say what to change" while a card shows (my picks). The app's time is `appTime()` in `lib/format.ts`: RFC 3339 with the browser's UTC offset, with no fraction.
  - No toast in the conversation: Hop's reply, or the red line under the box, is the answer.

### The rule page

`04-design.md` says this page still needs a design. Until Ashish fills that in, a plain page is built in the existing style:

- the card's sentence, and what the owner typed. As built in step 5, what the owner typed keeps its line breaks, because it can hold several messages of the conversation
- when it was created, and its time span. As built in step 4, the sentence says the span, and the line shows only when it was created and, once the end has passed, when it ended
- active or revoked, and when
- the grants it made that are still live
- Revoke, and after it Hop's sentence about what it will answer from now on. As built in step 4, the sentence shows in a toast

### People, Discover and the connection states

| The other person is | Discover and their page show |
|---|---|
| A stranger (`none`) | Ask to connect |
| Someone you asked (`sent`) | Request sent, with Cancel |
| Someone who asked you (`received`) | Accept and Decline |
| A connection (`connected`) | Connected, and Remove connection on their page |
| You (`self`) | Nothing (my pick) |

The words in brackets are the state values the server sends (my pick).

Remove connection asks once before it acts, because it also revokes grants and rules.

## The MCP tool

- The server has four MCP tools: `hop`, `hop_status`, `hop_setup` and `hop_sync_capabilities`.
- The `hop` tool's description does not mention friends or nicknames today, so nothing is taken out of it. It gains one sentence: a request goes to a connection, by username or by name. The reply for an unknown recipient does say "not in your friends list" (`hop_send.go`), and that wording goes.
- Its replies start with the note's exact sentences (`13-requests-and-grants.md`).
- `hop_status` is where a sender hears the outcome of a request that waited. It writes its own text in `hop_status.go`, so its replies start with the same exact sentences. Its content-review branches, and the `policy` import they use, go in step 1, and `hop_status_test.go` is rewritten to the new sentences.
- `hop_setup` and `hop_sync_capabilities` do not change, except that `hop_setup`'s reply stops saying "policy checks", and its connection test stops using `remoteQuery` (`11-data.md`). As built in the Version 1 fix round, `hop_setup`'s reply to a generic agent also carries that registration's new secret, once, and `hop_sync_capabilities` counts tool names that differ only in case once. As built in the last fix round, a failure on hop's side in either tool answers "something went wrong on hop's side. Try again in a moment.", and the error goes to the server log only. Once `hop_setup` has saved the registration, the answer first says that it is saved (`docs/contract.md`). A refused registration, and a database error while it is saved, still answer "registration: <reason>".
- Rules cannot be created through the tool. That is on the "later" list.

## The daemon

This is steps 7 and 7b in `10-plan.md`. It comes after the server and web app steps. The daemon is changed to fit the server, and the server keeps no code just for today's daemon (Ashish, 2026-11-24). Until step 7, today's daemon does not fully work against the new server, and testing uses the stand-in receiver `hop-daemon/hop_daemon_stub.py` or the dashboard. Step 1 only deletes the daemon's two tests that read the folders step 1 deletes (`10-plan.md`).

The rule for the daemon (Ashish, 2026-11-25): it is as small as it can be. It does only what must happen on the person's own computer: show the approval card, send the answer, and run the requests the server hands it. Every check, rule, screen and decision is the server's.

| Part | Version 1 |
|---|---|
| Running a request with the owner's agent | The same behaviour. `dispatch.py` and `server.py` lose their calls into the rule check and the sync. The daemon's own prompt-injection screen (`baseline.py`) is removed, with the line `hop init` prints about it (Ashish, 2026-11-25). The server's own screen stays (`13-requests-and-grants.md`). Since step 7b no request is held for a card, so every request the daemon runs has passed it. As built, `hop init` also stops printing its hint about `hop policy`, and `config.py` does not change, because none of its settings was used only by the removed parts |
| The approval card | As built in step 7b, it is a notification about a waiting ask. It keeps its look and its buttons, without the line with the request: an ask has none. As built in the Version 1 fix round, the buttons read Approve and Deny on the corner card, and Deny, Approve 1 hour and Approve 24 hours on the macOS alert and the Linux window. The card names the asker as "Dana Lee (dana)" when the ask has a name, else by the username. Approve posts `{"decision": "approve", "ttl_hours": 1}` (or 24), and Deny posts `{"decision": "reject"}`. No answer, a closed card, a timeout, or no way to show a card posts nothing, on every kind of card, and the ask still waits on the website. After the post the daemon runs nothing and posts no result. It prints one line: what it sent, and whether the server took it (HTTP 200). One card at a time, and no second card for the same ask while one is up |
| How the daemon learns of an ask | Through its poll, with `asks=1` (step 7b): `{"ask": {"request_id", "sender", "sender_name", "scope"}}`, with no hop id, no message and no instruction. A job that waits goes out first. Each ask is handed out once, marked by `access_requests.notified_at` in the statement that claims it, and only while it waits. A repeat joins the waiting ask and brings no second ask. The answer goes to `POST /api/v1/daemon/requests/{id}/decide`, which decides as the dashboard does and answers `{"status":"ok"}`. The route is `daemonHandler.AsOwner(accessHandler.DecideOnDevice)` in `routes.go`: `DaemonHandler.AsOwner` checks the daemon's secret and puts its owner in the request context. Known errors keep their text and answer 400. An unexpected error answers 500 "internal error", is logged, and its text is never sent |
| What this closes | Since step 7b a request with no grant never reaches the daemon, so a tap on the card can never run a request. Step 7 had held such a request for the card and run it on the server's `"run": true`. The nine cases its maps found (a reject on the dashboard first, a removed connection, a request that timed out before the tap, an approval on the dashboard first, a failed call to the server, two cards for one ask) have no request left to run |
| Jobs and old daemons | A job is `schema_version` 1 only, and every push dispatch too. A daemon from step 7 sends no `asks=1`, so it never gets an ask and shows no card. A daemon of step 7b against a server from before step 7 would run that server's card jobs, which are version 1 with an approval block, with no card (`10-plan.md`, step 7b, "Known gaps"). The server and the daemon of step 7b go out together |
| The rule sync and the rule check (`sync.py`, `policy.py`) | Removed (overview decision 24) |
| The local judge and its prompts (`OllamaJudge` in `policy.py`, `models.py`), and the content-review cards for the server's judge in `dialog.py` and `poll.py` | Removed. With them go the two kinds of card and the "execution plan" tables in `poll.py`, the poll flag `honors_execute_authorization` (the server does not read it), and `datamark.py`. This plan said before that every card uses `datamark.py`. That was wrong: only the judge card did |
| The `hop policy` command | Removed |
| `handlers/remotequery.py` | Removed. Step 1 removed that resource from the server, so nothing can reach it |
| Reporting resources and permissions | When the client side starts to report them, it builds on what exists and adds no second path. Today the server has the MCP tool `hop_sync_capabilities` (`mcp/hop_sync.go`) and the table `daemon_capabilities`. An agent sends its tool names, and the server maps them onto the built-in resource kinds, with no permissions. The OpenClaw and Hermes connector guides (`hop-backend/connectors/`) tell agents to call it. The hop daemon does not call it. Nothing reads the stored list, and the web app shows no dot. Ashish was told this on 2026-11-24 and chose to keep the sentence in `02-onboarding.md` as it is |
| What `write` does on calendar and reminder | No deleting in Version 1 (Ashish, 2026-11-25). `02-onboarding.md` says so since proposal P17 was applied, and the rule model reads the same two lines from `rules/definitions.go`. The daemon does not start deleting. Deleting a calendar event is refused in code (`handlers/calendar.py`). For reminders, notes and documents the refusal is a sentence in the prompt for the owner's agent, not a check in code. With the webhook engine the daemon limits nothing: the owner's own external agent decides. As built (`handlers/files.py`), both write sentences of the prompt say the same thing: documents and notes may be created or changed, reminders created or added to, and existing content or files are never removed. Tests pin this and the calendar's refusal |

The daemon gets one new version number, `1.0.0`, set in all three places that hold one today: `daemon/cli.py` (`VERSION`), `daemon/__init__.py` (`__version__`) and `pyproject.toml`. Today the three disagree (`0.2.0`, `1.0.0-mvp` and `0.1.0`). Production starts empty, so every daemon must be registered again. An old build can still register, and it would keep enforcing the rules left in `~/.hop/policy.json`. So owners reinstall the daemon, and do not only run `hop init`. The new daemon leaves an old `~/.hop/policy.json` on disk and never reads it. As built, all three say `1.0.0`.

Not in step 7, and open for Ashish: whether the daemon keeps its push transport, and a check in code against removing reminders. Settled by step 7b: no card shows a message, because an ask carries none, and "nobody answered" posts nothing on every kind of card.

## Docs to update at the end

`docs/contract.md`, `docs/db.md`, `docs/daemon.md`, `docs/startup.md`, the root `CLAUDE.md`, `README.md`, `hop-daemon/README.md`, `hop-frontend/README.md` and the three connector guides in `hop-backend/connectors/` all describe the old layer in places. They are brought in line in the last step (step 8), once the code is final. The public landing page's text is rewritten in the same step.
