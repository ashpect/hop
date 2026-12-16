# Flow diagrams

Last Modified : 2026-12-15. The first two drawings are taken from the two handwritten pages. The words for each step are in `04-grants.md` and `03-client-execution.md`.

## The four parts

From page 1:

```
  [Agent] - - [Client] - - [UI for client] - - [Server] <--- via MCP --- [Agent]
      ^           |                                                       (asker)
      +-----------+
  the client can invoke the agent,
  or ask it to do something and give the result
```

The first three boxes are the owner's. The server is shared by everyone. The last box is the asker's agent.

## The request flow

From page 2:

```mermaid
flowchart TD
    asker["Asker"] --> req["Req: the request, kept by the server"]
    req --> grant{"Grant: does one exist for that time?"}
    grant -->|"yes: allow the request"| device{"Check: is the device accessible?"}
    device -->|yes| run["The owner's device, which has the resource, runs it"]
    run -->|result| asker
    grant -->|"no grant exists for that time"| rule{"Rule: does a rule exist that gives a grant?"}
    rule -->|"rule exists"| window["Give a grant for that window"]
    window --> grant
    rule -->|"no rule exists for that time"| rej{"Is there a rejection rule?"}
    rej -->|"rejection rule"| deny["Deny the request"]
    rej -->|"no rejection rule"| notif["Notif: the owner is asked, on every device"]
    notif -->|yes| grant
    notif -->|no| deny
```

The same flow in words:

1. The asker's agent sends a request. The server keeps it.
2. The server looks for a live grant for that person, resource and action.
3. **A grant exists.** The request is allowed, and no new grant is made. The server checks that the device holding the resource is accessible, and sends the request there. The device runs the action, and the result goes back to the asker.
4. **No grant exists for that time.** The server checks whether a rule exists.
   - A rule that allows: a grant is given for that window, and the flow goes back to step 2. "That window" is the period the asker named, and never past the rule's end.
   - A rejection rule: the request is denied.
   - No rule: the owner is notified, on every device. Yes makes a grant, and the flow goes back to step 2. No denies the request.

One difference from `04-grants.md`: the drawing looks for an allowing rule first and a rejection rule second. The notes say the newest rule that covers the moment answers, whichever kind it is (`00-overview.md`, decision 15). The two differ in one case: an allow rule and a newer deny rule that cover the same moment. There the notes hold, and the request is denied.

What the drawing leaves out, and the notes have:

- Before step 2 the server checks that the asker is a connection of the owner. If not: "You are not connected to this person", and nothing else happens.
- Before step 2 the server checks that the action is switched on.
- A request for your own resources needs no grant.
- Before step 2, free text in a request, the question of an ask or the instruction of a write, passes a prompt-injection screen.
- A denied request is logged.
- While the owner is asked, the request waits, and the asker's agent is told "Access request not approved yet." After Yes the request runs by itself. The result is pushed to the asker's agent where it can be reached, or it comes with the agent's next request (`00-overview.md`, decision 31).
- With a grant on ask, a question past the person's weekly budget is refused (`00-overview.md`, decision 39).
- With rules switched off, no rule is looked at, and the owner is asked.
- The drawing has no arrow for a device that is not accessible. Then nothing runs, and the asker is told so (`00-overview.md`, decision 38).

Page 2 also has the word "Resource" standing alone, and some words cut off at the left edge of the photo ("Home :-", "...s a request"). They are not drawn here.

## The connection flow

Page 2 has a small box, "Connection Flow", with "Asker" and "sender" and one arrow each way. The steps below are from decision 27 in `00-overview.md`.

```mermaid
sequenceDiagram
    participant A as One person
    participant S as Hop server
    participant B as The other person
    A->>S: searches a username, asks to connect
    S->>B: shows that A wants to connect
    B->>S: accepts
    S-->>A: connected
    Note over A,B: From here each of the two can send requests to the other
```

A connection goes both ways. After it exists, either person can be the asker and either can be the owner.
