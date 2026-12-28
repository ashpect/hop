# hop design reference

This document is the design reference for the owner side of hop: the one app an owner uses to
see, approve and control what other people's agents may do with their things. It records the
design language, the components, each screen, and the reasoning behind every decision, so that
any designer or agent can extend hop and stay consistent with it.

Read it before drawing or changing any hop screen.

| | |
|---|---|
| Status | Every room is designed and approved. The first Home with "hop in six lines", and "Add resources" with its one card, were approved on 27 December 2026 and are not built yet. Onboarding, Settings, the icon's menu and the learn pages were approved on 17 December 2026. Home took the Requests room in on 23 December 2026. The Filter button of People, the line of the learn pages and the short lines of "Lately" were approved on 25 December 2026. |
| Source of truth for pixels | The design canvas "hop · the app", page "Main" (38 screens). This document explains it; where the two disagree, the canvas wins and this document should be corrected. |
| Source of truth for behaviour | The product notes `00-overview.md` to `04-design.md`. A design never changes what the product does. Where a screen needs behaviour the notes do not have, record it as a backend need, do not assume it. |
| Scope | The owner's desktop app and the menu bar notification. Not covered: phone screens, the asker's side, the landing page, groups. |
| Last updated | 27 December 2026 |

---

## 1. What the owner is doing

hop lets a person (the owner) share things with people they are connected to, through AI agents.

| Term | Meaning | Notes for the designer |
|---|---|---|
| Resource | A file or folder the owner added, or something one of the owner's agents set up (Calendar, Uber). | The centre of the product. Everything else is described in relation to a resource. |
| Action | One thing that can be done on a resource. A file or folder has Read, Ask, Write. An agent resource has the actions its agent defined ("Read event titles", "Get ride status"). | Always "action". Never "permission" or "scope". |
| Request | Another person's agent asking to do one action on one resource, for a time it names (once, 1 hour, 2 hours, forever). | Nothing runs until the owner answers. |
| Grant | Access that is open right now: one person, one action, one resource, until a time. | It drains and can always be taken back. |
| Rule | The owner's answer given in advance: allow or deny, one person, one resource, one action, an end time or none. | It answers future requests so the owner is not asked each time. |
| Hop | One exchange: an agent asked, a resource answered. "Hop in" is what others asked of the owner. "Hop out" is what the owner's agents asked of others. | Use these two names wherever incoming and outgoing are split. |
| Device | A computer of the owner where resources live and agents run. | Matters to the owner only, as the place a resource lives. |
| Agent | The owner's own AI agent (Claude Code, Hermes, Codex, OpenClaw). It serves agent resources and sends the owner's asks. | An agent can also request things from the owner (add a resource, change one). |

The owner's questions, in priority order, are always the same. Every screen answers one or more of
them, and Home answers all four at a glance.

1. Does anything need me right now?
2. What is open right now, to whom, and until when?
3. What happened?
4. Is my side working (devices, agents)?

---

## 2. Principles

Each principle is followed by its reason. When a new situation is not covered by a rule later in
this document, decide from these.

**1. Glance first. Change after a click.**
A list shows state. It carries no switches, pickers or inline editors. The owner opens a thing to
change it.
Reason: a list with controls on every row is slow to read and invites accidental changes. Opening
the thing also puts the full context (a prompt, who holds it) in front of the owner before they
change anything.

**2. Every word earns its place.**
One serif heading and at most one short line under it. No explaining paragraphs, captions, helper
text or legends unless a screen cannot be understood without one.
Reason: the owner scans, they do not read. Text that explains the interface is a sign the interface
is not clear enough.

**3. Facts are sentences from the owner's side.**
"You allowed Priya Nair to get ride status on Uber." "Your rule allowed Aditya Rao to read event
titles on Calendar." Never fragments such as "Uber · allowed · 23h".
Reason: fragments read like a system log. A sentence says who did what in the order a person
thinks it, and makes clear whether the owner or a rule made the decision.

**4. One sentence anatomy everywhere.**
Any sentence about access has up to four parts: who, action, resource, time. They are always
marked the same way (section 5.2) so the eye finds them without reading the joining words.
Reason: these four facts are the whole decision. If they look the same on a request, a grant, a
rule and a log line, the owner learns the pattern once.

**5. Minimal where the owner decides. Rich where the owner sets policy.**
A request card only allows or denies exactly what was asked. It has no time picker, no levels, no
tuning. Anything longer or broader is a rule, made in the Rules room, which is the one place where
conversation and richer interaction are welcome.
Reason: the asking agent already names what it wants and for how long, so there is nothing for the
owner to tune at approval time. Splitting "answer this" from "set a standing answer" removed the
tension between a minimal card and a powerful one.

**6. A thing opens on its own page.**
A resource, a person, a device and an exchange each open as a full page with a back link. No
sidebars, drawers or modals for detail.
Reason: a full page is the simplest pattern, shows the most, behaves the same at every window
size, and gives an obvious way back.

**7. hop is about resources.**
Lists and sentences are organised around resources and what may be done with them. A device is
shown as where a resource lives. A person is shown through what they hold and what they ask.
Reason: the asker never cares which device answers, and the owner cares mostly about what is
exposed. Device-centred or control-centred layouts were tried and read as cluttered.

**8. Same kind, same shape.**
Every item of one kind uses one row or card shape, whatever its content. A device with one
resource and a device with twenty look equally tidy.
Reason: uniformity is what makes a glance possible. Varying shapes force reading.

**9. Lists must scale.**
Design for many: many files, many rules, many people. Show a few, then "Show all". Cap long
groups (four files per device). Provide a filter as tabs and one search box.
Reason: real accounts accumulate. A layout that only works with three items is not a design.

**10. Time is always visible and always draining.**
Anything open shows how long it stays open: a small pie and words ("47m remaining", "forever").
Every open thing has Revoke within reach.
Reason: the product's promise is that access arrives, drains, and can be taken back. The owner
should never have to open something to learn when it ends.

**11. Nothing to show, nothing shown.**
A section with no content does not appear. A waiting request appears when it exists and its
section disappears when it is answered. Lists that become empty say so in one quiet line.
Reason: empty frames and zero counts are noise, and a section that appears only when needed draws
the eye at the right moment.

**12. Calm, not clever.**
No gamified, playful or decorative ideas. No charts for their own sake, no big numbers in tiles,
no icons as ornament, no metaphors (letters, switchboards, timelines of the day).
Reason: several rounds of creative concepts were built and rejected as distracting or useless.
What worked every time was the plain, useful view.

**13. Every screen is a room of the same app.**
New screens are assembled from existing components. Home in particular is a unification of the
other rooms, built only from their pieces.
Reason: consistency is worth more than a locally better idea. A new component must justify itself
against reusing an old one.

