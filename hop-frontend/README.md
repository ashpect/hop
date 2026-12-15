# hop web app

The hop web app: the public **landing** page and the signed-in **app**, with
seven tabs: Home, People, Discover, Rules, Activity, Sharing, Agent. It
follows the final design in `../design/hop-final.dc.html`: warm paper, an
editorial serif, and "access is a living thing: it arrives, it drains, it can
be taken back".

Stack: **Vite + React 19 + TypeScript + TanStack Query + react-router**, and
`@clerk/clerk-react` for the optional Google sign-in. No UI kit: the design
system is `src/theme.css` (tokens as CSS variables) plus a handful of atoms in
`src/components/` (Pill, Avatar, DrainRing, Badge, Modal, Toast).

## Run (dev)

Prereqs: Node 20.19+ or 22.12+ (CI uses Node 22), and the hop server running
(`cd ../hop-backend && go run cmd/server/main.go`, on `:3000` with
`sample.env`; MySQL up).

```bash
npm install
npm run dev                                    # http://localhost:5173
# server not on localhost:3000? point at it:
VITE_API_BASE=http://192.168.1.42:3000 npm run dev
```

Open http://localhost:5173 for the landing page. Its **Create your world**
button opens the sign-in page. There, **Create your world** switches to sign
up, which registers you, signs you in and lands on Home. Home's empty state
walks you through connecting your AI and adding your first connection.

## Settings

Read when Vite starts (`npm run dev` or `npm run build`), from the shell or
from a `.env` file in `hop-frontend/`.

| Setting | Default | What |
|---|---|---|
| `VITE_API_BASE` | `http://localhost:3000` | The server's address: the base of every API call, and the address the app shows people, in the pairing note, the key note on the Agent page and `HOP_SERVER_URL` in the daemon command. Set but empty means the page's own origin, as the container build does |
| `VITE_CLERK_PUBLISHABLE_KEY` | empty | Clerk's key for "sign in with Google". Empty means no Google button, no Google sign-in pages, and the Clerk code never loads |
| `VITE_PORT` | `5173` | The dev server's port. If the port is taken, Vite stops instead of picking another |

## Scripts

```bash
npm run dev        # the dev server
npm run build      # tsc -b && vite build → dist/
npm run lint       # oxlint (.oxlintrc.json)
npm run preview    # serve dist/
```

CI runs `npm ci`, `npm run build` and `npm run lint` on Node 22. There is no
test script.

## Pages

| Path | Page |
|---|---|
| `/` | Landing, public |
| `/signin` | Sign in, or sign up |
| `/sso-callback`, `/sso-finish`, `/claim-username` | Google sign-in. Only when `VITE_CLERK_PUBLISHABLE_KEY` is set |
| `/home` | Home: "Needs you", "Who can reach you right now", "What just happened", "Your rules" |
| `/people` | Your connections, the connection requests waiting on you, and the ones you sent |
| `/people/:username` | One person: their live grants with Revoke, their requests waiting on you, the hops between you, your rules about them, Remove connection |
| `/discover` | Find someone by exact username, and ask to connect |
| `/rules` | The rule conversation on the left, your rules on the right |
| `/rules/:id` | One rule |
| `/activity` | Every hop, sent and received |
| `/sharing` | Your kinds of resource, who holds access to each, and "Define a kind" |
| `/agent` | Your agent and your API keys |
| `/device` | Approve a terminal's sign-in (`hop init`) |

Every page from `/home` down needs you signed in. Signed out, it sends you to
`/signin`, and back after you sign in. Any other path goes to `/home`.

## Where things live

- `src/theme.css`: the palette and type as tokens (CSS variables), and the
  shared classes, such as pills and cards. Change tokens here, not in
  components. The drain ring's colors are hex values in `src/lib/format.ts`
  (`COLORS`). The hop status colors are hex values in `src/lib/outcomes.ts`.
- `src/lib/format.ts`: time words, and the **drain** (steady, waning, fading:
  ring + number + word, never color alone). Also the one renderer for the
  moments in rule sentences (`sentenceParts`, `momentWords`, `sentenceText`,
  with `<Sentence>` in `src/components/RuleRow.tsx`).
- `src/lib/outcomes.ts`: hop statuses in human words ("answered", "waiting on
  you", "you declined it", "didn't go through"...). A failed request reads
  "didn't go through" for both sides, since a request fails for more than one
  cause; the opened row in Activity says which. An answered write that
  someone sent you reads "wrote to" (`actionPast` in `src/lib/format.ts`).
  A request your rule or you refused shows its log sentence instead
  (`RefusedLine` in `src/components/ui.tsx`).
- `src/lib/api.ts` and `src/api/*`: the typed client for the server's
  `/api/v1/*`, one file per area.
- `src/pages/*`: one file per page, except `/sso-callback`, which is
  `src/auth/SsoCallback.tsx`, next to the rest of the Clerk code.
  `src/components/Shell.tsx` is the signed-in frame: the top bar with the
  seven tabs, and the agent chip, which shows the last contact with your agent.
  It shows nothing before the first answer, and "Agent · couldn't check" while
  that load fails with no earlier answer to show. "Agent · not connected"
  comes only from a real answer that you have no receiver.
