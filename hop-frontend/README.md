# hop app

The owner's app: the UI for the client (`00-overview.md`, "Who does what").
It is built to the canvas in `../design/app-canvas/` and the rules in
`../hop-design.md`, and it speaks the owner's API of `../docs/internals.md`
part 3. Stack: Vite, React 19, TypeScript, TanStack Query, react-router, and
`@clerk/clerk-react` for the optional Google sign-in. No UI kit.

## Three ways to open it

| Way | How | Signing in |
|---|---|---|
| Through the client | `hop run` serves the built app on `127.0.0.1:3941`, and `hop open` opens it | None: the client's local door adds the device's credential |
| On its own | `npm run dev` (or any host that passes `/api` to the server) | The password form, and Google when a Clerk key is set |
| Fixtures | `VITE_FIXTURES=1 npm run dev` | None: the sample world of `hop-design.md` section 9, in memory |

On start the app asks `GET /local/v1/status` on its own origin (contract 4.9):
a 200 with the door's JSON means it runs through the client; a 401 means it
was opened from the door without `hop open`, and the app says only that;
anything else means it runs on its own. Then it asks `GET /api/v1/me` who the
owner is, and shows sign in only when that fails.

In the Hop app the door also answers before this Mac is set up. Setting up is
four steps: sign in (`/signin`, step 1), the hop folder (`/signin` again while
the status says `"step": "folder"`, step 2), then `/welcome`: connect your
agent and "You're set." (steps 3 and 4), which ends with
`POST /local/v1/welcome/done`. While the status says `welcome`, `/` goes to
`/welcome`. Inside the Hop app's window the page can also ask the shell
(`window.webkit.messageHandlers.hopAsk`) for Open Hop when you log in and for
the folder picker; outside it those rows are not there.

Every call goes to `/api/v1/...` on the page's own origin. In dev, the dev
server passes `/api` on to `VITE_API_BASE`. The fixtures world answers the
same calls with the same shapes, and Allow, Deny, switches and Revoke change
it, so every room can be looked at and tried with no server. A reload starts
the sample world again. Its door is the Hop app's, already set up: steps 1 and 2
and the first Home have no state there (the tests render them); `/welcome`
opens by its address.

## Settings

Read when Vite starts, from the shell or `.env` (see `.env.example`).

| Setting | Default | What |
|---|---|---|
| `VITE_API_BASE` | `http://127.0.0.1:3931` | Where the dev server passes `/api` on to: the hop server |
| `VITE_PORT` | `5191` | The dev server's port. If it is taken, Vite stops |
| `VITE_FIXTURES` | unset | `1`: the app answers from the sample world, with no server |
| `VITE_CLERK_PUBLISHABLE_KEY` | unset | Turns on "Continue with Google". Unset: no Clerk code loads |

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
| `src/lib/people.ts` | The People list: rows, the Has access, No access and All tabs, search |
| `src/lib/activity.ts` | Activity: what an exchange came to, its words, days, search, the summary |
| `src/lib/rules.ts` | Rules: what a rule did and has left, what ends soon, what goes in the chat box |
| `src/lib/queries.ts` | Each room's reads (they poll every 5 seconds) and changes |
| `src/lib/mode.ts` | Through the client, on its own, or fixtures |
| `src/lib/server.ts` | Change server: the caution for a plain http address beyond a home network; paths as `~/...` |
| `src/lib/testPage.tsx` | For the tests: a page rendered to markup in a mode, with its reads answered |
| `src/ui/` | The design system of `hop-design.md` sections 4 and 5, and `hop.css` |
| `src/rooms/` | Home, Requests, Resources, People, Rules, Activity, Devices, their pages, Settings and the learn pages |
| `src/pages/` | Sign in (and steps 1 and 2 of the Hop app), `/welcome` (steps 3 and 4), the Google steps, and `/device` (approving `hop init`) |

## Pages

| Path | Page |
|---|---|
| `/` | Home; the first Home while nothing waits, nothing is open, nothing happened lately, and nobody is connected or nothing is on |
| `/welcome` | Setting up the Hop app, steps 3 and 4: connect your agent, then "You're set." Only with a door, and with no rooms menu |
| `/requests` | Requests |
| `/resources`, `/resources/:id` | Resources, and a resource's page. `?add=custom` opens "Add a custom resource" (not in this version yet) |
| `/people`, `/people/:username` | People, and a person's page |
| `/rules` | Rules: the conversation, active and ended rules. `?rule=<id>` points at one rule |
| `/activity`, `/activity/:id` | Activity (`?side=out`, `?open=<id>`, `?q=<words>`), and one exchange |
| `/devices`, `/devices/:id`, `/devices/add` | Devices, a device's page, and adding a device |
| `/settings` | Settings: the hop folder and this Mac (with a door), the account, the server and Change server |
| `/learn/sharing`, `/learn/hop`, `/learn/custom` | How hop works, in pictures of the app's own parts |
| `/device?code=HOP-XXXXXX` | Approving a device's sign-in (`hop init`) |
| `/signin` | Sign in, when the app runs on its own; in the Hop app, steps 1 and 2 of setting up |

"Set a rule" and Edit on a saved rule go to `/rules` with router state
`{ say: "<sentence>" }`: the sentence goes into the chat box and nothing is
sent until the owner sends it.
