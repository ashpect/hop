# The landing page text for Version 1: a draft for Ashish

Written 2026-11-25. **Built in the Version 1 fix round, so this is no longer a draft waiting for a yes.** The page in the app (`hop-frontend/src/pages/Landing.tsx`) now follows this text, with option B for section 4 and two corrections in its cards 5 and 6. Where the page and the first draft differed, the text below now says what the page says. Ashish still reads the page before it goes live. It was looked at once in a browser, at desktop width and at phone width, in the night to 2026-11-26.

## Why the text must change

The page still describes the old policy layer. Version 1 does not do these things, so the page promises more than the product does:

| The page says today | Version 1 |
|---|---|
| "Every gate in hop can only add a no. Nothing in the system can add an automatic yes." | A rule can say yes for you ahead of time. That is the point of a rule now (decision 1 and 2) |
| A rule about what a message says: "Only free/busy on my calendar, never titles", "Never share anything about Project Falcon" | A rule names one person, one resource, read or write, and a time. Rules about what a message says are not built. Hop answers "Sorry, I can't do that yet" |
| "held as a hard rule", "judged · best-effort · honestly labeled", "too vague to hold" | These were the old compiler's three verdicts. Now Hop reads the rule back as one sentence on a card, and you press Accept or Edit |
| "Ask me each time": one switch that makes even allowed requests wait for you | Removed in step 1 |
| "Even the answer is shaped": private detail is cut from the answer | Not built |
| The Saturday story: one sentence goes to the whole "Close friends" group at once | No groups in Version 1. People connect one by one |

What is still true and can stay: the hero, "Watch an hour of access" (cards 4 and 6 as they are, and cards 1 to 3 with small changes), the dark quote, "Access that quietly expires", and the footer.

## Section by section

Each block shows the text today, then my draft. "Keep" means no change.

### 1. Hero

Keep.

> What another person's AI can touch in your world, completely under your control.
> Grant a specific thing, scope it, time-box it, watch it, take it back. Real access for the people you trust, and never an inch past what you set.

### 2. Watch an hour of access

Cards 4 and 6: keep. Cards 1, 2 and 3 change a little.

Card 1, the note under the quote.

- Today: "Aditya asks his own AI, in his own words. hop sees he holds no grant for this yet, so it becomes a request for Ashish. hop never holds logins, never touches tools."
- Draft: "Aditya asks his own AI, in his own words. The two are connected on hop, so he may ask. He holds no grant for this yet, so it becomes a request for Ashish. hop never holds logins, never touches tools."

Card 2, "9:03 In Ashish's hop": the quoted line "his notes on the launch" under "Aditya asks to read your notes" goes. Since step 7b the owner's ask shows only who asks and for what, never the words of the message.

Card 3: the heading "9:03 Back in Aditya's chat" becomes "9:04 Aditya's agent sends it again". After the yes the request is not sent by itself: his agent sends it again, and it goes through on the grant. The rest of the card stays.

Card 5 must change. It shows a rule about Project Falcon, which Version 1 cannot hold.

- Today, title: "A rule catches one". Quote: "what's he got on Project Falcon?" Box: "Blocked by Ashish's rule" with "Never share anything about Project Falcon." Note: "The grant is open, and it still isn't enough. Ashish's own sentence as policies stands guard."
- Draft, title: "A rule answers for him". Quote: "add a line to his launch notes." Box: "Denied by Ashish's rule" with "Aditya can never write your notes" (this is how a real card words it). Note: "Reading was granted. Writing was not. Ashish typed one sentence last week, so hop says no for him. He is not even asked."

### 3. Boundaries in your own words

- Today, the paragraph: "Write a rule the way you'd say it. hop reads it back, tells you honestly what it can hold, and your word becomes law in your world."
- Draft: "Write a rule the way you'd say it. hop reads it back as one plain sentence. Nothing is saved until you say yes."

The three example rows change. Today they show the old verdicts. Draft:

| Mark | What you type | What hop shows on the right |
|---|---|---|
| green | "Let Maya read my calendar until 6 pm today." | ready to accept |
| amber | "Block Aditya from my notes." | hop asks: for how long? |
| red | "Never share anything about Project Falcon." | sorry, hop can't do that yet |

These three are real. The live test of the rule conversation holds all three kinds.

### 4. Watch a Saturday come together

This section tells a group story, and Version 1 has no groups. Two ways:

- **A. Take the section out** until groups are back. Simple, and the page stays honest.
- **B. Rewrite it for two people** (my suggestion), so it shows a rule saying yes ahead of time. **Built.**

| Card | Draft |
|---|---|
| Heading | "Watch a Saturday come together." Side note: "A rule is a yes you gave ahead of time. Once it stands, asking is effortless." |
| Thu 6:12 pm, in Aditya's AI app | "when is Priya free saturday evening?" Note: "One sentence. Priya told hop last month: let Aditya read my calendar until the new year." |
| 6:12, in hop | One line: "Priya · answered by her rule". Note: "Her rule says yes for her, and her own agent answers from her own machine. Nobody had to pick up a phone." |
| 6:13, back in Aditya's chat | "Priya is free after 7." Note: "One calendar, one sentence, a few seconds." |
| Divider | "so he says the fun part…" |
| 6:13, the follow-up | "book it. dinner at the brewery, 7 to 8." Note: "A write, this time. Priya's rule covers reading only." |
| 6:14, the write | The event card "Dinner 🍻, Sat 7–8 pm, the brewery", and the amber box: "Priya is asked first. No rule covers writing." with Allow and Deny. Note: "No rule, no grant, so hop asks her. She allows it." |
| 6:15, Saturday, sorted | "Done. It's on Priya's calendar." Note: "Her yes made a grant. Aditya's agent sends the request again, and it goes through." |
| Closing line | "Every friend who joins makes everyone's agent better. A circle that trusts each other is a superpower; hop just holds the boundaries." (kept as it was) |

### 5. The four gates

The heading is no longer true: a rule can add a yes.

- Today: "Every gate in hop can only add a no." and "Nothing in the system can add an automatic yes. Only your yes is explicit, scoped, and always on a clock."
- Draft: "Every yes in hop comes from *you.*" and "A grant is the only thing that lets a request through. You give it in the moment, or ahead of time with a rule. Nothing else in the system can say yes."

The four gates, draft:

| # | Title | Text |
|---|---|---|
| 1 | Your grant is the only yes | "No live grant from you? Nothing happens. The ask lands in your world and waits for your decision." (as today, "explicit, unexpired" became "live") |
| 2 | Your rules answer for you | "'Let Maya read my calendar until 6.' A rule is your answer, given ahead of time: a yes or a no, for one person, one kind of thing, for a set time. The newest rule wins." |
| 3 | Only people you connected with can ask | "A stranger's agent cannot even knock. You connect first, the way you would add a contact." |
| 4 | Take it back any time | "Revoke a grant and that access ends at once. If a rule of yours still says yes, revoke the rule too, and the grants it made end with it. Remove a connection and everything between you two is cleared." |

### 6. The dark quote

Keep.

> Agents walk through doors. Only people open them.
> hop is just the doorman. It holds your boundaries, never your logins, your tools, or your judgment.

### 7. Access that quietly expires

Keep. It is true as written: an approval lasts one hour unless you pick more, and "forever" is a choice.

### 8. Footer

Keep.

> Your world, your rules, your clock.
> hop connects to no tools. Your agent answers from your own machine.

## What I need from Ashish

1. Section 4: settled. B, the two-person story, is built.
2. Is the wording of the changed parts right? Any line can be changed.
3. Done: `Landing.tsx` matches this text. Ashish sees the page before it goes live.
