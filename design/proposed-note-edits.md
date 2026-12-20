# Proposed edits to the notes, from the build of 2026-12-16

For Ashish, to read after the overnight build. The notes `00` to `06` and `hop-design.md` were not changed by the build. Everything the build would change in them, had to assume, or does less of, is here, in three lists:

1. **Assumptions** (A): the open points of the notes, and what the build took as the answer.
2. **Gaps** (G): where the build does less than a note says.
3. **Proposed line changes** (P): a line of a note, and the line the build proposes in its place.

Each entry has an id that stays the same, the note and its line (line numbers as of 2026-12-15), the text as it is, the text proposed, and why. "Changes the code" marks an entry where your answer decides what the code does. Say yes or no to each. An id names its source: `A<note>-<open point>`; `G` and `P` alone for the contract; `-S` the server; `C` the client; `A` (after G or P) the app; `J` the join; `F` the fixes; `R` the reviews; `T` the ping-back build of 2026-12-20 (the asker told by itself, the time limits on the server, the take back), whose entries give line numbers as of 2026-12-20.

The build followed the proposed answer of most open points. Where it did not, or did less, the assumption says so and names the gap.

## At a glance

| Id | What | Changes the code |
|---|---|---|
| A02-1 | Budget of 10 questions a week, set on the server | yes (G2) |
| A02-2 | The Ask switch's words | no |
| A02-3 | An action switched off: grants stay, "Denied by the owner." | no |
| A02-4 | A resource that goes away: its grants end, its rules stay | no |
| A02-5 | "Add resource" opens the hop folder | no |
| A02-6 | A copy leaves out secrets; no warning | yes (GR1, GR2) |
| A02-7 | A write saves a new version; no keep or drop | yes (GR3) |
| A02-8 | Unique names; a second carries its device's name | yes (G3, PR1, GR9) |
| A02-9 | The hop folder is `hop` on the desktop | yes (PR2) |
| A02-10 | What the server holds for an action | no |
| A03-1 | A failed run: "The request could not be completed." | yes (G-S1) |
| A03-2 | Two minutes for a run | yes (GC2) |
| A03-3 | Four runs at a time | yes (GR4) |
| A03-4 | What the server keeps of a result | yes (G5, GC4) |
| A03-5 | The owner pays for a run | no |
| A03-6 | "Run tests to run commands" read as runs in the sandbox | no |
| A03-7 | A device's identifier is fixed | yes (GR9) |
| A03-8 | The asker names a username; two matches get both | yes (GR5) |
| A04-1 | No push: the result comes with the next same request (superseded by AT1) | no |
| A04-2 | A request waits 24 hours, then lapses | no |
| A04-3 | A rule accepted while a request waits answers it | yes (GF1) |
| A04-4 | The four sentences | no (P3) |
| A04-5 | Edit on a saved rule replaces it | no (PA10) |
| A04-6 | An action off, a resource gone, while grants are held | no |
| A05-1 | An invite link | yes (GA2) |
| A05-2 | The first run's words | no (PA1) |
| A05-3 | An asker with an agent alone works too | no |
| A05-4 | A wish to connect shows in People | yes (G1) |
| A05-5 | Sign in: approve in the browser, no code typed | no |
| A05-6 | The hop folder's place | no (A02-9) |
| A05-7 to A05-9 | Hop.app: its folder, opening at login, one person at a time | no |
| A05-10 to A05-13 | Onboarding in four steps, moving the hop folder, signing out, the learn pages | no |
| A05-14 | Sign in with Google, run by the hop server | yes |
| A05-15 | One account for one email: the password once to link | yes |
| A05-16 | An account made with Google has no password | yes |
| A05-17 | Hop.app signs in with Google in the browser | yes |
| AT1 | Tasks, not channels: an agent that takes MCP tasks is told the result by itself | yes |
| AT2 | The numbers: 24 hours, 10 minutes, 150 seconds and 2 minutes, a fetch limit of 24 hours, a link of 1 hour, 45 seconds | yes |
| AT3 | A one-time run comes back when nothing reached the asker and nothing changed | yes |
| AT4 | An ask's question counts once the device took the run | yes |
| AT5 | "Taken back" is the word for the asker's cancel | no |
| AT6 | Revoke, a deny rule, an action off or a connection removed does not stop a run already taken | yes (your open point) |
| AT7 | A write's new version appears only after the server took the result | yes |
| G1 to G5, G-S1, G-S3 to G-S5, GC1 to GC4, GA1 to GA5, GF1 | Gaps from the builders | see each |
| GR1 to GR14 | Gaps from the reviews, not fixed | see each |
| GT1 to GT6 | Gaps from the ping-back build | see each |
| P1 to P9, P-S1 to P-S5, PC1, PC2, PA1 to PA11, PJ1, PF1, PF2 | Proposed lines from the builders | see each |
| PR1 to PR3 | Proposed lines from the reviews | see each |
| PT1 to PT12 | Proposed lines from the ping-back build | see each |

## 1. Assumptions

**A02-1. The question budget.** Changes the code.
- Note: `02-resources.md` line 262, open point 1.
- As it is: "Proposed: 10 a week for each person on each resource, and the owner can change the number on the resource's page."
- The build: 10 a week for each person on each resource, from the server setting `ASK_BUDGET_PER_WEEK`. The page cannot change it (G2).
- Proposed: "10 a week for each person on each resource, set on the server. The resource's page shows it." Or keep the note, and the page gets a control later.
- Why: the build plan (`impl/20-v1-build.md`, in git history) point 8 says "set in configuration".

**A02-2. The words on the Ask switch.**
- Note: `02-resources.md` line 263, open point 2.
- As it is: "Proposed: the switch reads "Sends back only an answer. Each person has a weekly budget of questions.""
- The build: as proposed. Proposed: settle it as written.
- Why: decision 39 sends answers under a grant without the owner each time.

**A02-3. Switching an action off while people hold grants on it.**
- Note: `02-resources.md` line 264, open point 3.
- As it is: "Proposed: the grants stay and keep running down, and the asker is told "Denied by the owner.""
- The build: as proposed. Its waiting requests, and the allowed ones its device has not taken yet, are refused too (`action_off`). Switched on again, the same grants work.
- Proposed: settle it, and add: "Requests that wait on it are refused."
- Why: nothing runs while it is off (decision 24); a request left waiting would be allowed into an action that is off.

**A02-4. A resource that goes away.**
- Note: `02-resources.md` line 265, open point 4.
- As it is: "Proposed: the resource leaves the list, the grants on it end, and the rules about it stay as history and answer nothing."
- The build: as proposed. The Rules room shows such a rule under Ended (PJ1). While the hop folder itself is missing nothing goes (GR7, fixed).
- Proposed: settle it as written, with PJ1.
- Why: a rule names a resource by id; a resource that comes back is a new one.

**A02-5. The "Add resource" button.**
- Note: `02-resources.md` line 266, open point 5.
- As it is: "Proposed for Version 1: it opens the hop folder."
- The build: as proposed, through the client (`POST /local/v1/open-folder`), and the app then says where to drop a file. The app on its own, with no client, only says where.
- Proposed: settle it as written.
- Why: the hop folder is the only way in for files in Version 1.

**A02-6. Folders that hold secrets.** Changes the code.
- Note: `02-resources.md` line 267, open point 6.
- As it is: "Proposed: a read, and the box of an ask or a write, leave out what `.gitignore` excludes, and Hop warns when a folder looks like it holds secrets."
- The build: a read's package and every box copy leave out `.git`, `.env` files (`.env`, `.env.*`, `*.env`), what the `.gitignore` files exclude, and links. There is no warning (GR1). Three `.gitignore` forms are read differently from git (GR2).
- Proposed: keep the note; the warning and GR2 are work still to do. Or drop "and Hop warns" if you do not want it.
- Why: the leaving out is built; the warning has no design yet.

**A02-7. A new version after a write.** Changes the code.
- Note: `02-resources.md` line 268, open point 7.
- As it is: "Proposed: the asker is told that a new version was saved. The owner sees it on the resource's page and chooses to keep it or drop it."
- The build: the asker is told "A new version was saved as client-notes.v2.md." The version is saved next to the original and is a resource of its own, every action off. The owner cannot keep or drop it on a page; deleting the file in the hop folder drops it (GR3). A write that changes nothing saves nothing (PC1).
- Proposed: keep the note, and build keep and drop; or "The owner sees it in Resources, every action off, and drops it by deleting the file."
- Why: keep and drop has no screen in the canvas.

**A02-8. Names.** Changes the code.
- Note: `02-resources.md` line 269, open point 8.
- As it is: "Proposed: a name is unique for an owner, and the second `drafts` shows as "drafts (Home server)". A renamed file is the same resource and keeps its grants and rules."
- The build: names are unique (case and accents ignored), and a taken name gets ` (<device name>)`. A renamed file on Hop's own client is a new resource (G3). The device's name in a name is shown to connections too (PR1). Two devices with the same name make the qualifier point at no single device (GR9).
- Proposed: see G3, PR1 and GR9.
- Why: the server keys a resource by the client's key; Hop's client uses the file's name as its key.

**A02-9. The hop folder on the desktop.** Changes the code.
- Note: `02-resources.md` line 270, open point 9; and `05-onboarding.md` line 119, open point 6.
- As it is: "Proposed: yes."
- The build: `~/Desktop/hop-shared` by default (`--folder` or `HOP_FOLDER` to change it), made when missing. If a folder is already there and holds things, `hop init` stops and asks for another place, or for `--use-folder` (PR2, built).
- Proposed: PR2.
- Why: on Ashish's Mac `~/Desktop/hop` already holds 13 code projects.

**A02-10. What the server holds for an action.**
- Note: `02-resources.md` line 271, open point 10.
- As it is: "Proposed: a name, what the action needs (free text, or typed parameters: a date, a number, one of a list), what it gives back (text, a file, or named fields), and its switch. A prompt never goes to the server."
- The build: a name, what it needs (`nothing`, `question`, `instruction`, or typed `params`: `date`, `number`, `one_of`), what it gives (`text`, `file`, `version`, or named `fields`), and its switch. A custom action cannot take free text: only a file's ask and write do.
- Proposed: "... what the action needs (nothing, a question or an instruction for a file, or typed parameters: a date, a number, one of a list) ..."
- Why: "Parameters are typed and limited" (02), and the screen runs only on a file's question or instruction.

