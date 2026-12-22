# What is open

The one list of what is left. Last change: 2026-12-22, after the update button build. Points about the live server's safety are in `private/live-server.md`, not in git.

## Needs Ashish

| # | What | Why |
|---|---|---|
| 1 | Answer `design/proposed-note-edits.md`: 168 entries, 1 seen so far (the custom resources build added ACR1 to ACR16, GCR1 to GCR7 and PCR1 to PCR12; the update button build added AU1) | What the build assumed where a note was silent. Some answers change the code |
| 2 | Try Hop.app by hand: the menu bar item, macOS asking for the Desktop, Open at Login | It was only run through its own code so far |
| 3 | Signing with your Apple Developer ID: create the "Developer ID Application" certificate and an App Store Connect API key, and set the five secrets in the repository's environment `release` (`hop-mac/README.md`, "Signing") | The membership is paid since 2026-12-22 and the release workflow signs and notarizes once the secrets are there. Until then a download still needs "Open Anyway", and a tag fails instead of releasing unsigned. After the first signed release: change the install words in `README.md`, on the site's front page and in the app's docs |
| 4 | Google sign in: try it with your own account on the live site | It is on since 2026-12-19. Linking your account asks for its hop password once, so nobody else can do this try |
| 5 | Read the privacy page, `https://hop.ashpect.me/privacy.html` (`hop-frontend/public/privacy.html`): it speaks in your name | Google sign in is open to everyone since 2026-12-19: the Google app is "In production", and Google's page links this one. Yours to confirm: an account is deleted by you, by hand, on request through a GitHub issue (issues are public, the page offers no private contact); no ads and nothing sold; the page says nothing about backups or where the server stands |
| 6 | Take any `CLERK_*` line out of `hop-backend/.env`, and `VITE_CLERK_PUBLISHABLE_KEY` out of `hop-frontend/.env`, by hand, if they hold one | Nothing reads them any more. They are not in git, and nobody else opens them |
| 7 | Optional: "Verify branding" on the Branding page of the Google client | Until then Google's page says "continue to ashpect.me", not "hop". Google asks for proof that the domain is yours (a DNS record, through Google Search Console). The home page it also asks for, one that says what hop is without a sign in and links the privacy page, is there since 2026-12-20: the landing page. Sign in works without this |
| 8 | A run that already started when you Revoke, write a deny rule, switch the action off or remove the connection: keep it (it finishes and its result is told, as built) or stop it and send nothing | Built: such a run finishes. Only the asker's take back, the run limit and a lost device stop a run the device took |
| 9 | The new sentences: `Taken back by the asker.`, `The request ran out of time on the owner's device. Nothing was sent.`, `The result was not picked up within 24 hours.` (the fetch limit's, written by the build), `The owner did not answer in time. Nothing was shared.`, the task's lines `Allowed. Waiting for its turn on the owner's device.` and `Allowed. Running on the owner's device.`, and `The request was taken back.` when you answer a request taken back; and `Taken back by the asker.` under an answer in your Activity | Drafts of the cases page and of the build (AT5, PT9) |
| 10 | Confirm: a one-time run comes back after the asker's take back and after the device's own failure; a write whose version was saved counts as used; a one-time write that keeps running out of time comes back each time, so it can run without end (keep that, or count a write's run once the device took it, as for an ask's question). An ask the device refused keeps its question, since the question counts once the device took the run | As built (AT3, AT4) |
| 11 | Whether the asker may name a shorter wait than 24 hours | Not built (AT2) |
| 12 | Room for a large file to be sent back: a longer run limit on the server, or a shorter backstop on the device | Not built: a read whose file is still being sent near the 150 second limit is lost (GT6) |
| 13 | The foot "Nothing ran and nothing went back." (`04-grants.md` line 130) also shows for an ending after the device had started the run (the run limit, a lost device, a take back while it ran), where something did run: change the note's line (for example, add: or "Nothing went back." when the device had started it), or keep it | Built as the note says |
| 14 | Your own Activity, as the asker, shows an answer only once your agent was handed it: until then a request that ran shows no answer. Keep that, or show the answer at once and count the one-time run as used whenever it ran | Found by the review: an answer shown before the fetch let the asker read it, take the request back, get the one-time run back and ask again with no card, any number of times. It also showed an answer to someone you had disconnected. Changed so that a run comes back only when nothing reached the asker (AT3) |
| 15 | An action that changes something (such as booking) can be granted for any period, forever included, and an allow rule can answer for it: every request then makes the call once. Keep that, or allow such an action only once at a time | As built: hop's check lets only the exact approved call through, once per request (GCR7) |
| 16 | Try a custom resource with your own Claude Code and a real connector: say "Set up a custom resource in hop: my calendar's free times", approve it, switch it on, and have a connection request it | Tried by hand on 2026-12-20 with the real Claude Code and real connectors, on a scratch client and server: the tool was called, the connectors were listed, the calendar action was dry-run (the call was tried and stopped), the proposal showed in Requests, Approve registered it with its action off. NOT tried: a real request that runs through a real connector (one real call), and all of it in the installed Hop app. The dry run of a real connector takes about 11 seconds an action |
| 17 | Try Update Hop for real: install Hop 1.0.221, the first release with the button, from that release's own disk image (`https://github.com/ashpect/hop/releases/download/v1.0.221/Hop.dmg`; the install line always gives the newest), open it, wait half a minute, and click Update Hop at the lower right | It can only be tried with two releases: the Hop that shows the button must be older than the newest. Not tried yet: the helper going on after Hop quits in the real app, macOS asking whether Hop may change apps (App Management) for a Hop signed ad hoc, and for a signed one once Hop has quit, the swap, the new Hop opening, and what the owner sees when the installer refuses after the quit (the alert). What happened is in `~/Library/Logs/Hop/hop.log`, the lines that start with `hop update`; look also for `macOS did not let` there and for a notification that Hop was prevented from modifying apps |

## Known small problems in the code

Found by the reviews of the build, all rated low; 25 to 35 are what the ping-back build (MCP tasks, the server's time limits, the take back) knowingly leaves, 36 to 39 what its review found and left, and 42 to 47 what the custom resources build left. The ids are entries of `design/proposed-note-edits.md`.

1. A device's own credential can sign in and add another device (GR14).
2. A revoke in the same instant as a request is decided can miss it (GR14).
3. The server says too little at start when the fake model or `DEV_TRUST_HEADER` is on (GR14).
4. Three forms of `.gitignore` lines are read differently from git, so a run's copy can hold files git would ignore (GR2).
5. The asker can filter its Activity by who answered (GR6).
6. A request that waits 10 minutes for its turn on a busy device fails as "cannot be reached" (GR4).
7. A second resource of the same name shows its device to connections (PR1).
8. A stranger's username hides a connection with that name (GR5).
9. "Answered today" drops answers to requests sent before midnight (GR10).
10. "Last accessed" shows when the request was sent, not when it ran (GR11).
11. Long names run over the next column, only a resource's name is a link, and an empty People tab talks of a search (GR12).
12. Two devices with the same name look the same (GR9).
13. A rule that starts later does not answer requests that already wait (GF1). Allow that a deny rule answers shows no message (GF1).
14. After a removed device signs in again, the client still counts Claude Code as connected (GR13).
15. The deny card does not mention a once run that waits (PF2).
16. After Change server, the old server still lists the device's resources until the device is removed there.
17. Change server to the same server under a new address adds the Mac a second time.
18. Moving Hop.app while it runs breaks its pages until it is quit and opened again.
19. The hop folder moves only on the same disk: Change in Settings refuses another one.
20. A server from before 2026-12-17 has no sign out for a device: Hop.app says so there, and the Mac stays signed in until that server is updated. The live site is updated.
21. One Mac remembers one account. When B signs in after A signed out, A gets a new device the next time A signs in on that Mac, and A's old one stays listed until it is removed.
22. An account made with Google cannot connect claude.ai or ChatGPT through hop's own page, which takes a password (G-S5). It can connect Claude Code with Hop.app.
23. When someone else's password account already has your email, Google asks for that account's password, and you cannot make a Google account with that email. You can still make a password account with another email.
24. Google sign in needs the app on the server's own address: not with `npm run dev`, and not on `deploy/dev` on a Wi-Fi address (Google takes only https, or http on `127.0.0.1` or `localhost`). Nothing checks `PUBLIC_BASE_URL` at start.
25. A helper that leaves Claude Code's process group survives the server's stop.
26. A client killed outright leaves its Claude Code running until Claude Code's own limits end it (16 turns, 0.50 dollars) (GT3).
27. Agents with no MCP tasks are not told by themselves: they send the same request again (GT1).
28. A device on Hop 1.0.141 or older gets no stop; its write saves its version before the server takes the result; and its one-time write grant can come back after a run limit, a lost device or a take back although the version was saved, so the write can run again (GT2).
29. A take back that reaches the server more than a second after the same request sent again ends the new one too (GT4).
30. A take back that crosses the request's own ending (the owner's Deny, the run limit) leaves that ending standing, and "Did the cancel work?" then reads completed.
31. Two Claude Code sessions of one person that follow one request: a take back in one ends it for both.
32. A read whose file is still being sent 150 seconds after the device took it is lost (unchanged) (GT6).
33. A work answer lost after the server handed out a run, or a device that crashed and came back within 60 seconds: the run ends 150 seconds later as "ran out of time", though it never ran or was cut off.
34. A new version whose hidden name is longer than 255 bytes cannot be saved.
35. After Change server, a new version still waiting for the old server's word is deleted.
36. A one-time run that comes back is shared with the next Allow of the same person, resource and action, because there is one open grant row for each: when you allow a second one-time request while the first still runs or waits to be fetched, the first's run that comes back is lost, or is used up by the second Allow, so you are asked again (AT3). A fix keeps the count of one-time runs somewhere other than that one row, which is a schema change.
37. An agent on the older protocol can keep many calls open at once: each waits up to 45 seconds, and a call it closed keeps waiting, since go-sdk does not tell the server. The same request sent again adds no row, so the daily limit of 300 does not count them. It was 110 seconds before this build. One waiting call per request would end it, but a call nobody reads would then take the result from the live one.
38. Calls of one asker to one owner at the same moment wait for each other through the screen (up to 20 seconds each), so on the older protocol many such calls at once can answer later than 45 seconds after they began, and a take back waits too.
39. The janitor's sweeps read the whole requests table every 10 seconds: no index on it starts with `state`. An index on `(state, done_at)` through `db.ensureIndex` would make them short; this build made no schema change.
40. An ending the asker's agent never fetched answers the same request sent again for 24 hours. Seen in the live trial: a new Claude Code session was told "Denied by the owner." at once, for a denial of hours before, and its person read it as a fresh one.
41. The server logs nothing for a request on `/mcp`, so which protocol a client used cannot be read from its log.
42. A custom resource's draft whose POST never reached the server is dropped only by a later look that asks about it, 2 minutes after it was sent; until then `hop_device_resources` calls it waiting.
43. `hop mcp` takes a one_of whose choices repeat, and a url with a name and a password in it.
44. The resource's `setup` is checked against the proposal the device names (approved, of its device and key), but no test sends a proposal that is not approved on the path that writes a change's notes.
45. A url server's name in words drops its port (`the server at 127.0.0.1`), so two servers on one host read the same.
46. The custom resources build's own checks run only with the fake agent and, behind the build tag `claude`, the real CLI against a stand-in server: a real connector's listing run, its deny list and its dry run were run only in the experiments of 2026-12-20.
47. The client's test `TestStoppedReadPostsNothing` failed once in CI on 2026-12-22 ("waited too long for the log line") and passed when run again: a timing fault, in the test or in how a read that waits is stopped. Not looked into yet.

## Not tried yet

- `deploy/dev` with a second real computer on the Wi-Fi, on Linux, and with a real key in the container.
- Hop.app's Connect with the real Claude Code, `hop-device` among it: Claude Code's real handshake with `hop mcp` (`server/discover`, then `initialize` on 2025-11-25) is covered only by a unit test and the experiments.
- A custom resource end to end with the real Claude Code and a real claude.ai connector (Needs Ashish, 16).
- Claude Code against hop's real `/mcp` on the newer protocol: the trials used a stand-in server (GT5).
- What Claude Code shows the model for a task result that has `structuredContent` and an `outputSchema`: the trial's completed result had none.
- Claude Code's desktop app and VS Code, with tasks.
- A stop of a real `claude -p` run.
- A Mac asleep during a run.
- macOS's cleaning of the box root.

## Later

- **Custom resources, after this build** (`design/proposed-note-edits.md`, GCR1 to GCR6): editing a prompt in the app; a "Try it" run by the owner; a budget for custom actions, like ask's; trusted connections for open actions; servers from the owner's own Claude Code settings, and servers with a sign in; more than one tool or call per action; agents other than Claude Code; telling the asker the limits of a param; an agent's request in "Answered today", in Activity and in Home's count; carrying custom resources over a Change server; what an agent serves, on the Devices page.
- A run's fields over 64 KB from another client fail the insert with a 500 (the TEXT column); hop's own client sends at most 30000 bytes.
- **Adding to a request**: your own text goes with it before your agent runs it, and the asker is told. Your words: "that would be cool, to enhance the prompt".
- **The app**: the full "Add resource" flow, the card behind "Connect more agents", the view of what an agent changed in a prompt, filtering Resources by device, and the phone.
- **A notification with Allow and Deny.** Today the menu bar shows a count.
- **A switch that closes sign up**, for a server of your own.
- Bigger ideas and papers: `docs/research/README.md`, and `ideas.md` on Ashish's Mac.
