# What is open

The one list of what is left. Last change: 2026-12-16. Points about the live server's safety are in `private/live-server.md`, not in git.

## Needs Ashish

| # | What | Why |
|---|---|---|
| 1 | Set a monthly spend limit on the Anthropic key, in the Anthropic Console | Anyone can sign up on the live site, and every account uses that key |
| 2 | Make the public copy of the repo: a fresh repo with today's files and no history | The history holds two data sets with no licence, which may not be passed on |
| 3 | Pick a licence for the public copy | With none, people may read the code but not use it |
| 4 | Answer `design/proposed-note-edits.md`: 97 entries, 1 seen so far | What the build assumed where a note was silent. Some answers change the code |
| 5 | Try Hop.app by hand: the menu bar item, macOS asking for the Desktop, Open at Login | It was only run through its own code so far |
| 6 | An Apple Developer ID (99 dollars a year) | Without it, macOS blocks the first open of Hop.app on other people's Macs |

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
19. An account made with Google cannot sign in to Hop.app. Google sign in is off on the live site.

## Not tried yet

- `deploy/dev` with a second real computer on the Wi-Fi, on Linux, and with a real key in the container.
- Hop.app's Connect with the real Claude Code.

## Later

- **Results sent to the asker's agent by themselves** (decision 31), through channels in Claude Code where it has them.
- **Custom resources on the client**: how an agent proposes one, and runs outside the box (`design/02-resources.md`).
- **Adding to a request**: your own text goes with it before your agent runs it, and the asker is told. Your words: "that would be cool, to enhance the prompt".
- **The app**: the full "Add resource" flow, the card behind "Connect more agents", the view of what an agent changed in a prompt, filtering Resources by device, and the phone.
- **A notification with Allow and Deny.** Today the menu bar shows a count.
- **Updates of Hop.app** by itself, and a page to download it from.
- **A switch that closes sign up**, for a server of your own.
- Bigger ideas and papers: `docs/research/README.md`, and `ideas.md` on Ashish's Mac.