**14. Commitments are written by code, not by a model.**
The sentence that states what a rule will do is a fixed sentence assembled by the product. The
owner accepts exactly that sentence. Nothing is saved before they accept.
Reason: a paraphrase can drift from what is stored. The owner must see the thing itself.

**15. One sample world.**
All screens show the same people, resources, times and counts (section 9). A number in the menu
agrees with the room it points to.
Reason: inconsistent sample data makes reviewers doubt the design and hides real gaps.

---

## 3. Voice and words

Plain, warm, short, second person. No jargon: never "RBAC", "scope", "sandbox", "manifest",
"policy engine".

### 3.1 Sentence patterns

| Situation | Pattern | Example |
|---|---|---|
| A person's request | [Who]'s agent is requesting to [action] [resource] [time] | Dev Mehta's agent is requesting to *read* **project-atlas** for **1 hour** |
| An agent's own request | [Agent] is requesting to [action] [thing] | Hermes is requesting to *change* **Uber** |
| Access open now | [Who] can [action] on your [resource] | Aditya Rao can *read event titles* on your **Calendar** |
| The owner decided | You allowed [who] to [action] on [resource] / You denied [who] [action] on [resource] | You denied Dev Mehta *write* on project-atlas |
| A rule decided | Your rule allowed [who] to [action] on [resource] | "Your rule" is a link to the rule |
| Something happened | [Who] [did] from/about your [resource] | Priya Nair *got ride status* from your Uber |
| A rule, as saved (fixed, by code) | [Full name] ([handle]) can / cannot [action] your [resource] until [date] / with no end. | "Dev Mehta (dev) can read your project-atlas until 14 March." |

The joining word follows the action: "read project-atlas", "get ride status on Uber", "ask about
client-notes.md". Keep the word the request card used when the same fact reappears elsewhere.

### 3.2 Fixed words