**A03-1. A run fails or runs out of time.** Changes the code.
- Note: `03-client-execution.md` line 242, open point 1.
- As it is: "Proposed: the asker is told "The request could not be completed." The owner sees it in Activity."
- The build: as proposed, but the owner sees only what the asker was told, not the client's reason (G-S1).
- Proposed: see G-S1.
- Why: the stored request has no column for the client's reason.

**A03-2. Limits for each run.** Changes the code.
- Note: `03-client-execution.md` line 243, open point 2.
- As it is: "Proposed: two minutes for a run, and no network in a box."
- The build: two minutes, then the run and everything it started are stopped. The run's tools have no network, but Claude Code's own process reaches port 443 (GC2).
- Proposed: see GC2.
- Why: Claude Code calls its model from the same process that runs its tools.

**A03-3. How many runs at once.** Changes the code.
- Note: `03-client-execution.md` line 244, open point 3.
- As it is: "Proposed: a device runs a few at a time, the rest wait their turn, and nobody is refused for that."
- The build: four at a time; the rest wait on the server. But a request still waiting its turn 10 minutes after it was allowed fails as "cannot be reached", also on a device that is online (GR4).
- Proposed: keep the note; GR4 is a fault.
- Why: the 10 minute sweep is meant for a device that went quiet.

**A03-4. What the server keeps of a result.** Changes the code.
- Note: `03-client-execution.md` line 245, open point 4.
- As it is: "Proposed: a file from a read passes through and is not kept. A folder goes as one package, with a size limit to be set."
- The build: every question and answer is kept. A read's file waits on the server until the asker fetches it, one hour after the link, at most 24 hours (G5). A folder goes as one zip of at most 50 MB. A box copy is at most 500 MB (GC4).
- Proposed: see G5 and GC4, and set the package limit to 50 MB.
- Why: with no push, a file has to wait somewhere.

**A03-5. Who pays for the thinking in an ask.**
- Note: `03-client-execution.md` line 246, open point 5.
- As it is: "Proposed: accept this for Version 1, with the time limit and the question budget."
- The build: a run uses the owner's own Claude Code sign in, and runs only after the owner connected Claude Code in the app. Each run is also capped at 0.50 USD and 16 turns.
- Proposed: settle it as written.
- Why: the owner's agent does the work.

