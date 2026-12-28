# hop app

The owner's app: the UI for the client (`00-overview.md`, "Who does what").
It is built to the canvas in `../design/app-canvas/` and the rules in
`../hop-design.md`, and it speaks the owner's API of `../docs/internals.md`
part 3. Stack: Vite, React 19, TypeScript, TanStack Query and react-router.
No UI kit.

## Three ways to open it

| Way | How | Signing in |
|---|---|---|
| Through the client | `hop run` serves the built app on `127.0.0.1:3941`, and `hop open` opens it | None: the client's local door adds the device's credential |
| On its own | `npm run dev` (or any host that passes `/api` to the server) | The password form, and "Continue with Google" when the server says Google sign in is on |
| Fixtures | `VITE_FIXTURES=1 npm run dev` | None: the sample world of `hop-design.md` section 9, in memory |

On start the app asks `GET /local/v1/status` on its own origin (contract 4.9):
a 200 with the door's JSON means it runs through the client; a 401 means it
was opened from the door without `hop open`, and the app says only that;
anything else means it runs on its own. Then it asks `GET /api/v1/me` who the
owner is, and shows sign in only when that fails; signed out, `/` is the
landing page, with the download of the Mac app and a link to sign in.

In the Hop app the door also answers before this Mac is set up. Setting up is
four steps: sign in (`/signin`, step 1), the hop folder (`/signin` again while
the status says `"step": "folder"`, step 2; in the Hop app's window the folder
and "Use another folder" open the folder picker), then `/welcome`: connect your
agent and "You're set." (steps 3 and 4), which ends with
`POST /local/v1/welcome/done`. While the status says `welcome`, `/` goes to
`/welcome`. Inside the Hop app's window the page can also ask the shell
(`window.webkit.messageHandlers.hopAsk`) for Open Hop when you log in and for
the folder picker; outside it those rows are not there.

Every call goes to `/api/v1/...` on the page's own origin. In dev, the dev
server passes `/api` and `/connect.txt` on to `VITE_API_BASE`. The fixtures world answers the
same calls with the same shapes, and Allow, Deny, switches and Revoke change
it, so every room can be looked at and tried with no server. A reload starts
the sample world again. Its door is the Hop app's, already set up: steps 1 and 2
have no state there (the tests render them); `/welcome` opens by its address, and
"Open hop" at its end starts Maya's first day: "hop in six lines", the first
Home, and Add resources with nothing added yet. Her Claude Code suggests, adds
and proposes there in a few seconds; it hears only of a text it was opened with,
not of one that was copied. Each copy of the prompt on `/devices/add` connects one
more web agent after four seconds. `/allow?request=x` asks about Claude, and
`/allow?request=expired` shows the end of a request.

## Settings

Read when Vite starts, from the shell or `.env` (see `.env.example`).

| Setting | Default | What |
|---|---|---|
| `VITE_API_BASE` | `http://127.0.0.1:3931` | Where the dev server passes `/api` and `/connect.txt` on to: the hop server |
| `VITE_PORT` | `5191` | The dev server's port. If it is taken, Vite stops |
| `VITE_FIXTURES` | unset | `1`: the app answers from the sample world, with no server |

## Scripts

```bash
npm ci
npm run dev        # the dev server on 127.0.0.1:5191
npm run build      # type check (tsc -b) and build to dist/
npm test           # vitest: the pieces that hold logic
npm run lint       # oxlint
```

## Where things live