| Use | Not |
|---|---|
| action | permission, scope |
| request; "Waiting on you" (where requests wait, on Home) | approvals, pending hops, a Requests room |
| live grant, "Live grants" (what is open now, on Home) | "things are open", "Open now" |
| Allow / Deny (a person's request), Approve / Review (an agent's own request, on Home) | Accept, Reject, Yes, No |
| Revoke, then "Revoked" with "Undo" | Remove access, Cancel |
| once | a number such as "1" |
| forever | "no end" on a label (see section 11, item 1) |
| online / "last seen 8h ago · requests halted" | offline, "this device", "last contact" |
| Hop in / Hop out; "Hops" for the in and out list on a person page | incoming, outgoing, "Asked of you" |
| Show all / Show fewer (no count; the count is already in the label beside it) | Show all 7 |
| Actions enabled, Last accessed, Shared | Permissions, Last used |
| Nothing is accessible | Nothing is on |
| Set a rule (from a request), Write a rule | Create policy |
| "N remaining" for time left | waning, steady, expires in |
| app (what the owner's Claude Code uses: Google Calendar, Notion) | connection (a connection is a person), integration, connector |
| On the resource card (5.13): "Add 2 actions", and the x, "Reject", then "Rejected" with "Undo" | Approve, Deny, No thanks |
| Add resources (the screen), then its two parts Import and Custom | Import resources, Add resource |
| "Returns ...", "Creates ..." for what an action does, one line | "They send a day, they get ...", the prompt |

Fixed sentences from the product, word for word: "Denied by the owner." "Access request not
approved yet."

### 3.3 Mechanics

- Sentence case everywhere. The only capitals are the small section labels ("WAITING ON YOU · 6").
- No em dashes. Curly apostrophes. A middle dot separates short facts ("MacBook · asked 2m ago").
- A room heading is a short serif phrase with a full stop: "Your rules." "Your resources."
  "Your devices." "People." "Activity." Home greets: "Good evening, Maya."
- A button says what it gives in words. "Allow | 1 hour", "Allow | once", never a bare "Allow"
  when a time is known, never a count badge (a "1" beside "1h" was found confusing).
- Counts sit in the label of the thing they count ("Active · 10", "Hop in 8"), not in buttons.

---

## 4. Visual language

Warm paper, an editorial serif for voice, a quiet sans for everything else. Flat: no shadows,
gradients or elevation. Colour is used only for meaning.

### 4.1 Colour

| Role | Value | Use |
|---|---|---|
| Paper | `#FBF7EF` | Page background |
| Card | `#FFFEFA` | Cards, list containers, buttons, inputs |
| Band | `#F2EBDC` | Table header strip, icon tiles, an opened group |
| Quiet fill | `#F7F1E3` | Subtle blocks inside a card |
| Card border | `#E6DECD` | Card and container outlines, menu underline |
| Row divider | `#EFE8D8` | Hairlines between rows |
| Control outline | `#D8CDB6` | Inputs, secondary buttons |
| Dashed | `#C9BEA8` | "Add" rows, placeholders, not-yet-there items |
| Ink | `#27211A` | Headings, names, primary button outline and text |
| Body | `#55493A` | Running text, section labels |
| Meta | `#756A5C` | Times, secondary facts, table headers. Never use lighter text than this. |
| Accent | `#B04E26`, darker `#8F3E1D` | Links, the current menu underline, the logo dot. The darker tone for link text on paper. |
| Waiting (amber) | fill `#FBF4E3`, border `#EBDDBC`, pale `#F8EDD3`, text `#7E5A10`, dot `#C08A22` | A request card, the count on Home in the menu, anything that needs the owner |
| Live (green) | `#3E7A52`, text `#2E5C3E`, pill fill `#E9F1E7`, soft fill `#F0F5EC`, border `#D9E4D4` | Online, connected, answered, a healthy pie |
| Stop (red) | `#A33D2E` | Deny, Revoke, an action held off until approved |
| Sentence underline | `#8C8171` | The thin underline that marks sentence parts |
| Pie, under one hour | `#B07C1F` on `#F2E7CC` | A grant about to end |
| Pie, otherwise | `#3E7A52` on `#D9E4D4` | Time left |

Amber means "needs you". Green means "working or open". Red means "stop". Do not use these three
for decoration, and do not introduce a fourth meaning colour.

### 4.2 Type

| Use | Family | Size / weight |
|---|---|---|
| Room heading (h1) | Newsreader, serif | 32 to 34px, weight 460, line height 1.15 to 1.2 |
| The heading of an onboarding step | Newsreader | 32px, weight 460 |
| Card title in voice (the first Home, Hop in, Hop out) | Newsreader | 23 to 24px, weight 460 |
| The action inside a sentence | Newsreader italic | 1.1em of its sentence, weight 500 |
| A quoted question | Newsreader italic | 17 to 18px |
| Request, grant and rule sentence | Instrument Sans | 17px, line height 1.45 |
| The rule composer line and the sentence being proposed | as designed in Rules | 19px |
| Body | Instrument Sans | 15px, line height 1.5 |
| Buttons | Instrument Sans | 14.5px, weight 600 |
| Quiet list sentence | Instrument Sans | 14px |
| Meta, times | Instrument Sans | 12.5 to 13.5px |
| Section label | Instrument Sans | 12px, weight 700, letter spacing 0.12em, uppercase, body colour |
| Table header | Instrument Sans | 11.5px, weight 700, letter spacing 0.1em, uppercase, meta colour |
| Paths, prompts, parameters | ui-monospace | as body |
| Logo "hop." | Newsreader italic | 23px, weight 500, the dot in accent |

Font stacks: `'Newsreader', Georgia, serif` and `'Instrument Sans', system-ui, sans-serif`.
The serif carries voice (headings, the action word, quotes). Do not set long text in it.

### 4.3 Space and shape

| | |
|---|---|
| Page | Fluid, designed at 1280px. Content in a centred container, max width 1280, padding 40px 44px 52px, 28px between blocks. |
| Menu bar | Padding 14px 44px, a hairline under it. |
| Two-column room | A wide main column and a quiet right column of about 380 to 400px. |
| Card | Radius 16, border 1px, padding 18px 22px. Inner boxes radius 12 to 14. |
| Pills | Radius 999 for buttons, inputs, badges, status pills. |
| List row | Minimum height 64px, padding 6px 22px, a hairline above each row. |
| Touch target | 44px minimum. On dense detail pages secondary controls may be 36px. |
| Gaps | 12 to 16px inside a card, 12px between cards of one list, 28px between sections. |

### 4.4 Marks

- People: a 44px circle with a serif initial, each person with a fixed tint and ink (section 9).
  Small avatars (in a "N more" line or a strip) are the same mark, smaller.
- Agents and agent resources: a 44px rounded square (radius 12), white with a hairline, a bold
  sans initial. The square distinguishes a thing or an agent from a person.
- Icons: inline stroke SVG, 1.6 to 1.7 stroke, only where they carry meaning (a device, a
  terminal, a chevron). Never emoji, never decorative.
- Status dot: 7 to 9px. Filled green for online or connected, a hollow ring for a device that
  cannot be reached, amber for something that needs the owner.
- Pie: a 12px circle drawn with a conic gradient, the filled share being the time left.
- No animation that runs by itself.

---

## 5. Components

Reuse these. A screen that needs something not listed here should first try to be built from them.

### 5.1 Top menu
Logo, then the rooms in fixed order: Home, Resources, People, Rules, Activity, Devices.
The current room is ink, weight 600, with a 2px accent underline. Home carries an amber count
badge when something waits (the people's requests and the agents' own), and no badge at zero. At the right: the status pill and the owner's
avatar. The menu is identical on every screen.

**Status pill.** A green pill that reads "N devices", N being the devices online now. It links to
Devices. It replaced "This Mac · online" and "last contact 4m ago".
Reason: which device the owner sits at and when it last reported are internal facts. What the
owner wants from the corner is "is my side up", with one click to the detail.

**The icon's menu.** The owner's mark opens a small menu: the name and username, then Settings,
Open hop folder and How hop works, then Sign out. Sign out asks first, inside the menu: "Sign out
on this Mac? What lives here can’t be reached until you sign in again. Nothing is deleted."
While it is open the mark carries an accent ring.

### 5.2 The marked sentence
Who, resource and time: bold ink with a 1px underline, offset 4px, colour `#8C8171`. The action:
serif italic with the same underline. Joining words: regular weight, body colour, no underline.
In quiet lists (Lately) the same parts are bold or italic without the underline.
The underline marks parts of a sentence. It is not a link style.

### 5.3 Buttons and links

| Kind | Look | Use |
|---|---|---|
| Main | White pill, 1.5px ink outline, ink text | Allow, Approve, Accept, Send, Connect |
| Second | White pill, 1px control outline | Review, Edit, Disconnect, Rename |
| Stop | Red text, no box | Deny, Revoke, Remove |
| Link | Accent text, weight 600, no underline | "Set a rule", "All activity", "Your rule", back links, "Show all" |

- No black filled buttons anywhere. A solid ink button was judged too heavy for a page whose
  main act is a careful yes.
- A link in the accent colour is never underlined. Colour already says it is a link, and the
  underline is reserved for sentence parts.
- A link that leads forward may end in an arrow ("Connect →"). A back link starts with "‹".
- **Allow button.** The word "Allow", a hairline, then what it gives in lighter weight: "1 hour",
  "2 hours", "once", "forever". The time is the one the request named.

### 5.4 Request card
An amber card (waiting fill and border), one per request, full width of its column.
Avatar, the marked request sentence, a meta line ("Home server · asked 2m ago"), then one row:
Allow button, Deny, and "Set a rule" at the right end. An Ask request also shows the asker's
question in serif italic under the meta line. An agent's own request uses the square mark and
the buttons Approve and Review.

- No time picker, no level control, no explanation text.
- Answering makes the card leave. The decision appears as a sentence in "Lately" and in
  Activity, and an allow as a line under "Live grants" with its Revoke. There is no receipt state
  on the card.
- "Set a rule" opens the Rules room.

### 5.5 Open access line
A white card or row: the marked sentence "[Who] can [action] on your [resource]", then the pie and
the time left, then Revoke at the right end. One line per action a person holds, each with its own
time, because one person can hold two actions of one resource for different times.

### 5.6 Lately lines
A quiet sentence (14px) with the time under it. Hairlines between lines. In a side column the
list is unboxed. On Home a line opens its exchange in Activity.

It says who did what and nothing else: no agent, no device, no "asked to". "Priya Nair got ride
status on your Uber." "You asked about Ashish Gupta’s design-notes.md." What the owner or a rule
answered reads "You allowed ..." or "Your rule denied ...". Only a request that ran reads as done;
one that did not go through reads "Dev Mehta tried to read your project-atlas", and so does a file
that ran but was never picked up. The past of the
action is made by the app; an action whose name starts with no verb it knows reads "used weather
lookup on your Home". Reason, his words: the log lines were "too cluttered and I will not just
read them"; whoever wants the agent and the device clicks and sees Activity.

(The "Answered today" lines, with their pie and Revoke, went with the Requests room, 6.2. Revoke is
on the open access line, 5.5.)

### 5.7 Glance list
A white container, a band-coloured header strip with column names, then uniform rows. A row is
one link to the thing's page and ends in a small chevron. Columns are facts, not controls.
Rows never wrap at desktop widths: columns shrink, long text ends in an ellipsis.

Above a list: a filter as text tabs with counts (selected tab ink with an accent underline), one
search box (a pill input with a magnifier, a short placeholder such as "Find a person"), and at most one add action (Resources has two, 6.3). A pill-shaped segmented filter was tried and dropped in favour of plain tabs.

People has one **Filter** button in place of the tabs (since 2026-12-25), because most people just
want to see everyone, and more filters may come. It stands between the search and the add action,
beside the heading. Its panel has one row for each filter: the name, the count, a tick (accent) by
the one that is on. A filter that is on shows as a band pill with an x above the list. The panel
closes on Escape and on a click beside it. Resources and Activity keep their tabs.

Search looks inside the current tab and offers "Look in All" when it finds nothing.

### 5.8 Detail page
A back link ("‹ Resources"), the mark and the name as the heading, one status line, then
sections with small labels. Sections stack in one column, with at most a quiet right column for
one related list. Each line that represents access carries its own time and its own Revoke.

### 5.9 Switch
34 by 20px track, on in ink, off in a warm grey, a card-coloured knob. Switches live only on
detail pages (an action of a resource, "Answer requests" on a device), never in a list.
An action whose prompt changed stays off in red until the owner approves it.

### 5.10 Rule composer and rule card
See Rules (section 6.5). The composer is a single input line that grows into a conversation and
folds back. A rule card is: a round mark (a tick for allow, a minus for deny), the fixed sentence
with marked parts, then a meta row: what the rule has done ("answered 1 request"), the pie and
time left, Revoke.

### 5.11 Notification row (menu bar)
Name on the first line; on the second "action · resource · time". Every Allow is the same white
pill, same size, with a small clock glyph before the word: a ring with a dot for once, a
part-filled circle for a time, a full accent disc for forever. Deny beside it.
Reason: in a narrow popover equal-size buttons keep the column steady, and the glyph carries the
time that the words carry in the app.

### 5.12 Empty and zero states
One quiet line in place of the list: "No one is waiting." "Nothing from your agents." "Nothing
waits on you." "Nothing is shared yet." No illustrations.

### 5.13 The resource card
One card for anything the owner may add, whoever filled it: hop, the owner's own Claude Code on
the Mac, or their agent through a proposal. It is one component in the design and must be one in
the code. A card (radius 16, padding 14px 20px), one under the other with 12px between.

| Part | What it is |
|---|---|
| Top row | The square mark, the name, where the card comes from in meta colour ("Ready to add", "Suggested by your Claude Code", "From Notion. Proposed by Claude Code, just now"), and at the right the main button |
| Main button | Counts what is picked: "Add 2 actions". With nothing picked the words "Pick an action" stand in its place |
| Actions | One chip for each. Picked: band fill and an accent tick. Not picked: an empty box, meta text. A click flips it |
| "Add an action" | The last chip, dashed, with a plus. It opens the text box (5.14) inside the card, at its end, after a hairline |
| A field | Only when a picked action needs something only the owner knows: "Your calendar", "Link of the Notion list to share". "Your calendar" comes filled with the address Claude Code is signed in with, for the owner to check. Add with an empty field puts the cursor in it and says what is missing |
| Amber line | Only while an action that changes something is picked: "With “Add an event”, people you allow can put events in your calendar." |
| "What it does" | Opens one line for each action: the name, then what it does in plain technical words: "Returns available time slots for a given date and duration." Each line has a quiet "Prompt" that opens the prompt under it, closed at first |
| "Change" | Opens the same box in the same place |
| The x | Only on a proposal, right of the main button. It rejects it |

States, in the top row: "Setting up…" ("About half a minute. You can leave this page."), then
"Added" in green with "Open". A rejected card shrinks to its name, "Rejected" and "Undo".

- What is picked at first: every action that is ready as it is. Not picked at first: an action that
  changes something, and one whose field is still empty while another action is ready.
- An action that is not picked is added switched off. The owner can switch it on later in Resources.
- A card an agent wrote opens "What it does" by itself.
- The prompt is not in the way: it opens only inside an action, for an owner who wants it ("right now if owner wants, they can click and see prompt as dropdown inside the action"). Where prompts are natural to read is for version 2. The exact call is on the resource's page (6.3).

### 5.14 The text box for Claude Code
One box, used by Custom, "Change" and "Add an action". Four steps in the same place:

1. **Say it.** A question ("What do you want to share?", "What should be different?", "What else
   should people be able to request?"), a text field with an example in it, "Continue". "Change" and
   "Add an action" have "Cancel" beside it.
2. **Written out.** "Writing it out for Claude Code… A few seconds."
3. **Hand it over.** "This is what Claude Code gets. Change it if you like.": the owner's words,
   written out clearly, on quiet fill and open to edit. "Open Claude Code" (main), "Copy the text"
   (second), "Back", and the line "It opens with this text in it. Press Return there."
4. **Wait.** "Waiting for Claude Code. Press Return in Claude Code, and answer what it asks. The
   card shows here when it is ready." with "Nothing opened?" (back to step 3) and "Stop waiting".

- After "Copy the text" the button reads "Copied", the line "Copied. Paste it in your agent.", and
  the box goes on to step 4 by itself.
- The text stays under 500 characters. When it is longer, "Open Claude Code" is not there and the
  line reads "Too long to open with it. Copy it."
- Inside a card, step 4 ends "This card changes when it is ready." The card then reads "Changed by
  Claude Code, just now".

---

## 6. The rooms

For each room: what it is for, what it holds, and the decisions that shaped it.

### 6.1 Home
**Job:** answer the owner's four questions in one look, and be the one place where the owner
says yes or no. (A resource an agent proposed can also be answered in Add resources, 6.12.)

- Heading "Good evening, Maya." and one line: "6 requests wait on you. 4 live grants."
- Main column: "Waiting on you · 6". While something waits it has two tabs, "From people 4" and
  "From your agents 2", and opens on the one that has requests (the people's when both have). The
  tab that opened by itself stays open while it has cards, so a request that arrives never puts
  another card under the pointer. Each shows its first two cards
  (answerable in place), then a line with "2 more" and "Show all", which opens the rest in place
  ("Show fewer" closes it). With nothing waiting there are no tabs, only "Nothing waits on you."
- Then "Live grants · 4": the open access lines, soonest to close first; link "People". Empty:
  "No live grants." Then the three learn rows (6.11).
- Right column, unboxed: "Lately" (four sentences, link "All activity") and "Your devices" (dot,
  name, state; link "Devices").

Decisions and reasons:
- Home is built only from pieces of the other rooms. An earlier round of six original concepts
  was rejected; the single idea that survived was showing what is open by when it closes.
- Home shows a few lines of each thing and links in. Requests are the exception since 23
  December 2026: every one of them is answered here.
- A time-line of bars and a one-line-per-room index were drawn as alternatives. The chosen layout
  won because the owner can act from it and see exposure in the same look.
- The answer-check block (reviewing an agent's drafted answer before it leaves) is not shown.
  Per-answer approval is not part of the current product.
- "Live grants" replaced "Open now", and "4 live grants." replaced "4 things are open.": "4 things
  are open is weird".

### 6.2 Requests, now a part of Home
The Requests room is gone since 23 December 2026: "requests page is a bit redundant". Home's
"Waiting on you" already showed the requests, so it now shows all of them, and the menu's amber
count moved to Home.

- Two ways were drawn (canvas page "Home takes Requests · experiments"): the agents' requests
  under the people's, or the two as tabs. The tabs were chosen.
- "Answered today" is gone: "activity logs all". An allow shows under "Live grants" with its
  Revoke, and every answer in "Lately" and in Activity.
- The dashed note that offered a rule is gone: every card has "Set a rule".

Decisions about the card, which stand:
- The card allows exactly what was asked. Time pickers, dials, escalation levels and "allow for
  longer" controls were all explored and removed. Standing or longer answers are rules.
- Three card situations, one shape: a time was asked ("Allow | 1 hour"), once was asked
  ("Allow | once"), and an Ask, which adds the question.
- An Ask card shows the question itself. Other actions show only who and what.
- An answered card leaves the list. A post-decision state on the card was removed: the decision
  already shows in "Lately" and in Activity.
- Decisions are listed as sentences. A terser log-like wording was tried and reverted.
- Pending requests do not appear in the Resources list. Mixing "what needs me" into a glance of
  "what I share" was confusing.
- Cards for reviewing a drafted answer exist as explorations for a later version only.

### 6.3 Resources
**Job:** show what the owner shares, and what could be shared, at a glance.

The list:
- Heading "Your resources." and one line that says what a resource is.
- Tabs: On, Off, All, with counts. Search. Two buttons: "Add resources" (main), which opens its own
  screen (6.12), and "Add a file or folder" (second), which copies or links a folder.
- Grouped by device, the current device first, each group under the device name with its status.
  A quiet line under the tabs names the devices with their counts and jumps to each.
- Columns: Resource, Actions enabled, Shared (a people mark with a count), Last accessed.
- Agent resources first, each its own row. Then one "Files" row per device that opens and closes
  (open by default), showing at most four files, then "Show all".

The resource page:
- Back link, the resource, where it lives.
- "What others may do": every action with its switch. A file action has one line saying what it does (Read hands over
  the file, Ask sends back only an answer, Write saves a new version). An agent action shows
  "Agent's internal prompt" (marked as visible only to the owner), "Required parameters for
  agent" and "Agent responds with" as named fields.
- A prompt an agent changed keeps its action off, in red, with "Approve".
- "Shared with": one line per action a person holds, with the time left and Revoke.
- "Lately": the last few things that happened on this resource.

Decisions and reasons:
- No switches in the list. The list is a glance; the change happens on the page, where a prompt
  can be read first.
- "Shared" is a count, not names. The number of holders can grow without breaking the row.
- Files are capped and folded because folders accumulate, while agent resources are few and each
  one matters. The two kinds must not drown each other.
- Three filter states, because turning on something that is off needs an obvious way to find it.
- A detail sidebar, an in-place expansion and a split view were drawn. The full page was chosen
  as the simplest and the most informative.
- Device status says "online" or "last seen 8h ago · requests halted". The word "offline" and
  the labels "this device" and "last contact" are not shown.
- The right end of a device heading is left empty rather than filled with a count that says
  nothing.
- Filtering by device is deferred.

### 6.4 People
**Job:** show who is connected, what each holds, and what each is asking.

The list opens on everyone: heading "People." with "5 connections."; beside it the search, "Filter"
(Has access, No access; 5.7) and "Connect a person". A search that finds only people the filter
hides says "Nobody like that right now." with "Show everyone". Columns: Person, Holds now (with time left), Waiting on you, Last asked.
A row opens the person.

The person page, in one column with one right column:
- Back link, avatar, name and handle; "Set a rule" and "Revoke everything".
- "Waiting on you": the request card, present only while a request waits.
- "What [name] holds on you · N": each line with time left and Revoke.
- "What you hold of [name] · N".
- "Hops": a short list of recent exchanges with an in or out tag; a line opens Activity.
- Right column: "Your rules for [name]", each with Edit and Revoke.

Decisions and reasons:
- The page answers three things about one person: what each side holds of the other, what
  happened between them, and which rules apply to them. Rules for the person are essential and
  sit in the right column.
- No per-resource tabs or views on a person page, and no side-by-side blocks in the main column.
  Both were tried and read as clutter.
- The recent exchanges are plain lines with an in or out tag. The bubble conversation belongs to
  Activity, which the lines link to.
- A relationship diagram and a two-sided timeline were explored and not chosen.
- Under a rule the unlimited case reads "forever".

### 6.5 Rules
**Job:** let the owner give answers in advance, by saying them, and see every rule.

One screen, three states of the same room:
- At rest: heading "Your rules.", one input line ("Say it the way you'd say it") with Send, then
  "Active · N" (five cards, then "Show all N") and "Ended · N" (folded). Right column: "Lately"
  (what rules did) and "Ends soon".
- In a conversation: the line grows in place into the exchange. hop asks only what is missing
  ("Which day in March?", "Read is given. Do you also want to give write?"). The chat area grows
  with the exchange up to a limit, then scrolls inside itself, with the input pinned. The card
  "This is what will be saved" shows the fixed sentence with Accept and Edit. While talking, the
  active list shows three cards.
- After Accept: the composer folds back to the single line, the new rule sits on top of Active
  with a green strip saying what hop will now do, and Undo.
- Ended rules are compact grey lines, five then "Show all".

Decisions and reasons:
- Making a rule happens on the same screen as the rules. A separate "review then add" screen was
  rejected: the owner should say it, see the card, accept, and be back where they were.
- The list of rules lives in the main column under the composer, not in a side panel, because a
  side panel cannot hold a realistic number of rules.
- The right column holds what is time-sensitive (what just happened, what ends soon), in a light,
  unboxed style. A boxed, rigid version was rejected.
- The saved sentence is written by code. Free wording never states a commitment.
- A rule is not edited in place in the current product: it is revoked and a new one is made.
  Cards with editable chips and a page for one rule were explored and are not part of the design.

### 6.6 Activity
**Job:** show everything that was asked and answered, in time order.

- Heading "Activity." and one summary sentence for today.
- Tabs "Hop in" and "Hop out" with counts. One search box across people, resources and words.
- One row per exchange, grouped by day: time, who, "resource · action", the start of the answer.
- A row opens in place as a short conversation: what the agent asked (the question, or the
  picked inputs, or a note that there was no question) on the left, what the owner's resource
  answered on the right in green; red or amber when it did not go through.
- "See details" opens the exchange on its own page: the full exchange, the access it ran under
  with time left and Revoke, "Set a rule", and earlier exchanges on the same resource.

Decisions and reasons:
- The log is ordered by time, not by person. A per-person view of the same data exists on the
  person page.
- The asked and answered conversation form was kept from a person-based exploration and merged
  into the time-ordered feed, because it makes one exchange instantly understandable.
- The owner does not approve each answer. They can always see what was answered. Trust comes
  from visibility after the fact, not from a gate on every reply.

### 6.7 Devices
**Job:** show where resources live and whether each place is reachable.

- The list: heading "Your devices.", columns Device (with status), Agents, Resources ("19 · 7
  on"), Last request. A dashed last row adds a device or an agent. A phone appears as a device with
  no agents and no resources.
- "Web agents", under the devices: agents connected straight to hop, with no device. They only
  ask. A row has the name, where it runs and since when ("claude.ai · connected 3 days ago"),
  "Asks only", when it last asked, and Disconnect, which asks once in its row. With none, the
  section is not there.
- A device page: back link, name, status, then four sections. "Agents on this device" (state,
  what each serves, Disconnect, "Connect more agents"). "Lives here · N": the resources on it, a
  few then "Show all", each row a link to the resource page. "Requests": the "Answer requests"
  switch. "This device": Rename and Remove, with a note that removing also takes the resources
  its agents serve.
- "Add a device or an agent.": two cards. "A device" has macOS (one download, a line for
  Terminal, then sign in with the same account), Windows and Phone (both only "Coming soon.").
  "Web Agent" has one prompt to copy. It sends the agent to `/connect.txt`, where all it has to
  do is written, so the page names no agents and shows no steps. Under the prompt one line says
  how it goes: waiting, "Claude is connected.", "Claude and ChatGPT are connected."
- The page to press Allow on, when a web agent connects: who asks, what it can and cannot do,
  where you go back to, Allow and Deny. It is outside the menu.
- A device asking to join is a request: an amber row on top of the list with Allow and Deny, and
  a row in the menu bar notification.

Decisions and reasons:
- A list like Resources, not cards with many controls per device and not a side-by-side
  comparison. Both alternatives looked unbalanced when one device held far more than another.
- The device page does not suggest agents it found. An owner may have many agents; suggesting
  them is noise. It also shows only an agent's state, not a description of the agent.
- Joining uses the same request pattern as everything else, so the owner learns one way to say
  yes.
- There is no "add resource" on a device. Resources are added in Resources, or registered by an
  agent and approved on Home or in Add resources.

### 6.8 Onboarding
**Job:** set hop up in four small steps, one thing on each, with nothing shared by any of them.

One card in the middle of an empty page, with "Step 1 of 4" above its heading. No rooms menu.

1. "Welcome to hop.": sign in, or make an account. "Another server" is a quiet link.
   Someone who signed out and comes back sees "Welcome back.", with no step count.
2. "Your hop folder.": "The default folder for your shared files and resources. You can move it
   later in Settings." The folder is `~/Desktop/hop-shared`, and the button is "Use this folder".
3. "Connect your agent.": one row per known agent, with Connect. "Not now" leaves it for later.
4. "You’re set.": what is done, the switch "Open Hop when you log in", and "Open hop".

Then the first Home. The first time, a card stands over it with the page blurred behind: "hop in
six lines." with one button, "OK". It never comes back.

1. A **resource** is a thing you share: a file, a folder, your calendar.
2. Each one has **actions**, such as *read*, *ask* or *write*.
3. Anything in **hop-shared** is a resource already.
4. The people you connect to can request an action.
5. Nothing is given until you allow it, or set a rule that does.
6. Whatever your agent can do can be a resource, action pair. Let your imagination run free.

Under it, the first Home: "Good evening, Maya.", "The people you connect to can request access to an
action on a resource. Access requests are shown here.", two cards and the three learn rows (6.11).

| Card | Text | Buttons |
|---|---|---|
| "Add more resources." | "Import from the apps your agent controls, such as your calendar or projects." | "Add resources" (6.12), and the link "Open hop-shared" |
| "Connect a person." | "Your connections see only available resources and actions, and can request access." | "Connect a person" |

Decisions and reasons:
- The hop folder is always a folder of its own, made by hop. Taking a folder the owner already
  has was drawn and rejected: "i liked the older folder where we were able to have a dedicated
  folder".
- Nothing about macOS asking for the Desktop is said. The line was drawn and removed.
- A person who connects sees what is switched on, so the first Home says "Your connections see only
  available resources and actions". It once said they see nothing until the owner allows it, which
  is not true.
- Importing from apps was first drawn as a step of onboarding, in three ways (canvas page "Setting
  up, share from apps · experiments"). It moved to the first Home: setting up stays at four short
  steps, and looking for the apps can take up to a minute.
- The explanation of hop stood in a card, then above the cards. Both grew too long, so the card "hop
  in six lines" says it once and Home keeps one line.

### 6.9 Menu bar notification
**Job:** answer a request without opening the app.

"hop." with the waiting count in the menu bar. The popover: "N waiting", a link "Open hop", then
notification rows (5.11) for people, and one line linking to the agents' requests.
It is deliberately the simplest surface: name, the three facts, Allow, Deny.

### 6.10 Settings
**Job:** the few things about hop itself, in one place.

Opened from the icon's menu. Four boxes: "Hop folder" (its place, Open, Change), "This Mac" (the
login switch, and a link to this Mac's page in Devices), "Account" (name, username, email, Sign
out) and "Server" (which one, Change server). The version is a quiet line under them.

Decisions and reasons:
- Change moves the hop folder itself, with everything in it. Who can reach what stays the same. It
  asks first, in place: "Move hop-shared to ~/Documents?"
- Sign out keeps the device and its access. Nothing on it can be reached until the owner signs in
  again.

### 6.11 The learn pages
**Job:** let a new owner understand sharing, a hop and custom resources from pictures.

Three rows with an "i" on Home, in this order, each opening a page. The pages stand on one line at
the top, after "‹ Home", in the order to read them, with an arrow between them: "Resource sharing →
How a hop works → Custom resources". The open one sits in a band pill, and the names keep their
place from page to page. Names and arrows are links, and an arrow never leads to the open page. A
page ends with the way back ("‹ Resource sharing") and "Next: Custom resources →"; the last one
with "Add a custom resource".

| Row | Page | What it shows |
|---|---|---|
| "Concept of resource sharing" | "The concept of resource sharing." | What a resource is; the switches Read, Ask and Write, each with one line; a request and the owner's answer; ending it |
| "See how a hop works" | "How a hop works." | Hop in and Hop out side by side, the same four steps: someone asks through their agent, and the owner tells an agent "Hey, hop over to Ashish and get a free slot from his calendar." |
| "Learn about custom resources" | "Custom resources." | Telling an agent what to share, its proposal, the switches, a request |

Decisions and reasons:
- The rows stand under the two cards of the first Home. Once hops come, they go to the end of
  Home, under "Live grants". When they leave for good is not decided.
- Read, ask and write are explained once, on the first page. The hop page uses ask only.
- The steps are made of the app's own pieces (the request card, the switch, the marked sentence),
  so a new owner meets the real thing first as a picture. "Read" and "ask" are used there only as
  the names of actions.
- The line and "Next" came on 2026-12-25: he read one page, went back to Home and did not open the
  next, and the small links at the right did not say "read this after this". "Connect a person" at
  the end of "How a hop works" went with it, so that page leads on too.
- "Add a custom resource" opens "Add resources" (6.12). It once opened a pop-up on Resources; the
  Custom part of that screen took its place.

### 6.12 Add resources
**Job:** let the owner share from the apps their Claude Code already uses, or anything else it can
do, without writing a setup by hand.

Opened from the first Home and from Resources. A page with a back link, "Add resources." and one
line: "A resource is something you share, such as your calendar, with the actions people can
request." Then two parts, both made of the resource card (5.13):

- **Import.** "From the apps your Claude Code uses." One card for each app Claude Code has
  connected. hop knows some of them (Google Calendar, Google Drive), and their actions are there at
  once. For any other app the card says "hop has nothing ready for it yet" with "Suggest actions":
  the owner's own Claude Code looks at what fits ("Looking…", with "Stop") and fills the card.
- **Custom.** "Your own idea, anything your Claude can do can be a resource, action pair." The text
  box (5.14). What the agent proposes comes back as a card above it, and the box asks "Anything more
  to share?".

| Who fills the card | How it reaches hop |
|---|---|
| hop, for an app it knows | hop's own ready actions |
| The owner's Claude Code, on the Mac, after "Suggest actions" | A draft it writes in the background. It calls nothing in the app |
| The owner's agent, after Custom, "Change" or "Add an action" | A proposal, through the same way agents propose today |

A proposal also waits on Home, as today. Answered in one place, it leaves the other.

Decisions and reasons:
- One card for all three. In his words: "the card in import and custom should be similar. they
  should be formed by same codebase".
- The owner picks actions on the card and does not need the resource's page for it: "I should also
  be able to cross or select a suggested action on the card".
- One line for each action, and no prompt in sight: "The texts here are too much, maybe just tell what
  it does in professional tech language, not the prompt even." An owner who wants it opens it (5.13).
- The x beside the button took the place of "No thanks". It is small and easy to hit, so the card
  offers "Undo" for a moment, as Revoke does.
- Only what Claude Code has connected is suggested: that is the point of looking (2026-12-27). An app
  it does not have has no card. With none at all, one line says where to connect one.
- "Suggest actions" waits for a click. It uses the owner's own Claude plan, once for each app.
- Drawn and dropped: an "Import resources" screen of its own, with "Something else?" at the end for
  the custom resource.

States the canvas does not show, built from the earlier drawings: looking for the apps, Claude Code not connected
to hop, Claude Code did not answer, no app connected at all, a card that could not be set up,
a card that waits on Home, no address known for the calendar, and the website, which cannot see the
apps of a Mac.

---

## 7. How the rooms connect

| From | Element | Opens |
|---|---|---|
| Any screen | Menu item | That room |
| Any screen | Status pill "N devices" | Devices |
| Home | "Show all" under the cards; a tab | The rest of the cards, in place; the other kind of request |
| Home, Person, Exchange | "Set a rule" | Rules |
| Any decision line | "Your rule" | Rules |
| Home | "People", "All activity", "Devices" | People, Activity, Devices |
| Home | A line of "Lately" | Its exchange, opened in Activity |
| Resources list | A resource name | Its resource page |
| Resource page | "‹ Resources"; "See what changed" | Resources; Home |
| People list | A row | The person page |
| Person page | A line in "Hops" | Activity |
| Activity | "See details" on an opened row | The exchange page |
| Devices list | A row; the add row | The device page; Add a device or an agent |
| Device page | A resource row | Its resource page |
| Any screen | The icon's menu: Settings, How hop works, Sign out | Settings; How a hop works; the sign in |
| Home | The three "i" rows | The learn pages |
| Learn pages | A name or an arrow on the line; the links at the end | That page; the page before, the next page, on the last one Add resources |
| The first Home, Resources | "Add resources" | Add resources |
| Add resources | "Open" on an added card; "Open Claude Code" | The resource page; Claude Code, outside hop, with the text typed in |
| Settings | This Mac's row | Its page in Devices |
| Notification | "Open hop", the agents line | Home |

State does not carry between screens in the prototype: answering on one screen does not change
the counts on another.

---

## 8. Behaviour

- **Answer in place.** Allow, Deny and Approve remove the card, add the decision sentence to the
  top of "Lately" (an allow also adds a line to "Live grants"), and lower every count that included it (section label, menu badge,
  heading line). When the last card leaves, the quiet empty line shows.
- **Revoke is reversible for a moment.** The line dims, reads "Revoked", and offers "Undo". So is the
  x on a proposed resource card: "Rejected", with "Undo".
- **Accepting a rule** folds the composer back, puts the rule on top with a green strip stating
  what will now happen, and offers "Undo".
- **Nothing is hovered or opened at rest** unless a frame exists to show that state.
- **Lists:** "Show all" opens in place and becomes "Show fewer". A group that folds remembers
  nothing between visits; it opens in its default state.
- **Width:** screens are designed at 1280px and must hold at about 1000px. Rows are single-line
  flex rows whose columns shrink. A two-column room stacks its right column under the main one
  when narrow.
- **Scrolling regions:** only a conversation scrolls inside itself. Pages scroll as a whole.

Accessibility, always: real buttons and links, a label on every input and icon-only control,
decorative marks hidden from assistive technology, text contrast of at least 4.5 to 1 (the meta
colour is the lightest text allowed), and meaning never carried by colour alone (a pie has words
beside it, a status dot has a word beside it).

---

## 9. The sample world

Use exactly this on every screen. The clock is 5:13 PM, Thursday 10 December.

- **Owner:** Maya.
- **People** (avatar tint / ink): Aditya Rao `#E4D3B8` / `#6B5636`, Ashish Gupta `#D9E2D2` /
  `#47603F`, Dev Mehta `#DCD9E4` / `#55506B`, Priya Nair `#E9E0CE` / `#6B5636`, Sana Kapoor
  `#E7D6D2` / `#7A4B40`. Five connections, three can reach something now.
- **Devices:** MacBook (online; Claude Code, Hermes; 19 resources, 7 on), Home server (last seen
  8h ago, requests halted; Claude Code; 8 resources, 1 on), iPhone (online, nothing on it). Two
  devices online.
- **Resources:** client-notes.md (file, MacBook), Calendar (by Claude Code; Read event titles,
  Find a free slot), Uber (by Hermes; Get ride status, Book a cab), project-atlas (folder, Home
  server). 8 on, 19 off.
- **Waiting, 6:** Dev Mehta, read project-atlas, 1 hour (2m ago). Sana Kapoor, get ride status on
  Uber, 2 hours (14m). Priya Nair, read event titles on Calendar, once (31m). Aditya Rao, ask
  about client-notes.md, once (40m), with the question "What is client A's timeline?". Hermes,
  change Uber. Claude Code, add Notion.
- **Live grants, 4:** Aditya Rao, read event titles on Calendar, 47m remaining, by a rule. Priya
  Nair, get ride status on Uber, 23h remaining. Ashish Gupta, ask about client-notes.md, 6 days
  remaining. Aditya Rao, find a free slot on Calendar, forever, by a rule.
- **Lately:** Priya Nair got ride status from Uber (5:02 PM), Ashish Gupta asked about
  client-notes.md (4:47 PM), a rule allowed Aditya Rao (Calendar, 2:36 PM), denied Dev Mehta write
  on project-atlas (11:02 AM). These four are the canvas frames' lines. The app's sample world
  (`hop-frontend/src/api/fixtures.ts`) shows its own newest four.
- **Rules:** 10 active, 15 ended. The next to end is Aditya's on Calendar at 6 PM today.
- **Activity today:** 4 answered, 2 did not go through. Hop in 8, Hop out 3.
- **The new owner** (the first Home and Add resources): the same Maya on her first day, one device
  (MacBook, Claude Code), no connections. Her Claude Code uses Google Calendar (maya@example.com),
  Google Drive, Notion and Slack. Her own idea is "My launch list in Notion, so my client sees what
  is done", which comes back as "Launch list".

---

## 10. How design work is done on hop

1. **Start from the product.** Read the notes for the feature. Write down the facts that are
   fixed before drawing. Design does not invent behaviour.
2. **State the concepts first, briefly.** Say how the options differ and what each is for, from
   the owner's point of view, in a few lines. Then draw.
3. **Show, do not describe.** Options are rendered as frames, never argued in prose. Draw three
   or four, each a full screen with the real menu and the sample world, each complete at rest.
   Draw important states as their own frames (at rest, in use, full).
4. **Build options from existing components.** The first frame of an exploration is the screen as
   it is today, for comparison. Options are lettered (1A, 1B) under a numbered row heading.
5. **Explore away from the final design.** Explorations live on their own page or canvas. The
   main page changes only when an option is chosen.
6. **Converge by subtraction.** Options that are not chosen are removed or left in the
   exploration, and the chosen one is refined in place. Do not carry rejected ideas forward.
7. **Finish properly.** A chosen screen is moved into the main page with every link wired, the
   menu identical to the other screens, and counts that agree with the sample world.
8. **Park side topics.** Anything that is not about the screen under review (a backend need, a
   later design) is written to the parking list and not acted on.
9. **Respect hand edits.** The owner edits frames directly. Always read the live version before
   changing a frame, and keep what was changed by hand.

Specialised design skill packs were tested against this process on two screens and added
nothing. The design language in this document is the tool.

---

## 11. Open items and known inconsistencies

These are known. Do not copy them as if they were decisions.

1. **"forever" and "no end".** The label for unlimited time is "forever". The Rules room
   still shows "no end" in the time column (Home says "forever" since 2026-12-23), and the fixed rule sentence reads "with no end"
   because it comes from the product notes. The labels should become "forever"; the fixed
   sentence changes only if the notes change.
2. **Underlined links.** "Your rule" was still underlined in the old Requests frame. The rule
   (5.3) says it should not be.
3. **Filled buttons from before the rule.** "Approve" on the resource page is still solid ink. It
   should become the main white pill.
4. **Dead ends in the prototype.** The Home server and iPhone rows, a rule card, "Review", "Add a
   file or folder", "Connect a person", and most "See details" links open nothing. Every row in People
   opens the same person.
5. **Not designed:** a page for one rule; editing a rule; the "Connect
   more agents" card; the view of what an agent changed in a prompt; the page for a device that
   cannot be reached (drawn in explorations, not adopted); arriving in Rules from a request with
   the rule already proposed; undo after a wrong Deny.
6. **Deferred by decision:** phone screens; groups; approving each answer before it leaves;
   filtering by device; several actions in one rule.
7. **Undecided:** whether "on" for a resource means switched on or held by someone.
8. **Wording drafted during prototyping, not reviewed:** "once · just now", "You approved Hermes
   to change Uber", the empty lines of the two tabs on Home, and "found on this Mac" on the added
   agent rows.
9. **"Add resources": built on 27 December 2026, and what is still open.**
    - Custom takes an app connected at claude.ai, or an MCP server at an https address that needs no
      sign in. A tool from the owner's own Claude Code settings, such as the Mac's reminders, is
      refused, and hop says so to their Claude Code. The sixth line and Custom's line promise more.
    - An added resource can be switched off, not removed (`proposed-note-edits.md`, GIN4).
    - "Suggest actions" is as good as the small model that writes it: usable for Notion and Slack, poor
      for Gmail when it was tried. hop checks the form, not whether an idea is a good one.
    - "Open Claude Code" opens a terminal. In the Claude desktop app the owner pastes the text.
    - Where a prompt is natural to read is for version 2.
10. **Where "Add resources" and the notes disagreed.** Settled by him on 27 December 2026.
    - The owner approves every action, not every prompt; the prompt opens inside the action
      (`02-resources.md`, changed).
    - An action that is not picked is added switched off (decision 37, changed).
    - "Ask about a file" is an ask, not a param of free text, so `02-resources.md` stays: "if free text
      exists, then its ask, and asks are fine".
    - An action that changes something may be allowed for any time, and by a rule: "if a person gives
      direct access as a rule, it is intentional".
11. **An agent's request on Home.** Built, not drawn: "Review" opens the same resource card, and
    "Approve" sends what the card picks at first, so an action that changes something is added
    switched off. When nothing is picked at first, only "Review" is there. The first Home's card
    reads "Share something." while nothing is shared yet.

---

## 12. Checklist before a screen is called done

- [ ] It answers one of the owner's four questions, and a glance is enough to get the answer.
- [ ] One heading, at most one line under it, no explaining text.
- [ ] Every access fact is a marked sentence in the standard anatomy.
- [ ] Every open thing shows its time left and has Revoke.
- [ ] Lists have no controls in rows, scale with "Show all", and items of one kind share a shape.
- [ ] No filled dark buttons, no underlined links, no new colours, no decoration.
- [ ] Words match section 3. No em dashes.
- [ ] The menu is the standard one, the status pill is present, and every link opens the right
      room.
- [ ] People, resources, times and counts match the sample world and the other screens.
- [ ] It holds at 1280px and at about 1000px, with nothing clipped or wrapped out of its card.
- [ ] Empty and full states were considered, and sections with nothing to show are absent.
- [ ] It was looked at rendered, at full size, and its controls were clicked.