**A03-6. "Run tests to run commands."**
- Note: `03-client-execution.md` line 247, open point 6.
- As it is: "Proposed: my reading." (the client runs a request's commands inside the sandbox)
- The build: as proposed. There is no test run of the sandbox at setup.
- Proposed: settle it as written.
- Why: no source asks for a setup test.

**A03-7. The device's identifier and its name.** Changes the code.
- Note: `03-client-execution.md` line 248, open point 7.
- As it is: "Proposed: the identifier is fixed when the device joins. Rename changes only the name shown. A second "macbook" gets a number."
- The build: as proposed for the identifier (`hop@maya-macbook-2`). The shown name of the second device stays "MacBook" (GR9).
- Proposed: "... A second "macbook" gets a number, in its identifier and in its name ("MacBook 2")."
- Why: two devices with one name cannot be told apart in Devices or Resources.

**A03-8. What the asker's agent can call.** Changes the code.
- Note: `03-client-execution.md` line 249, open point 8.
- As it is: "Proposed: the agent names a username, and with two matches it is told both."
- The build: two tools, `hop_offers` and `hop_request`. The person is an exact username first, then the connections whose name, or a word of it, matches. With two connections by name, `hop_offers` gives both and `hop_request` asks the agent to name one. An exact username of someone who is not a connection wins over a connection by name, and the agent is told "You are not connected to this person." (GR5).
- Proposed: keep the note; GR5 is a fault.
- Why: the username match comes first so that an exact name is never ambiguous.

**A04-1. No push.**
- Note: `04-grants.md` line 211, open point 1.
- As it is: "Proposed: the result of the request that already ran is handed over, and the action is not run a second time."
- The build: as proposed. "The same request" is the same asker, owner, resource, action and inputs; the period does not count.
- Proposed: settle it as written, with that line added.
- Why: the agent may send the same request with another period.

**A04-2. How long a request waits.**
- Note: `04-grants.md` line 212, open point 2.
- As it is: "Proposed: 24 hours. Then it lapses, and it is logged as lapsed, not as denied."
- The build: as proposed. Proposed: settle it as written.
- Why: as the note says.

**A04-3. A rule accepted while a request waits.** Changes the code.
- Note: `04-grants.md` line 213, open point 3.
- As it is: "Proposed: the new rule answers the waiting request at once."
- The build: as proposed, at Accept, for a rule that covers that moment. A rule that starts later does not answer the requests that still wait when it starts (GF1).
- Proposed: see GF1.
- Why: settling at a later start needs a sweep.

**A04-4. Sentences for the asker's agent.**
- Note: `04-grants.md` line 214, open point 4.
- As it is: "Proposed: "The question was refused." when the screen refuses. "No questions left this week." past the budget. "The owner's device cannot be reached right now." for the device. "The request could not be completed." for a run that failed."
- The build: as proposed. The screen's refusal of a write's instruction also says "The question was refused." (P3).
- Proposed: settle it, with P3.
- Why: as the note says.

**A04-5. Edit on a saved rule.**
- Note: `04-grants.md` line 215, open point 5.
- As it is: "Proposed: Edit saves a new rule and revokes the old one in one step."
- The build: as proposed, since the fix of review finding F2 (PA10). Until that fix, Edit only filled the chat box and the old rule kept answering.
- Proposed: PA10.
- Why: decision 17 keeps a row as it is; a replacement is a new row and a revoke.

**A04-6. An action switched off, or a resource that goes away, while people hold grants on it.**
- Note: `04-grants.md` line 216, open point 6.
- As it is: "(`02-resources.md`, open points 3 and 4)."
- The build and proposed: A02-3 and A02-4.

**A05-1. An invite link.** Changes the code.
- Note: `05-onboarding.md` line 114, open point 1.
- As it is: "Proposed: a link is a shortcut for someone with no account yet. It leads them to sign up, and then opens the same question to connect."
- The build: no link (GA2). Proposed: keep the note for later.
- Why: connecting is by username (decision 27).

**A05-2. Words on the first-run screen.**
- Note: `05-onboarding.md` line 115, open point 2.
- As it is: "Proposed: the screen changes to "connections", "Connect a person" and "sending your requests"."
- The build: as proposed (PA1). Proposed: settle it, with PA1.

**A05-3. Does a person who only sends requests need the app?**
- Note: `05-onboarding.md` line 116, open point 3.
- As it is: "Proposed: in Version 1 everyone installs the app. A way to take part with an agent alone comes later."
- The build: everyone who shares installs the client. An asker with an agent alone also works: an API key from the API (`POST /api/v1/keys`) and `claude mcp add`, as before.
- Proposed: "In Version 1 everyone who shares installs the app. An agent alone can send requests with an API key."
- Why: the server kept the API key path, and the end to end run uses it for every asker.

**A05-4. Where the other person accepts a connection.** Changes the code.
- Note: `05-onboarding.md` line 117, open point 4.
- As it is: "Proposed: an ask to connect shows at the top of the People room and in the notification, with Accept and Decline."
- The build: at the top of People (PA2). No notification (G1).
- Proposed: PA2.

**A05-5. How sign in works.**
- Note: `05-onboarding.md` line 118, open point 5.
- As it is: "Proposed: left to the build, with one rule: a new device never needs a code typed in."
- The build: `hop init` opens the app's page `/device?code=HOP-XXXXXX`; the owner, signed in there, clicks Approve. The code is in the address and is never typed.
- Proposed: "A new device signs in by `hop init`: the browser opens, the owner clicks Approve. Nothing is typed."
- Why: it is the device sign in the server had.

**A05-6. Where the hop folder goes.**
- Note: `05-onboarding.md` line 119, open point 6. As A02-9.

**A05-7. The hop folder is `~/Desktop/hop-shared`.**
- Note: `05-onboarding.md` line 119, open point 6, and `02-resources.md`, open point 9.
- The build: hop makes a folder of its own, `~/Desktop/hop-shared`, at step 2 of its onboarding. When that one holds things already, it is `hop-shared-2` to `-9`. It never takes a folder that holds things.
- Proposed: "Hop makes one folder of its own on the Desktop, hop-shared. You can move it later in Settings."
- Why: your words of 2026-12-16: "the path where you actually keep all of the shared should be, say, /desktop/hop-shared", and "i liked the older folder where we were able to have a dedicated folder".

**A05-8. Hop.app opens at login.**
- The build: "Open at Login" switches itself on once, the first time hop runs signed in from Applications. The Hop menu switches it off.
- Proposed: a new line in `05-onboarding.md`: "Hop opens when you sign in to the Mac. You can switch that off."
- Why: a device that is not running answers nothing.

**A05-9. One person at a time for each Mac user.**
- The build: another account that signs in gets a hop folder of its own and no connected agent, never the files or the Claude Code entry of the account before.
- Proposed: a new line in `05-onboarding.md` that says so.
- Why: the second person must never share the first one's files.

**A05-10. Onboarding is four steps on one card.**
- Note: `05-onboarding.md`, "The steps" (steps 2 to 4) and "Step 4: connect an agent".
- As it is: the first-run screen, with "Your world is empty right now. No one can reach your stuff, and nothing can, until you say otherwise."
- The build: sign in, your hop folder, connect your agent, you're set; then the first Home with "Share something." and "Connect a person." The old first-run screen is gone, and its sentences with it. Claude Code connects, and the others read "coming later" (GA1).
- Proposed: the steps and the screen described as the design has them (`hop-design.md` 6.8).
- Why: your design, approved on 2026-12-17.

**A05-11. The hop folder can be moved.**
- The build: Settings, Hop folder, Change. The folder moves with everything in it, on the same disk. Every switch and every grant stays.
- Proposed: a new line in `05-onboarding.md`: "You can move the hop folder in Settings. Who can reach what stays the same."
- Why: your words: "this should be setting in the settings page later on".

**A05-12. Signing out.**
- Note: `05-onboarding.md`, "Leaving", which has no line for it.
- The build: Sign out in the icon's menu, and in Settings. The device stays, with its resources, its switches and its grants, but nothing on it can be reached, and the Claude Code on it can send nothing. Signing in again as the same person brings all of it back. Another person gets a device and a folder of their own.
- Proposed: a new line in "Leaving": "Signs out on a device | Nothing there can be reached, and its agents send nothing, until the same person signs in again. Nothing is deleted."
- Why: your words: "there should be certain options like sign out".

**A05-13. The learn pages.**
- The build: three pages behind the "i" rows on Home: resource sharing, how a hop works, custom resources (`hop-design.md` 6.11). "Add a custom resource" opens a pop-up that says "Coming later": how it reaches the agent is not decided (`02-resources.md`, "the proposal").
- Proposed: nothing in the notes.
- Why: your words: "this could be very important part while onboarding".

**A05-14. Sign in with Google.** Changes the code.
- Note: `05-onboarding.md` line 19, step 2, and line 118, open point 5.
- As it is: "2. Sign in | Signs in, and picks a username the first time" and "Proposed: left to the build, with one rule: a new device never needs a code typed in."
- The build: the sign in card has "Continue with Google" above the username and password when the server has `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`. The hop server talks to Google itself, with no outside sign-in service. A first Google sign in picks a username, filled in from the email. Google must say the email is verified.
- Proposed, step 2: "Signs in with a username and password, or with Google. A first sign in with Google picks a username."
- Why: your words of 2026-12-19: "instead of password, people could just say Google sign in" and "I just want to use our own hop".

**A05-15. One account for one email.** Changes the code.
- Note: no note says that an account has an email.
- The build: Google finds the account that has its email, in any case. The first time, hop asks for that account's password once, and from then on Google signs in to it. hop never checked the email typed at sign up, so the email alone does not open an account. When the account with that email is linked to another Google account already, Google is refused: "The hop account with this email cannot be linked to this Google account."
- Proposed: a new line under step 2 of `05-onboarding.md`: "Google finds the account that has its email. The first time, you type that account's password once."
- Why: your words: "Say I signed up with an email and password, but I then ... use the same email to sign in. That should work."

**A05-16. An account made with Google has no password.** Changes the code.
- The build: it signs in only with Google. A password typed for it gets "This account signs in with Google.", on the sign in page, in Hop.app's first step, and on the page that connects claude.ai or ChatGPT. A password cannot be added later, and Google cannot be taken off an account.
- Proposed: nothing in the notes.
- Why: your words: "if someone has signed up from Google and they're trying to log in through password with the same email, that won't work because obviously they don't have a password."

**A05-17. Hop.app signs in with Google in the browser.** Changes the code.
- Note: `00-overview.md` line 112, decision 40, and `05-onboarding.md` line 64.
- The build: Google refuses to sign in inside an app's own window. In Hop.app's first step, "Continue with Google" opens your browser, which goes straight on to Google. You sign in there, check that the code on the page is the one Hop.app shows, click "Approve this device", and Hop.app goes on to its second step by itself. It is the sign in of `hop init` (A05-5). Nothing is typed.
- Proposed: nothing. Decision 40 holds: the owner signs in, by way of the browser.
- Why: Google's rule for apps that show web pages in their own window.

### From the ping-back build

Line numbers as of 2026-12-20.

**AT1. Tasks, not channels.** Changes the code.
- Note: `00-overview.md` line 45, decision 31. Supersedes A04-1.
- As it is: "If the asker's agent was already told to wait, Hop pushes the result to it, where the agent has a way to be reached (to be tried: channels in Claude Code). Where the agent has no such way, it gets the result the next time it sends the request."
- The build: an agent that takes MCP tasks gets a task, and is told the result by itself. The task's status line ("Access request not approved yet." while the owner has not answered) shows in Claude Code's `/tasks`, and the agent reads it out when the person asks how the request is going. Other agents as before: they get the result the next time they send the request (GT1).
- Proposed: see PT1, PT4, PT8, PT11 and PT12.
- Why: the trials of 2026-12-19 and 2026-12-20 with Claude Code, and your "makes sense". Claude Code on the MCP protocol of 2026-07-28 follows a task by itself and can take it back; channels were not built.

**AT2. The numbers.** Changes the code.
- Note: `04-grants.md` line 212, open point 2, and `03-client-execution.md` line 243, open point 2.
- As it is: "Proposed: 24 hours. Then it lapses, and it is logged as lapsed, not as denied." and "Proposed: two minutes for a run, and no network in a box. A network switch for one resource, for things like running a project's tests, can come later."
- The build: a request waits 24 hours for the owner; an allowed request waits 10 minutes for its turn on the device; a run has 150 seconds on the server from when the device took it, and 2 minutes on the device as a backstop; a new fetch limit of 24 hours after the result came in; a download link works 1 hour from the first fetch; an agent with no tasks gets its answer within 45 seconds of the call's start. The asker cannot name a shorter wait.
- Proposed: settle the numbers as built, with PT7 for the run.
- Why: the numbers stay as they were; the fetch limit is new, so a result nobody comes for is not kept for ever. 45 seconds stays under Claude Code's 60 second wait for a first answer.

**AT3. The one-time run comes back when nothing reached the asker and nothing changed in the hop folder.** Changes the code.
- Note: `04-grants.md` line 89, "How long a grant lasts" (and P-S2).
- As it is: "Once is also a grant. It is made, it lets one run through, and it is used up. It is recorded like any other grant."
- The build: the once grant is live again after the run limit, a lost device, a take back, the fetch limit, and a run the device refused or that failed on it. A write whose version was saved counts as used: taken back or not picked up after it ran, its once grant stays used. "Nothing reached the asker" holds because the asker's own Activity shows an answer only once their agent was handed it. Known gap: there is one open grant row for each person, resource and action, so when you allowed a second one-time request of the same kind while the first still ran or waited to be fetched, a run that comes back is lost or used up by that second Allow (`TODO.md`, Known small problems).
- Proposed, added to P-S2's line: "It also comes back when the run ends with nothing sent to the asker and nothing changed in the hop folder: it ran out of time, the device was lost, the asker took it back, or the result was never picked up. A write whose new version was saved counts as used."
- Why: a once grant used up by a run that gave the asker nothing would leave the person with nothing. A one-time write that keeps running out of time comes back each time, so it can run without end (`TODO.md`, Needs Ashish).

**AT4. An ask's question counts once the device took the run.** Changes the code.
- Note: `04-grants.md` line 110.
- As it is: "Each person has a weekly budget of questions. A question past the budget is refused until the week turns."
- The build: a question counts in the week once the owner's device took the run, even if no answer arrived (it ran out of time, the device was lost, the asker took it back, or the device refused it). A question no device took (unreachable before its turn) does not count.
- Proposed: add: "A question counts once the owner's device has taken it, answered or not."
- Why: once the device took it, Claude Code may already have read the file for it.

**AT5. "Taken back" is the word for the asker's cancel.**
- Note: `hop-design.md` line 168, which keeps "Cancel" off the screens.
- As it is: "| Revoke, then "Revoked" with "Undo" | Remove access, Cancel |"
- The build: the asker's agent can take a request back. It is told, and the owner's Activity shows, "Taken back by the asker." A result that ran and was then taken back or not picked up keeps its answer in the owner's Activity, with that sentence under it.
- Proposed: settle it as built.
- Why: "Cancel" stays off every screen; "taken back" says who did it.

**AT6. A running request is not stopped by Revoke, a deny rule, an action off or a connection removed.** Changes the code if you say stop.
- Note: `04-grants.md` line 153.
- As it is: "A rule change does not stop a request that is already running. It finishes. What a new rule does to a request that waits is open point 3."
- The build: as the note says, for every one of them: a run the device already took finishes, and its result is stored and told. Removing a device and "Answer requests" off do not stop it either. Only the asker's take back, the run limit and a lost device stop a run the device took.
- Proposed: keep the note, or "... It is stopped, and nothing is sent." Your open point (`TODO.md`, Needs Ashish).
- Why: the server can now tell a device to stop a run; whether a change of the owner's should use that is yours.

**AT7. A write's new version appears only after the server took the result.** Changes the code.
- Note: `02-resources.md` line 268, open point 7.
- As it is: "Proposed: the asker is told that a new version was saved. The owner sees it on the resource's page and chooses to keep it or drop it."
- The build: the device keeps the new version under a hidden name in the hop folder until the server has taken the result, then puts it in place next to the original. When the server refuses the result, or says stop, it is deleted. A device on Hop 1.0.141 or older still saves it first (GT2).
- Proposed: add: "The new version shows in the hop folder only once the server has the result."
- Why: a version saved for a run the server already ended would change the hop folder with nothing told to anyone.

## 2. Gaps: where the build does less than a note says

### From the contract (`docs/internals.md`)

**G1. No notification with Allow and Deny.** Changes the code.
- Note: `00-overview.md` line 95, decision 24.
- As it is: "A request that waits for the owner shows on every device of the owner, in Requests and as a notification with Allow and Deny."
- The build: every client can poll what waits (`GET /api/v1/requests`), and the app shows it in Requests on every device, where any device can answer. There is no notification with buttons, and no notification for a wish to connect (A05-4).
- Proposed: keep the note; the notification comes with the native window and menu bar item.
- Why: the build plan (`impl/20-v1-build.md`, in git history) leaves the native window and menu bar item out of this build.

**G2. The question budget is one setting, not a number on the resource's page.**
- Note: `02-resources.md` line 262, open point 1.
- As it is: "10 a week for each person on each resource, and the owner can change the number on the resource's page."
- The build: 10 a week for each person on each resource, from the server setting `ASK_BUDGET_PER_WEEK`. The page cannot change it.
- Proposed: A02-1.
- Why: the build plan (`impl/20-v1-build.md`, in git history) point 8 says "set in configuration".

**G3. A renamed file is a new resource on Hop's own client.** Changes the code.
- Note: `02-resources.md` line 269, open point 8.
- As it is: "A renamed file is the same resource and keeps its grants and rules."
- The build: the server keeps a resource when a client sends the same key with a new name. Hop's own client keys an item by its name, so a renamed item is a new resource, with every switch off, no grants, and no rules about it.
- Proposed: keep the note; the client changes later.
- Why: keeping a key across renames needs the client to track files by more than their name. The server already allows it.

**G4. "Lately" on a resource shows requests only.**
- Note: `02-resources.md` line 178, "A resource's page".
- As it is: "Lately | The last things that happened on this resource". The canvas has "You turned on Get ride status" in it.
- The build: the log is the list of requests. A switch turned on or off is not a line of it.
- Proposed: "Lately | The last requests on this resource".
- Why: the smallest log that carries decisions 20, 31 and 39 is the requests themselves.

**G5. A read's file waits on the server until the asker's agent fetches it.**
- Note: `03-client-execution.md` line 245, open point 4.
- As it is: "A file from a read passes through and is not kept."
- The build: the bytes stay on the server until one hour after the asker's agent is given a download link, and at most 24 hours when it never comes back. The agent gets a link in the reply, not the file inside it.
- Proposed: "A file from a read is kept on the server only until the asker fetches it: one hour after the link, 24 hours at most."
- Why: with no push, the agent gets the result of a request that had to wait the next time it sends it (decision 31), so the file has to wait somewhere. A link keeps a 50 MB package out of the agent's context.

### From the server, step 1

**G-S1. A run's failure detail does not reach the owner.**
- Note: `03-client-execution.md` line 242, open point 1.
- As it is: "Proposed: the asker is told 'The request could not be completed.' The owner sees it in Activity."
- The build: the owner sees the failed request in Activity with what the asker was told. The client's own reason for it (for example "The run took more than 2 minutes.") goes to the server's log only.
- Proposed: keep the note, and add a column for the detail if you want it on the exchange page.
- Why: the stored request has no place for the client's detail (`docs/internals.md`, part 2).

(G-S2, the rule conversation of before, was closed by the server's step 2.)

### From the server, step 2

**G-S3. Two rules on one card that overlap each other get no note between them.**
- Note: `01-policy-addition.md` line 194, "When rules overlap".
- As it is: "Hop shows this before the second rule is saved. The card has two statements: the new rule, and what changes for the older one."
- The build: the card compares each new rule with the rules already saved. The two rules of one card are compared only for their wording. When the allow on write covers only part of a block on read (deny read until 13:00, allow write until 11:00), the card shows both sentences with no note on the part they share, and the line after Accept says each stretch exactly. Two rules of one card that cover the same action at the same time with opposite answers are refused, and the model asks which holds when. The same holds for the card of an Edit: it does not name an older rule that answers again where the edited rule no longer covers.
- Proposed: "... the new rule, and what changes for an older rule already saved."
- Why: the note's words, "not your rule that blocks ...", speak of a rule that is saved.

**G-S4. The live test of the rule conversation is a sample, not a proof.**
- Note: `00-overview.md` line 61, decision 5.
- As it is: "An LLM reads the sentence. There is no hand-written grammar."
- The build: the conversation is tested end to end with the fake model, which proves everything after the model. The real model was run twice on ten conversations, three times each (`go test -tags live`, the server's report of step 2): 8 of 10 passed the first time, and after a change to the prompt all 10 passed. The free-text screen and Edit's "Change this rule:" were never run against the real model.
- Proposed: no change to the note.
- Why: the model's answers vary from run to run, so only the code after it can be proven.

### From the client build (`hop-client/`)

**GC1. The Claude Code run in a box is proven on the real model, for an ask and for a write.** Changes nothing.
- Note: `03-client-execution.md` line 137, "Boxed".
- As it is: "This is the design. It is not tested with Claude Code yet."
- The build: the connector starts `claude -p` in the box, wrapped in `/usr/bin/sandbox-exec`. On 2026-12-16, after Ashish signed Claude Code in again, a real ask and a real write each ran to the end inside the sandbox, through the whole system (the build report of that day, no longer in the repo).
- Proposed: "This is the design. An ask and a write are tested with Claude Code on macOS."

**GC2. A run's process can reach the network on port 443.** Changes the code if you say no.
- Note: `03-client-execution.md` line 127, "Boxed", and line 136.
- As it is: "It has no network." and "the box needs no key and no network."
- The build: the run's tools have no network: no shell, no web tools, no MCP server. But Claude Code runs its tools in the same process that calls the model, so the sandbox lets that process connect out on port 443 (and on the port of `ANTHROPIC_BASE_URL` when set), and it uses the owner's Claude Code sign in.
- Proposed: "It has no network tools. The agent's own process reaches its model."
- Why: "The agent thinks outside the box" needs the model call and the tools in two processes. With Claude Code they are one.

**GC3. The sandbox lets a run read Claude Code's own state, write the login keychain, and reach the system's services.**
- Note: the build plan (`impl/20-v1-build.md`, in git history), "The client", point 4 (the plan, not a note): "so that it can read only the box and what the CLI itself needs, and write only the box."
- The build: the wrap is a second wall, for the day the CLI's own limits fail. A run writes only the box, its own temp folder, and the login keychain, where the CLI renews its sign in. It can write nothing in `~/.claude` or `~/.claude.json`, so it cannot change how the owner's own Claude Code starts, what it remembers or which MCP servers it runs. It starts only the CLI and `/usr/bin/security`: no shell, no `git`, and nothing it wrote. It reads the box, its temp folder, the system, the CLI's own folder, `~/.claude`, `~/.claude.json` and the login keychain. `~/.claude/projects` (the owner's sessions) and `~/.claude/history.jsonl` (typed prompts) stay closed, and since nothing in `~/.claude` can be written, they cannot be renamed open either. Still open to a run that could run a command: reading the rest of `~/.claude`, among it `~/.claude/file-history` (copies of files the owner's own Claude Code edited anywhere on the Mac) and the debug logs, and `~/.claude.json` (the owner's MCP settings, which can carry keys); the login keychain through `/usr/bin/security`; the system's services; and the network on port 443 (GC2). Names and sizes of files can be looked up anywhere (not their contents, not folder listings). The CLI's own limits keep the run's tools inside the box: they held in every probe of the review.
- Proposed: no change to a note. If the CLI starts without them, close `file-history` and the debug logs too.
- Why: the CLI reads its state and its sign in at every start. Which system services it needs with the real model is not known, so they stay open. With an API key and a fake model, a whole ask and a whole write ran under this wrap and left the home folder as it was. A run with the owner's interactive sign in is not tried yet (GC1). If renewing that sign in needs more, `HOP_SANDBOX=off` runs Claude Code with its own limits only, and `log show --last 2m --style compact --predicate 'sender == "Sandbox"'` lists what the wrap refused. Claude Code installed with npm starts `node` from outside its own folder, which the wrap does not allow: it needs `HOP_SANDBOX=off`.

**GC4. A box copy has a size limit no note sets.**
- Note: `03-client-execution.md` line 245, open point 4.
- As it is: it sets "a size limit to be set" for a folder's package, and nothing for the copy an ask or a write works on.
- The build: a copy of at most 500 MB; a bigger resource fails with "The request could not be completed.", and the owner's log says why.
- Proposed: add "A box copy is at most 500 MB."
- Why: each request copies the whole resource, and a run has two minutes.

### From the app (`hop-frontend/`)

**GA1. The first run connects Claude Code only, and the other agents show as coming later.**
- Note: `05-onboarding.md` line 34 and line 35, step 4.
- As it is: "It lists Claude Code, Hermes, Codex and OpenClaw, each with Connect. Version 1 connects Claude Code." and "Under "Other agents": "Not found on this Mac. hop looks again each time you open it.""
- The build: Claude Code has Connect when the client found it on the Mac ("found on this Mac", or "not found on this Mac" with no button). Hermes, Codex and OpenClaw are listed with "coming later" and no Connect. The "Other agents" row is left out, and so is "hop looked on this Mac and found four". When the app runs on its own, with no client, the row says "install hop on this Mac to connect it".
- Proposed: "It lists Claude Code with Connect, and Hermes, Codex and OpenClaw as coming later."
- Why: Version 1 connects Claude Code only, and the client looks only for Claude Code.

**GA2. No invite link on the first run.**
- Note: `05-onboarding.md` line 114, open point 1.
- As it is: "The first-run screen also says "Invite a friend with a link.""
- The build: the card says "Connect a person by their username" and its button "Connect a person" opens People.
- Proposed: A05-1.
- Why: connecting is by username (decision 27), and the proposed answer makes the link a later shortcut for someone with no account.

**GA3. A device's page shows each agent's state only, with no "Connect more agents".**
- Note: `05-onboarding.md` line 75, "What a device's page offers".
- As it is: "Agents on this device | Which agents are connected, and what each serves. Connect, Disconnect, "Connect more agents""
- The build: each agent with "connected" or "not connected". Claude Code has Connect or Disconnect on the device the app runs on, through the client. No "serves Calendar, Reminders" and no "Connect more agents". On another device the page says "Connect or disconnect them on Home server itself."
- Proposed: "Agents on this device | Which agents are connected. Connect and Disconnect, on the device itself."
- Why: the client connects one agent in Version 1, and only on its own device.

**GA4. "Add a device" shows a command, not a link to copy.**
- Note: `05-onboarding.md` line 63, "Adding another device".
- As it is: "1. **Install Hop there.** On the other computer." The canvas has a button "Copy the link" under it.
- The build: step 1 says "On the other computer. Then run:" with `hop init --server <the server's address>` and Copy. Step 2: "Sign in as Maya. The same account. Nothing to copy, no code to type." There is no step 3 (decision 40).
- Proposed: "1. **Install Hop there,** and run `hop init`." until there is an installer.
- Why: Version 1 has no installer and no download page.

**GA5. Activity holds the newest 200 of each side.**
- Note: `hop-design.md` line 100, "9. Lists must scale."
- The build: the room reads the newest 200 of Hop in and the newest 200 of Hop out, and searches those. A person's page and an exchange's page read their own exchanges, older ones too.
- Proposed: no change; paging comes when a log outgrows it.
- Why: 200 is the most one read returns.

### From the server fixes (`build/join`)

**GF1. A rule that starts later does not answer the requests that wait when it starts.** Changes the code.
- Note: `04-grants.md` line 213, open point 3, and line 42.
- As it is: "Proposed: the new rule answers the waiting request at once." and "The owner is asked only when a grant is requested and no rule answers."
- The build: a rule answers the waiting requests when it is accepted, if it covers that moment. A rule accepted to start later ("from 3 PM to 5 PM") does not settle the requests that still wait when it starts: they stay in Requests, and the asker's agent, sending the same request again, is still told "Access request not approved yet." When the owner clicks Allow on one while a deny rule answers, the rule answers it: no grant is made, nothing runs, and the log says "Your rule denied Dev Mehta read on project-atlas". The app shows no message for that case; the line appears in "Answered today". Deny refuses it as the owner's Deny.
- Proposed: say whether a sweep should settle waiting requests when a rule starts.
- Why: the review found that Allow during such a deny ran the request on a grant that ended at once (RSA-3); the fix keeps to what Allow touches.

### From the Google sign in build

**G-S5. An account made with Google cannot connect claude.ai or ChatGPT through hop's own page.**
- Note: none; `docs/contract.md`, the OAuth part.
- As it is: the page that connects claude.ai or ChatGPT (`/oauth/authorize`) takes a username and a password.
- The build: an account made with Google is told there "This account signs in with Google." It can still connect Claude Code with Hop.app.
- Proposed: keep it so, or add "Continue with Google" to that page later.
- Why: this build was for the app and Hop.app.

### From the reviews, not fixed

**GR1. No warning for a folder that looks like it holds secrets.** Changes the code.
- Note: `02-resources.md` line 267, open point 6.
- As it is: "... and Hop warns when a folder looks like it holds secrets."
- The build: no warning anywhere.
- Proposed: A02-6.
- Why: review rev-notes, F10.

**GR2. A copy keeps some files that git ignores.** Changes the code.
- Note: `02-resources.md` line 267, open point 6.
- As it is: "a read, and the box of an ask or a write, leave out what `.gitignore` excludes".
- The build: three forms are read differently from git: `[!x]` ("not x" in git), an escaped trailing space (`trail\ `), and case (git on macOS ignores `Secrets.txt` for a line `secrets.txt`; the client does not). Such files go into every box and every read package.
- Proposed: no change to the note; the client's reader should follow git.
- Why: review rev-client-box, finding 5.

**GR3. The owner cannot keep or drop a new version on the resource's page.** Changes the code.
- Note: `02-resources.md` line 268, open point 7.
- As it is: "The owner sees it on the resource's page and chooses to keep it or drop it."
- The build: the version is its own resource, every action off. Nothing on its page keeps or drops it.
- Proposed: A02-7.
- Why: review rev-notes, F10.

**GR4. A request waiting its turn on a busy device fails as "cannot be reached".** Changes the code.
- Note: `03-client-execution.md` line 244, open point 3.
- As it is: "the rest wait their turn, and nobody is refused for that."
- The build: the janitor fails any allowed request that its device has not taken 10 minutes after it was allowed, as `unreachable`, also on a device that is online and on. The asker is told "The owner's device cannot be reached right now.", which is false then.
- Proposed: no change to the note; the 10 minute rule should apply only when the device has not called in that time.
- Why: review rev-notes, F5.

**GR5. A stranger's username hides a connection that matches by name.** Changes the code.
- Note: `03-client-execution.md` line 249, open point 8.
- As it is: "the agent names a username, and with two matches it is told both."
- The build: an exact username of anyone wins before the connections by name. If someone who is not Dev's connection has the username `iyer`, `hop_offers("Iyer")` and `hop_request("Iyer", ...)` answer "You are not connected to this person." though Dev is connected to Maya Iyer.
- Proposed: no change to the note; take the exact username only when it is the caller or a connection.
- Why: review rev-notes, F7.

**GR6. The asker can tell whether a rule or the owner answered.** Changes the code.
- Note: `04-grants.md` line 144; `02-resources.md` line 157; decision 19 (`00-overview.md` line 87).
- As it is: "The person never learns whether a rule or the owner answered."
- The build: two ways. `GET /api/v1/activity?side=out&basis=rule` gives the asker exactly the requests a rule answered: the filter is applied to the asker's own rows, though the answer hides `basis` (a fault, small to fix). And by timing: a deny rule answers in the same call, while the owner's Deny comes later (in the design).
- Proposed: fix the filter, and change the line to "The person is never told whether a rule or the owner answered."
- Why: reviews rev-notes F4 and rev-server-access ("Notes, not findings").

**GR7. A missing hop folder took every resource away for good.** Fixed on 2026-12-16, after the reviews.
- Note: `02-resources.md` line 265, open point 4.
- As it is: "A resource that goes away: a file taken out of the hop folder, a device removed, an agent disconnected."
- The build: while the hop folder itself is missing, the client sends nothing. Resources, switches and grants stay until it is back.
- Proposed: no change to the note.

**GR8. Connect failed when Claude Code already had an MCP server named hop, and Disconnect removed any.** Fixed on 2026-12-16.
- Note: `05-onboarding.md` line 33 ("One click each. Nothing to copy, nothing to install.") and line 97 ("Disconnects an agent").
- The build: a server named `hop` that the client did not add is the owner's and is left alone. Connect then adds its entry as `hop-2` (up to `hop-5`) and keeps that name. Disconnect removes only that entry, and nothing when no name was kept. Tried once with Ashish's real Claude Code, which has `hop` and `hop-b` for the live site: both were still there afterwards (the build report of that day, no longer in the repo).
- Proposed: no change to the note. One thing to decide later: when the live site moves to Version 1, the old `hop` entry points at the same address, so Connect will add `hop-2` beside it. Replacing an entry that points at the same server would be tidier, and needs your yes because it removes an entry you made.

**GR9. Two devices with the same name cannot be told apart.** Changes the code.
- Note: `03-client-execution.md` line 248, open point 7; `02-resources.md` line 269, open point 8.
- As it is: "A second "macbook" gets a number." and "the second `drafts` shows as "drafts (Home server)"".
- The build: a second `hop init --name MacBook` joins as `hop@maya-macbook-2`, named "MacBook". Devices lists two "MacBook" rows, Resources two "MacBook" groups, and its `client-notes.md` becomes "client-notes.md (MacBook)" next to another `client-notes.md`.
- Proposed: A03-7.
- Why: review rev-app, finding 7.

**GR10. "Answered today" drops answers to requests asked before midnight.** Changes the code.
- Note: `04-grants.md` line 119.
- As it is: "Requests | "From people", "From your agents", and "Answered today""
- The build: the list reads requests asked since midnight, so a request asked last night and allowed this morning leaves its card and shows nowhere in Requests. The list, and Home's "Lately", are ordered by when a request was asked while they show when it was answered.
- Proposed: no change to the note; read by when it was answered.
- Why: review rev-app, finding 2.

**GR11. "Last accessed" shows when the request was asked.** Changes the code.
- Note: `hop-design.md` line 431.
- As it is: "Columns: Resource, Actions enabled, Shared (a people mark with a count), Last accessed."
- The build: the newest request that ran, by when it was asked. A request that waited for the owner shows its asking time: a file read 2 minutes ago showed "Last accessed 13h ago".
- Proposed: no change to the note; use when it ran.
- Why: review rev-app, finding 3.

**GR12. Three places where the app does less than `hop-design.md` 5.7.** Changes the code.
- Note: `hop-design.md` lines 339 and 340.
- As it is: "one link to the thing's page and ends in a small chevron." and "Rows never wrap at desktop widths: columns shrink, long text ends in an ellipsis."
- The build: in Resources a long name runs over the next column with no ellipsis, and only the name is a link (the chevron and the actions do nothing). In People, a tab with nobody in it says "Nobody here by that name." and offers "Look in All" when nothing was searched.
- Proposed: no change to the note.
- Why: review rev-app, findings 4, 5 and 6.

**GR13. A Mac signed in again after its device was removed still counts Claude Code as connected.** Changes the code.
- Note: `05-onboarding.md` line 97.
- As it is: "Disconnects an agent | That agent can no longer send requests through Hop, and the client can no longer invoke it".
- The build: removing a device revokes the key Claude Code had (PF1). After `hop init` on the same Mac, `agents.json` still holds that key's id, so the app says "connected", and the client runs asks and writes, while Claude Code's own key is revoked. Disconnect and Connect once fixes it.
- Proposed: no change to the note; `hop init` should clear the old key's id.
- Why: the server fixes' follow-up.

**GR14. Behaviour the notes do not cover, found by the reviews.** No change asked; listed so nothing is lost.
- A device credential can start a device sign in, approve it itself and add a further device, so a copied `config.json` yields credentials that outlive removing the copied device (rev-server-access 5).
- A revoke that lands in the milliseconds while a request is being decided does not reach it (rev-server-access 6).
- `HOP_FAKE_MODEL` and `DEV_TRUST_HEADER` say little or nothing at start when on (rev-server-access 7).
- `hop init` takes a plain `http://` server address for a remote server, and opens the server's `verify_url` as it is (rev-client-box 4).
- Three texts of the server still carry a long dash: the reserved username error, `that device code has expired ... start again`, and the OAuth consent and error pages.

### From the ping-back build

Line numbers as of 2026-12-20.

**GT1. Agents with no MCP tasks are not told by themselves.**
- Note: `00-overview.md` line 45, decision 31.
- As it is: "If the asker's agent was already told to wait, Hop pushes the result to it, where the agent has a way to be reached (to be tried: channels in Claude Code)."
- The build: only an agent that takes MCP tasks is told by itself. Others (ChatGPT, Cursor, Gemini) still send the same request again, and get an answer within 45 seconds of the call's start.
- Proposed: PT1.
- Why: tasks are the one way an agent can be reached that was tried.

**GT2. A device on Hop 1.0.141 or older gets no stop.** Changes the code if you want it fixed.
- Note: `03-client-execution.md` line 98, and `02-resources.md` line 268, open point 7.
- As it is: "Execute and the news of waiting requests reach the client over its own connection to the server: pushed by the server, or picked up when the client polls."
- The build: such a device names no run in its poll, so it never gets a stop: a run taken back or past its limit goes on to the device's own 2 minutes, and its result is refused. Its write saves the new version before the server takes the result, and its one-time write grant can come back after a run limit, a lost device or a take back although the version was saved, so the write can run again. The server cannot tell an old device's write apart.
- Proposed: no change to the note. A fix (the server remembers which runs a new device named) was not asked for.
- Why: an old device ignores what it does not know, so new servers work with it.

**GT3. A client killed outright leaves its Claude Code running.**
- Note: `03-client-execution.md` line 127.
- As it is: "It is destroyed after the run."
- The build: the next start of the client removes the box it left, but nothing looks for a Claude Code it left running; Claude Code's own limits end it (16 turns, 0.50 dollars). A helper that leaves Claude Code's process group also survives a stop.
- Proposed: PT5.
- Why: finding such a process safely is not built.

**GT4. A take back more than a second after the same request sent again ends the new one.**
- Note: `04-grants.md` line 75.
- As it is: "When the owner allows it, the request runs by itself. The asker does not have to send it again to make it run."
- The build: Claude Code sends the take back 100 to 160 ms before the same request again, and does not wait for its answer. The server waits 1 second before the new request joins an open one, so a take back within that second ends the old one and the new one is a new request. A take back that reaches the server later ends the new one too; the agent is told "Taken back by the asker." and can send again.
- Proposed: no change to the note.
- Why: the take back names only the task, so the server cannot tell which send it meant.

**GT5. The newer path was not tried with the real Claude Code against hop itself.**
- Note: `00-overview.md` line 45, decision 31.
- As it is: "(to be tried: channels in Claude Code)"
- The build: the trials ran Claude Code against stand-in servers that answered as hop now does. Also not tried: what Claude Code shows the model for a task result with `structuredContent`, Claude Code's desktop app and VS Code (`TODO.md`, Not tried yet).
- Proposed: none until it is tried.
- Why: hop's own `/mcp` speaks the newer protocol only from this build.

**GT6. No room in the run limit for a large file to be sent back.**
- Note: `03-client-execution.md` line 243, open point 2.
- As it is: "Proposed: two minutes for a run, and no network in a box."
- The build: the server ends a run 150 seconds after the device took it. A read whose file is still being sent near that limit is lost, as before; the numbers were kept as they are.
- Proposed: none; a longer server limit or a shorter device limit is yours to choose (`TODO.md`, Needs Ashish).
- Why: the cases you approved ask for such room (part 5), and the numbers were kept as they are (AT2).

## 3. Proposed changes to a line of a note

### From the contract (`docs/internals.md`)

**P1. A sentence for a run that outlasts the agent's call.**
- Note: `04-grants.md` line 133, "What the person asking sees". The table has no row for this.
- Proposed row: "The request was allowed and is still running | 'The request is still running. Send the same request again to get the result.'"
- Why: a run may take two minutes, and an agent with no MCP tasks gets its answer within 45 seconds of its call. It picks the result up by sending the same request again, and nothing runs twice. An agent with MCP tasks is told by itself (AT1).

**P2. The result sentences of a write and a read.**
- Note: `04-grants.md` line 137.
- As it is: "Allowed | The result".
- Proposed: "Allowed | The result. For a write: 'A new version was saved as client-notes.v2.md.' For a read: 'Here is project-atlas.zip. Download it within 1 hour: <link>'"
- Why: `02-resources.md` open point 7 says the asker is told a new version was saved, and G5 needs a link. Also kept from the old server, and not in any note: "You have sent too many requests in the last 24 hours. Try again later." (300 a day for each asker, to protect the model's bill).

**P3. The screen's sentence for a write.**
- Note: `04-grants.md` line 214, open point 4.
- As it is: "'The question was refused.' when the screen refuses."
- Proposed: "'The question was refused.' when the screen refuses a question, and 'The instruction was refused.' when it refuses the instruction of a write."
- Why: the screen also checks a write's instruction (decision 1), and "question" is the wrong word there. The build says "The question was refused." for both until you say yes. Changes the code if yes.

**P4. The budget comes before the owner is asked.**
- Note: `06-flow-diagram.md` line 60, and `04-grants.md` line 110.
- As it is: "With a grant on ask, a question past the person's weekly budget is refused." and "A question past the budget is refused until the week turns."
- Proposed: "A question past the person's weekly budget is refused, with or without a grant, and the owner is not asked."
- Why: the build checks the budget right after the screen, so the owner is never asked about a question that could not run.

**P5. The after-Accept line repeats the name.**
- Note: `01-policy-addition.md` line 202, "After Accept".
- As it is: "Until 11:00 hop will approve Ashish's calendar read requests for you and refuse his write requests. From 11:00 to 13:00 hop will refuse his read and write requests."
- Proposed: "Until 11:00 hop will approve Ashish's read requests on calendar for you and refuse Ashish's write requests. From 11:00 to 13:00 hop will refuse Ashish's read and write requests."
- Why: code cannot know a person's pronoun, and it keeps one word order, the one of "hop will approve Dev's read requests on project-atlas for you."

**P6. A deny that names no action, as one rule.**
- Note: `01-policy-addition.md` line 151, "When something is left out: least access".
- As it is: "The action | Hop blocks every action of the resource".
- Proposed, added under the card's wording: "A deny with no action is one rule about every action: 'Sana Kapoor (sana) cannot read, ask about or write to your project-atlas, with no end.' For a custom resource it lists the actions: 'cannot read event titles or find a free slot on your Calendar'."
- Why: one row per accepted sentence keeps decision 17 simple. The row also blocks an action an agent adds later.

**P7. The card's notes about grants and older rules.**
- Note: `01-policy-addition.md` line 194 ("When rules overlap") and line 82 ("Intents come first") have the facts but not all the words.
- Proposed wording: "This rule ends Ashish's grant to ask about client-notes.md now. It had 6 days left." / "This rule cuts Dev's grant to read project-atlas to end at 1 PM." / "This older rule answers again: <the older rule's sentence>".
- Why: the combiner writes them, so they are fixed words like the card's sentence.

**P8. A request with no period is once.**
- Note: `04-grants.md` line 34, "What a request is".
- As it is: "The period the asker wants | Once, a time span such as 1 hour, or no end."
- Proposed: "... or no end. Once when the agent names none."
- Why: least access, as `hop-design.md` open question Q10 suggests. Changes the code if no.

**P9. A request for something not offered.**
- Note: `04-grants.md` line 53, "How each request is decided".
- As it is: "The action must be switched on. A request for an action that is off is refused, and the owner is not asked."
- Proposed: "A request for an action that is off, or for a resource or action the owner does not have, is refused with 'Denied by the owner.', and the owner is not asked."
- Why: the asker sees only what is on (decision 30), so a name it was never offered looks the same as an action that is off. The asker's own Activity shows the name as the asker sent it, so it tells nothing more either (fix of RSA-4).

### From the server, step 1

**P-S1. Allow on a question past the budget.**
- Note: `04-grants.md` line 110, "Grants on ask".
- As it is: "Each person has a weekly budget of questions. A question past the budget is refused until the week turns."
- Proposed: "... A question past the budget is refused until the week turns, also when the owner clicks Allow on it: the grant is made, and the question is refused."
- Why: a question can wait while the person's other questions go through on a grant and spend the budget. When the owner then clicks Allow, the build makes the grant the owner gave, and refuses only that question with "No questions left this week."

**P-S2. A once grant whose run never started is not used up.**
- Note: `04-grants.md` line 89, "How long a grant lasts".
- As it is: "Once is also a grant. It is made, it lets one run through, and it is used up."
- Proposed, added: "When the device cannot be reached, or is halted, and nothing ran, the once grant is not used up, and the next request goes through on it."
- Why: decision 38 keeps a grant when the device cannot be reached. A once grant used up by a run that never happened would leave the person with nothing. A deny rule ends such a grant all the same (PF2).

### From the server, step 2

**P-S3. A remove card says "requests will come to you again" only when no older rule answers.**
- Note: `01-policy-addition.md` lines 84 to 86, "Intents come first".
- As it is: "If the rule made a grant that is still live: 'Sara's grant on calendar ends with it.' Otherwise: 'Sara's requests will come to you again.' If an older rule still covers that time, the card names it, because it answers again from now on."
- Proposed: "If the rule made a grant that is still live: 'Sara's grant on calendar ends with it.' Otherwise, when no older rule covers that time: 'Sara's requests will come to you again.' If an older rule still covers that time, the card names it: 'This older rule answers again: <its sentence>', because it answers from now on."
- Why: when an older rule covers that time, Sara's requests do not come to the owner: the older rule answers them.

**P-S4. The line after a revoke, when no rule answers any more.**
- Note: `01-policy-addition.md` line 202, "After Accept".
- As it is: "Hop says the same after a rule is revoked, because an older rule may answer again."
- Proposed, added: "When no rule answers any more, the line is 'Dev's requests will come to you again.' (04, 'Revoking'). When the rule's grant was live, the line starts with 'Aditya's grant on Calendar ended with it.'"
- Why: the line after Accept has nothing to say when no rule covers any time from now on. 04 already has both sentences.

**P-S5. "See" is read.**
- Note: `01-policy-addition.md` line 151, "When something is left out: least access".
- As it is: "The action | Hop blocks every action of the resource | ..."
- Proposed, added under the table: "Words that name an action count as naming it: to see, look at, open or download is read; to ask questions about it is ask; to edit, change or add to is write. 'Don't let Sara see my calendar' is a deny on read, which blocks write too and not ask. 'Block Dev from project-atlas' names no action, so it blocks every action."
- Why: the note's own example card for "Don't let Sara see my calendar" says "cannot read or write", so "see" is read; the model needs the line to tell a sentence that names an action from one that names none.

### From the client build (`hop-client/`)

**PC1. A write that changes nothing saves no version.**
- Note: `02-resources.md` line 54, "Actions", the write row.
- As it is: "An instruction | A new version is saved. The owner's version is never touched".
- Proposed, added under the table: "If the run changes nothing, no version is saved, and the asker is told 'The request could not be completed.'"
- Why: an unchanged copy saved as a new resource clutters the hop folder, and telling the asker a version was saved would be false.

**PC2. What in the hop folder is never a resource.**
- Note: `02-resources.md` line 164, "Files and folders: the hop folder".
- As it is: "Anything put into it becomes a resource with three actions: read, write and ask."
- Proposed: "Anything put into it becomes a resource with three actions: read, write and ask. Hidden items (a name that starts with a dot) and links do not."
- Why: a link can point anywhere on the Mac, and hidden items are files like `.DS_Store`. The same holds inside a folder: a copy or a package leaves links out, beside `.git`, `.env` files and what `.gitignore` excludes.

### From the app (`hop-frontend/`)

**PA1. The first run's words for connecting an agent.**
- Note: `05-onboarding.md` line 33, step 4.
- As it is: "Connect your agent. One connection does both jobs: sending your asks, and answering your friends'. hop looked on this Mac and found four. One click each. Nothing to copy, nothing to install."
- Proposed: "Connect your agent. One connection does both jobs: sending your requests, and answering your connections'. One click. Nothing to copy, nothing to install."
- Why: the words of open point 2, and Version 1 finds and connects one agent (GA1). The app already says it this way. On a Mac whose Claude Code already has a server named hop, the one click fails today (GR8).

**PA2. A wish to connect, and your own wishes that wait.**
- Note: `05-onboarding.md` line 117, open point 4.
- As it is: "Proposed: an ask to connect shows at the top of the People room and in the notification, with Accept and Decline."
- Proposed: "A wish to connect shows at the top of the People room, under "Wants to connect", as "Zara Ali wants to connect with you", with Accept and Decline. The wishes you sent that wait show under the list, under "Waiting for them to accept", with Withdraw."
- Why: it is what the app does. "Ask" stays the name of an action, and Withdraw keeps "Cancel" out (`hop-design.md` 3.2).

**PA3. Removing a connection or a device asks once.**
- Note: `05-onboarding.md` line 99, "Leaving", and the Devices canvas: Remove is one click.
- Proposed, added to "Leaving": "Removing a connection or a device asks once, in place: "Remove Dev Mehta? It ends what each of you holds of the other, and each one's rules about the other." Removing the device the app runs on also says: "This is the device you are on: hop stops working here until you sign in on it again.""
- Why: nothing can be undone in Version 1, and these two end the most at once. Since PF1 the last sentence is true for the device's agent too.

**PA4. Words for what the notes leave unworded in Activity and a person's Hops.**
- Note: `04-grants.md` line 130, "What the owner sees".
- As it is: "A request that did not go through shows in Activity with what the asker was told, and "Nothing ran and nothing went back.""
- Proposed: an allowed request on its way: "Running on MacBook."; a request that lapsed: "Nobody answered it within 24 hours."; a read: "Handed over project-atlas.zip."; a write: "A new version was saved as client-notes.v2.md."; a request with no question: "Get ride status. No question with it."; an exchange's page is headed "Ashish Gupta's question." for an ask, "...'s instruction." for a write, "...'s request." otherwise; a line in a person's Hops ends in "answered", "waiting on you", "waiting on Ashish", "running" or "did not go through".
- Why: these are the app's own words today, and they belong with the others.

**PA5. The remove card's heading.**
- Note: `01-policy-addition.md` line 82, "Intents come first".
- As it is: "The card shows each rule in its fixed wording, with Revoke and Edit."
- Proposed: "The card is headed "This is what will be revoked" and shows each rule in its fixed wording, with Revoke and Edit."
- Why: the add card has its heading, "This is what will be saved".

**PA6. Starting over in the rule conversation.**
- Note: `01-policy-addition.md` line 98, "The flow", step 5.
- As it is: "A button to start a new conversation appears."
- Proposed, added after step 5: "After Hop gives up the button reads "Start a new rule". While a conversation is open, "Start over" beside Send closes it."
- Why: without it, a conversation the owner left sits there for a day.

**PA7. "Set a rule" on a person's page and on an exchange.**
- Note: `01-policy-addition.md` line 102.
- As it is: "A rule can also start from a request. "Set a rule" on a request card opens the rule screen and puts a short sentence about that request into the chat box."
- Proposed, added: ""Set a rule" on a person's page puts "Let Ashish Gupta " into the chat box. On an exchange in Activity it puts the sentence of that request, as from its card."
- Why: `hop-design.md` 7 has "Set a rule" in both places, and the notes word only the card's.

**PA8. What you hold of a person shows your requests that wait on them.**
- Note: `04-grants.md` line 122, "What the owner sees".
- As it is: "A person's page | ... "What you hold of Ashish" ...". The canvas has "waiting for his approval" in that list.
- Proposed: ""What you hold of Ashish" also lists your agents' requests that wait on him, each "waiting on Ashish"."
- Why: Hop does not know a person's pronoun, and "approve" is for an agent's own request (`hop-design.md` 3.2).

**PA9. Lines of `hop-design.md` the notes overrule, to fold in when you next edit it.**
- Note: `hop-design.md` line 168 (3.2 "Revoke, then "Revoked" with "Undo""), line 335 (5.6 "After Revoke the line dims and reads "Revoked" with "Undo"."), line 499 (6.5 "...with a green strip saying what hop will now do, and Undo."), lines 614 and 616 (8 "Revoke is reversible for a moment." and "...and offers "Undo"."). The build has no Undo. Proposed: drop the Undo from each.
- Note: `hop-design.md` line 544 (6.7 "Add a device: three steps (install hop there, sign in with the same account, say yes here).") and line 545 ("A device asking to join is a request: an amber row on top of the list with Allow and Deny, and a row in the menu bar notification."). Decision 40 overrules both. Proposed: "Add a device: two steps (install hop there, sign in with the same account). Signing in sets it up."
- Note: `hop-design.md` line 484 (6.4 "Under a rule the unlimited case reads "forever"."). The build shows "forever" under a rule and keeps "with no end" inside the fixed sentence. No change proposed, only noted.

**PA10. Edit on a saved rule replaces it, and the card says so first.**
- Note: `04-grants.md` line 215, open point 5, as proposed: "Edit saves a new rule and revokes the old one in one step." `01-policy-addition.md` has no words for it.
- The build: Edit beside a rule on a person's page puts "Change this rule: <its sentence>" into the chat box, and the app sends that rule's id with the message. The conversation runs as always, and an answer may change any part of the rule (decision 26). The card that follows says first "This replaces your rule: <the old rule's sentence>", then "Dev's grant on project-atlas ends with it." when that rule made a live grant. On Accept the new rule is saved and the old one is revoked, with the grants it made, in the same step. A remove card, Start over, or a rule that stopped answering meanwhile replaces nothing. Never tried against the real model (G-S4).
- Proposed, added to `01-policy-addition.md` after "The card's wording" (line 104): "Edit beside a saved rule starts a conversation about changing it. The card then says first "This replaces your rule: <its sentence>", and "Dev's grant on project-atlas ends with it." when the rule made a live grant. On Accept the new rule is saved and the old one is revoked in one step (decision 17). Its grants end with it, as on any revoke (decision 14)."
- Why: the review found that Edit only added a rule beside the old one, which went on answering after the edited rule ended, and nothing on the card said so (finding F2).

**PA11. The sign in card with Google.**
- Note: `hop-design.md` line 568, 6.8 Onboarding.
- As it is: "1. "Welcome to hop.": sign in, or make an account. "Another server" is a quiet link."
- Proposed: "1. "Welcome to hop.": "Continue with Google" when the server has it, then "or", then sign in or make an account. "Another server" is a quiet link. In Hop.app, Google finishes in the browser, and the card reads "Finish in your browser.", with the code to approve, until the browser approves this Mac. A first Google sign in picks a username ("Pick your username."). Google with the email of an account made with a password asks for that password once ("You have an account.")."
- Why: the design has no Google button. The build puts it where the old one was, as a second button above the form.

### From the join (`build/join`)

**PJ1. A rule about a resource that went away shows as ended.**
- Note: `02-resources.md` line 265, open point 4, as proposed: "the rules about it stay as history and answer nothing."
- Proposed, added: "In the Rules room such a rule moves to Ended and reads 'its resource is gone'. It no longer shows under Active, under Ends soon, or on the person's page."
- Why: the join found the app listing a rule about a removed file as active, with time left, though it can never answer again.

### From the server fixes (`build/join`)

**PF1. Removing a device stops the agents connected on it.**
- Note: `05-onboarding.md` line 99, "Leaving".
- As it is: "Removes a device | Its resources leave the list. Nothing on the device is deleted"
- Proposed: "Removes a device | Its resources leave the list, and the agents connected on it can no longer send requests through Hop. Nothing on the device is deleted"
- Why: the client connects Claude Code with an API key that the device's own credential makes. That key kept working after the device was removed (review findings RSA-1 and F1). The build now revokes such a key with its device.

**PF2. A request that waits for its device is stopped with its grant.**
- Note: `04-grants.md` line 153, "Rules and grants that already exist".
- As it is: "A rule change does not stop a request that is already running. It finishes."
- Proposed: "A rule change does not stop a request that is already running on its device. It finishes. A request that was allowed but that its device has not taken yet is refused when its grant is revoked or a deny rule ends it, a once grant too."
- Why: a once grant counts as used as soon as its request is allowed, so a deny rule skipped it: the run still ran after Accept, and when it failed as unreachable the grant came back live inside the deny (review finding RSA-2). The deny card still says nothing about such a run.

### From the reviews

**PR1. A second resource of the same name shows its device to connections.** Changes the code if you pick the second way.
- Note: `02-resources.md` line 269, open point 8, against decision 30 (`00-overview.md` line 44) and `02-resources.md` line 154.
- As it is: "the second `drafts` shows as "drafts (Home server)"" and "It never learns which device or which agent holds a resource." and "Which device holds the resource ... [is never seen]".
- The build: a connection is offered `design-drafts (Home server)`.
- Proposed: either add to decision 30 "except that a second resource of the same name carries its device's name", or number the second name with no device ("design-drafts 2").
- Why: review rev-notes, F6. The two notes disagree.

**PR2. The default hop folder may already exist.** The code already does this.
- Note: `02-resources.md` line 270, open point 9.
- As it is: "I read it as a folder named hop on the desktop, made at init. Proposed: yes."
- Proposed: "A folder named hop-shared on the desktop, made at init. If one is already there and holds things, `hop init` asks for another place."
- Why: on Ashish's Mac `~/Desktop/hop` holds 13 code projects, this repo among them. Without the question, `hop run` would register each one as a resource, so their names and sizes would go to the server (review rev-client-box, finding 6). `hop init` now stops there, and takes the folder only with `--use-folder`.

**PR3. Revoke everything and an allow rule that already ran out.** Changes the code if yes.
- Note: `04-grants.md` line 166, and decision 25.
- As it is: "Every grant they hold is revoked, and every allow rule about them."
- The build: it also marks allow rules that already ran out as revoked, so the Ended list then says "revoked on" for a rule that had run out, and the count includes it.
- Proposed: "... and every allow rule about them that still answers."
- Why: noted by the join; a rule that ran out answers nothing to revoke.

### From the ping-back build

Line numbers as of 2026-12-20. Each is from this build.

**PT1. Decision 31: the result by itself, through MCP tasks.**
- Note: `00-overview.md` line 45, decision 31.
- As it is: "31. The server keeps every request. With no grant it runs nowhere. Once a grant covers it, the server sends it to the device that holds the resource, that device runs it, and the result goes back to the asker. If the asker's agent was already told to wait, Hop pushes the result to it, where the agent has a way to be reached (to be tried: channels in Claude Code). Where the agent has no such way, it gets the result the next time it sends the request."
- Proposed: "31. The server keeps every request. With no grant it runs nowhere. Once a grant covers it, the server sends it to the device that holds the resource, that device runs it, and the result goes back to the asker. If the asker's agent was already told to wait, Hop hands it the result by itself where the agent takes MCP tasks, as Claude Code does. Where it does not, it gets the result the next time it sends the request."
- Why: AT1.

**PT2. Decision 38: a run ends when its device is lost.**
- Note: `00-overview.md` line 110, decision 38.
- As it is: "38. A resource lives on one device, and its requests run there. Any device of the owner can answer a request. When the device that holds the resource cannot be reached, nothing runs, and the asker is told so. The asker's agent sends the request again later."
- Proposed: "38. A resource lives on one device, and its requests run there. Any device of the owner can answer a request. When the device that holds the resource cannot be reached, nothing runs, and the asker is told so. A run it took ends when the server has not heard from it for 60 seconds. The asker's agent sends the request again later."
- Why: a device that went away in the middle of a run would otherwise hold the request until the run limit, and the asker would be told it ran out of time.

**PT3. The server's word to stop comes back in the poll.**
- Note: `03-client-execution.md` line 98.
- As it is: "- Execute and the news of waiting requests reach the client over its own connection to the server: pushed by the server, or picked up when the client polls."
- Proposed: "- Execute and the news of waiting requests reach the client over its own connection to the server: pushed by the server, or picked up when the client polls. The server's word to stop a run it no longer wants comes back the same way, in the answer to the client's poll."
- Why: the device names the runs it holds in its poll, and the server answers which to stop.

**PT4. The result by itself, and the asker can take a request back.**
- Note: `03-client-execution.md` line 109.
- As it is: "When a request had to wait for the owner and is then allowed, the result is pushed to the asker's agent, where the agent has a way to be reached. To be tried: channels in Claude Code. Where it has none, the agent gets the result with its next request (`00-overview.md`, decision 31)."
- Proposed: "When a request had to wait for the owner and is then allowed, Hop hands the result to the asker's agent by itself where the agent takes MCP tasks, as Claude Code does. Where it does not, the agent gets the result with its next request (`00-overview.md`, decision 31). The asker's agent can take a request back. Then it ends, and nothing more is sent."
- Why: AT1, and the take back of MCP tasks.

**PT5. When a box is destroyed.**
- Note: `03-client-execution.md` line 127.
- As it is: "For each ask or write the client makes a fresh box: a throwaway sandbox that holds a copy of the resource and nothing else. It has no network. It is destroyed after the run. Each request gets its own box, so many can run at the same time."
- Proposed: "For each ask or write the client makes a fresh box: a throwaway sandbox that holds a copy of the resource and nothing else. It has no network. It is destroyed after the run, when the server says stop, or at the next start if the client died. Each request gets its own box, so many can run at the same time."
- Why: a stop deletes the box at once, and the client removes what it left behind when it starts (GT3).

**PT6. Open point 1: a run that ran out of time has its own sentence.**
- Note: `03-client-execution.md` line 242, open point 1.
- As it is: "1. **A run fails or runs out of time.** Proposed: the asker is told "The request could not be completed." The owner sees it in Activity."
- Proposed: "1. **A run fails or runs out of time.** Proposed: the asker is told "The request could not be completed." for a run that failed; a run that ran out of time: "The request ran out of time on the owner's device. Nothing was sent." The owner sees it in Activity."
- Why: the asker can tell a run that failed from one that ran out of time, and knows nothing was sent (A03-1).

**PT7. Open point 2: the run limit is the server's.**
- Note: `03-client-execution.md` line 243, open point 2.
- As it is: "2. **Limits for each run.** Proposed: two minutes for a run, and no network in a box. A network switch for one resource, for things like running a project's tests, can come later."
- Proposed: "2. **Limits for each run.** The server's limit is 150 seconds from when the device took the run; the device stops it at two minutes as a backstop. No network in a box. A network switch for one resource, for things like running a project's tests, can come later."
- Why: AT2. The server ends the request and tells the device to stop; the device's own limit is only for when the server cannot be heard.

**PT8. While it waits, and the result by itself.**
- Note: `04-grants.md` lines 74 to 77.
- As it is: "- While it waits, the asker's agent is told "Access request not approved yet." It does not hang. The server keeps the request, and nothing runs." "- When the owner allows it, the request runs by itself. The asker does not have to send it again to make it run." "- **The result is pushed to the asker's agent,** where the agent has a way to be reached. To be tried: channels in Claude Code." "- Where the agent has no such way, it gets the result of that run the next time it sends the request (open point 1)."
- Proposed: lines 74 and 75 stay; lines 76 and 77 become: "- An agent that takes MCP tasks gets a task, and is told the result by itself. The task's status line ("Access request not approved yet." while the owner has not answered) shows in Claude Code's /tasks, and the agent reads it out when the person asks how the request is going. Other agents get the result the next time they send the request."
- Why: AT1.

**PT9. Four more rows of what the person asking sees.**
- Note: `04-grants.md` lines 135 to 142, "What the person asking sees".
- As it is: the table "| Situation | Their agent is told |", with the rows "| Allowed | The result |", "| Waiting for the owner | "Access request not approved yet." |", "| A deny rule answered | "Denied by the owner." No rule text |", "| The owner clicked Deny | "Denied by the owner." |", "| They are not the owner's connection | "You are not connected to this person." |" and "| The device that holds the resource cannot be reached | That the owner's device cannot be reached. The agent sends the request again later |".
- Proposed, rows added: "| They took it back | "Taken back by the asker." |", "| It ran out of time | "The request ran out of time on the owner's device. Nothing was sent." |", "| The owner did not answer in 24 hours | "The owner did not answer in time. Nothing was shared." |", "| The result waited 24 hours | "The result was not picked up within 24 hours." |".
- Why: AT2 and AT5. An agent that follows a task is told every ending by itself, so each needs its sentence. "The result was not picked up within 24 hours." is the build's own draft.

**PT10. Example Ex16 with tasks.**
- Note: `04-grants.md` line 197, example Ex16.
- As it is: "| The Home server is switched off. Dev holds no grant | Dev requests read on project-atlas, and Maya clicks Allow on her MacBook | The grant is made. Nothing runs. Dev's agent is told the device cannot be reached, and sends the request again later |"
- Proposed: "| The Home server is switched off. Dev holds no grant | Dev requests read on project-atlas, and Maya clicks Allow on her MacBook | The grant is made. Nothing runs. Dev's agent is told the device cannot be reached, by itself where it takes tasks; it sends the request again later |"
- Why: AT1. An agent that follows the task is told by itself, with no request sent again.

**PT11. Open point 1 of `04-grants.md` is answered.**
- Note: `04-grants.md` line 211, open point 1.
- As it is: "1. **No push, so the agent gets the result with its next request.** You said the push is the aim, and this is the fallback. Proposed: the result of the request that already ran is handed over, and the action is not run a second time."
- Proposed: "1. **Answered: MCP tasks where the agent takes them; otherwise the next request.** The result of the request that already ran is handed over, and the action is not run a second time."
- Why: AT1. A04-1 settled the fallback; this build adds the push where the agent takes tasks.

**PT12. The flow diagram's line about the result.**
- Note: `06-flow-diagram.md` line 59.
- As it is: "- While the owner is asked, the request waits, and the asker's agent is told "Access request not approved yet." After Yes the request runs by itself. The result is pushed to the asker's agent where it can be reached, or it comes with the agent's next request (`00-overview.md`, decision 31)."
- Proposed: "- While the owner is asked, the request waits, and the asker's agent is told "Access request not approved yet." After Yes the request runs by itself. Hop hands the result to the asker's agent by itself where the agent takes MCP tasks, as Claude Code does; where it does not, it comes with the agent's next request (`00-overview.md`, decision 31)."
- Why: as PT1.