| Path | What |
|---|---|
| `src/api/types.ts` | The types of contract part 6.2, and the kept sign-in shapes |
| `src/api/index.ts` | The typed API, one function per route of part 3 and the local door |
| `src/api/http.ts` | The real way: fetch on the own origin, errors as the server's plain text |
| `src/api/fixtures.ts` | The fixtures world |
| `src/lib/words.ts` | The sentence builders of contract part 7, in TypeScript |
| `src/lib/time.ts` | Moments in sentences, time left and its pie, "asked 2m ago" |
| `src/lib/resources.ts` | The Resources list: tabs, search, groups by device, four files then Show all |
| `src/lib/card.ts` | The resource card: what an app of Claude Code and a proposal make of it, what is picked at first, the field, the amber line |
| `src/lib/claudeBox.ts` | The text box for Claude Code: its steps, which waiting a new proposal ends, and the chips the owner flipped, which a card that Change brings keeps |
| `src/lib/answered.ts` | A proposal's Add and its x: the picks sent, Undo, and the deny that goes when its time ends or the page is left |
| `src/lib/people.ts` | The People list: rows, the filters Has access and No access, search |
| `src/lib/lately.ts` | The short lines of "Lately": who did what, and the past of an action's name |
| `src/lib/activity.ts` | Activity: what an exchange came to, its words, days, search, the summary |
| `src/lib/rules.ts` | Rules: what a rule did and has left, what ends soon, what goes in the chat box |
| `src/lib/queries.ts` | Each room's reads (they poll every 5 seconds) and changes |
| `src/lib/mode.ts` | Through the client, on its own, or fixtures |
| `src/lib/google.ts` | Google sign in: the start address, the address the server comes back to, the Hop app's browser way |
| `src/lib/webAgents.ts` | Which web agents came since `/devices/add` was opened, and how the page says it |
| `src/lib/server.ts` | Change server: the caution for a plain http address beyond a home network; paths as `~/...` |
| `src/lib/testPage.tsx` | For the tests: a page rendered to markup in a mode, with its reads answered |
| `src/ui/ResourceCard.tsx`, `src/ui/ClaudeBox.tsx` | The one resource card and the one text box, for Import, Custom and Review |
| `src/ui/` | The design system of `hop-design.md` sections 4 and 5, and `hop.css` |
| `src/rooms/` | Home, Resources, People, Rules, Activity, Devices, their pages, an agent's request, Settings and the learn pages |
| `src/pages/` | The landing page, sign in (and steps 1 and 2 of the Hop app), the steps after Google, `/welcome` (steps 3 and 4), `/device` (approving `hop init`), `/allow` (a web agent), and `/download` |

## Pages

| Path | Page |
|---|---|
| `/` | Home: what waits on you, in two tabs (From people, From your agents; `?waiting=agents` opens the second), and the live grants; the first Home while nothing waits, no grant is live, nothing happened lately, and nobody is connected or nothing is on. On its own and signed out, the landing page: what hop is, and the newest `Hop.dmg` with how to install it |
| `/welcome` | Setting up the Hop app, steps 3 and 4: connect your agent, then "You're set." Only with a door, and with no rooms menu |
| `/proposals/:id` | An agent's request to add or change a custom resource (Review on Home): its card, where the owner picks actions and adds it, or rejects it |
| `/resources`, `/resources/:id` | Resources, and a resource's page. The old `?add=custom` leads to `/resources/add` |
| `/resources/add` | Add resources: Import (a card for each app Claude Code uses, only with a door) and Custom (the text box for Claude Code, and what the agents proposed) |
| `/people`, `/people/:username` | People, and a person's page |
| `/rules` | Rules: the conversation, active and ended rules. `?rule=<id>` points at one rule |
| `/activity`, `/activity/:id` | Activity (`?side=out`, `?open=<id>`, `?q=<words>`), and one exchange |
| `/devices`, `/devices/:id` | Devices, with the web agents under them, and a device's page |
| `/devices/add` | Adding a device (the Hop app, then the same sign in) or a web agent (one prompt to copy, and who has connected since) |
| `/settings` | Settings: the hop folder and this Mac (with a door), the account, the server and Change server |
| `/learn/sharing`, `/learn/hop`, `/learn/custom` | How hop works, in pictures of the app's own parts |
| `/device?code=HOP-XXXXXX` | Approving a device's sign-in (`hop init`) |
| `/allow?request=<id>` | Allowing a web agent, such as Claude, to ask as you. On the website only, with no rooms menu |
| `/download` | The landing page's install card on its own, open to anyone |
| `/signin` | Sign in, when the app runs on its own; in the Hop app, steps 1 and 2 of setting up |

## Google sign in

The hop server runs Google sign in itself; the app has no setting for it and
loads nothing from Google. The card asks `GET /api/v1/auth/google` (in the Hop
app, at the card's server) and shows "Continue with Google" only when the
answer is `{"on":true}`. On its own the button goes to
`/api/v1/auth/google/start`; the server comes back to `/signin#google=<hand-over>`,
and the page takes the hand-over out of the address and posts it to
`POST /api/v1/auth/google/swap`. The answer is a session, or a step of
`/signin`: "Pick your username." for a new person, "You have an account." to
link the account that has the email, with its password once. A Google error
comes back as `#google_error=again` or `=unverified`, which the page turns
into its own sentence. In the Hop app, Google cannot be used in the app's own
window: the button asks the door (`POST /local/v1/setup/browser`), which opens
the browser at the server's `/device?code=...&with=google`; that page goes on
to Google by itself, and the card reads "Finish in your browser." with the
code to approve until the browser approves this Mac.

"Set a rule" and Edit on a saved rule go to `/rules` with router state
`{ say: "<sentence>" }`: the sentence goes into the chat box and nothing is
sent until the owner sends it.
