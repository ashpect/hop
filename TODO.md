# What is open

The one list of what is left. Last change: 2026-12-20. Points about the live server's safety are in `private/live-server.md`, not in git.

## Needs Ashish

| # | What | Why |
|---|---|---|
| 1 | Answer `design/proposed-note-edits.md`: 107 entries, 1 seen so far | What the build assumed where a note was silent. Some answers change the code |
| 2 | Try Hop.app by hand: the menu bar item, macOS asking for the Desktop, Open at Login | It was only run through its own code so far |
| 3 | An Apple Developer ID (99 dollars a year) | Without it, macOS blocks the first open of Hop.app on other people's Macs |
| 4 | Google sign in: try it with your own account on the live site | It is on since 2026-12-19. Linking your account asks for its hop password once, so nobody else can do this try |
| 5 | Read the privacy page, `https://hop.ashpect.me/privacy.html` (`hop-frontend/public/privacy.html`): it speaks in your name | Google sign in is open to everyone since 2026-12-19: the Google app is "In production", and Google's page links this one. Yours to confirm: an account is deleted by you, by hand, on request through a GitHub issue (issues are public, the page offers no private contact); no ads and nothing sold; the page says nothing about backups or where the server stands |
| 6 | Take any `CLERK_*` line out of `hop-backend/.env`, and `VITE_CLERK_PUBLISHABLE_KEY` out of `hop-frontend/.env`, by hand, if they hold one | Nothing reads them any more. They are not in git, and nobody else opens them |
| 7 | Optional: "Verify branding" on the Branding page of the Google client | Until then Google's page says "continue to ashpect.me", not "hop". Google asks for proof that the domain is yours (a DNS record, through Google Search Console). The home page it also asks for, one that says what hop is without a sign in and links the privacy page, is there since 2026-12-20: the landing page. Sign in works without this |

## Known small problems in the code

Found by the reviews of the build, all rated low. The ids are entries of `design/proposed-note-edits.md`.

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

## Not tried yet

- `deploy/dev` with a second real computer on the Wi-Fi, on Linux, and with a real key in the container.
- Hop.app's Connect with the real Claude Code.

## Later

- **Results sent to the asker's agent by themselves** (decision 31), through channels in Claude Code where it has them.
- **Custom resources on the client**: how an agent proposes one, and runs outside the box (`design/02-resources.md`). Until that is decided, "Add a custom resource" in Resources opens a pop-up that says "Coming later".
- **Adding to a request**: your own text goes with it before your agent runs it, and the asker is told. Your words: "that would be cool, to enhance the prompt".
- **The app**: the full "Add resource" flow, the card behind "Connect more agents", the view of what an agent changed in a prompt, filtering Resources by device, and the phone.
- **A notification with Allow and Deny.** Today the menu bar shows a count.
- **Updates of Hop.app** by itself. Today a new version is a new download.
- **A switch that closes sign up**, for a server of your own.
- Bigger ideas and papers: `docs/research/README.md`, and `ideas.md` on Ashish's Mac.
