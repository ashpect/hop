# Write concurrency & duplicate writes — the foolproof design

How hop should guarantee a delegated **write** happens *effectively once*, even
though it travels over an at-least-once network (client → hop server → daemon →
backend) where any leg can be retried.

> TL;DR — the foolproof standard is **idempotency keys**, not locks. A stable
> key per logical operation, threaded end to end, with the layer that owns the
> side effect deduping on it (claim atomically, store the result, replay on
> repeat). A lock only covers concurrent overlap; it does **not** stop the
> common retry (one that arrives *after* the first finished). Push the key into
> the backend's own id where you can — that's the strongest form.

## 1. The problem precisely

A `write` hop causes a side effect on the receiver's real resource (book a
calendar event, append a file). The path is plain HTTP at every hop, and HTTP
is **at-least-once**: a timeout or dropped connection makes the *sender*, the
*server*, or the HTTP layer resend — without the human doing anything.

Duplicates therefore come in two shapes, and they are not the same:

- **Concurrent** — two copies in flight at the same time (a fast double-send).
- **Sequential** — the first write *completed*, but its acknowledgement was
  lost (finished at 58s, client timed out at 60s); the retry arrives at 61s,
  after the first is done.

The sequential one is the common case for timeouts, and it's the one naive
designs miss.

## 2. The principle (why "exactly once" is the wrong goal)

**Exactly-once *delivery* across a network is impossible** — you can never
distinguish "the request was lost" from "the response was lost," so you must
either risk losing work or risk doing it twice. Every robust system (Stripe,
AWS, payment rails, message queues) therefore aims for:

> **at-least-once delivery + idempotent processing = effectively once.**

You stop trying to deliver exactly once and instead make *re-processing the
same logical operation a no-op*. That is the whole game.

## 3. Why a write lock is not the answer

A lock (in-memory mutex, or a "is this resource being written?" flag) gives
**mutual exclusion of concurrent requests only**. It covers shape (a). It does
nothing for shape (b): by the time the sequential retry arrives, the first
write has finished and the lock is released, so the retry sails through and
double-writes. Worse, replying "a write is in progress, try again" actively
*invites* the client to re-send into a now-unlocked daemon.

A lock is at best the *in-flight slice* of the real solution — necessary,
nowhere near sufficient.

## 4. The standard solution — idempotency keys

Four parts. Together they are the industry-standard, foolproof-as-it-gets
design.

### 4a. A stable key per logical operation

The originator (the **sender's client**) generates an `idempotency_key` (a
UUID) and attaches it to the hop. It is **carried unchanged across every retry
and every leg.** This is the precondition for everything else: dedup is only
possible if the retry arrives bearing the *same* key. If each retry got a fresh
key, no downstream layer could tell they're the same operation.

- Best: client-supplied key on the `hop` tool call.
- Fallback when the client can't supply one: the **server derives a stable
  key** (e.g. a hash of `sender + normalized message`, within a short window)
  and uses it as the `hop_id`. hop's earlier 2-minute window guard (removed in
  v1 — it didn't stop the sequential retry) was really this fallback in
  disguise — its job would have been to assign a *stable id to a recognized
  retry*, not merely to suppress.

### 4b. Dedup at the layer that owns the side effect (the daemon)

Idempotency must be authoritative at the layer that performs the mutation —
the **daemon** — because only it can guarantee the actual backend write happens
once, even if the *server→daemon* POST is itself retried. The daemon keeps a
durable record keyed on the idempotency key:

```
idempotency(key PK, status ENUM(pending,completed,failed), response, created_at)
```

- **Atomic claim** = the lock done right: `INSERT ... key` against a **unique
  constraint**. The first request inserts and owns the work; a concurrent
  duplicate's insert *fails the unique constraint* and immediately knows a
  sibling holds it. (This is your "write lock," but durable and race-free — not
  an in-memory mutex that dies on restart and only works single-process.)
- **State machine + result store:** on a duplicate, read the record —
  - `completed` → **return the stored `response`, do not re-execute** (this is
    the half a pure lock misses — it handles the sequential retry).
  - `pending` → return "in progress" (safe: the key is claimed; the caller may
    poll/retry).
  - `failed` → retry is allowed (see §6 on the one subtlety).
- **TTL/retention** on the record (e.g. 24h–7d) so it doesn't grow unbounded.

One mechanism (a unique-keyed record with state + stored result) covers
*both* the concurrent and the sequential duplicate. That is the crux.

### 4c. Push the key into the system of record (the strongest form)

The most foolproof variant removes the daemon's two-system gap entirely: make
the **backend itself** dedup, by deriving the resource's id from the
idempotency key.

- `calendar/write` → create the event with a deterministic id derived from the
  key. Creating it twice is a no-op/conflict *at the calendar provider*. Even a
  bug in the daemon's own dedup can't cause a double-booking.
- This is "make the downstream operation naturally idempotent." Where it's
  available it beats every other layer because there's a single source of truth
  and no two-phase gap (§6).

### 4d. Prefer naturally-idempotent operations

Design writes as **PUT-like (set X to value)** rather than **POST-like
(append / increment)** wherever you can. "Set the event with id=K to {…}" is
idempotent by construction; "append a line to notes" is not and *needs* 4b/4c.
The cheapest foolproofness is an operation that's safe to repeat by nature.

## 5. The strength ladder (use the highest tier available)

| tier | mechanism | covers | when to use |
|---|---|---|---|
| **1 — strongest** | backend-natural / deterministic id in the system of record (§4c) | everything, no gap | backend supports a client-set id (calendar event id) |
| **2 — general** | daemon idempotency record on the key: atomic claim + state + stored result (§4b) | concurrent + sequential | any backend, incl. non-idempotent ones (file append) |
| **3 — front line** | server-side dedup: assign stable key, skip redundant dispatch, shield the parser | cost / redundant work | always, as an optimization in front of 1–2 |

Tiers 1–2 are *authoritative*; tier 3 is an *optimization* and can never be
authoritative (the server doesn't own the side effect — if dispatch succeeds
but the ack is lost, a server-only retry re-dispatches and a non-idempotent
daemon double-writes).

## 6. The one honest gap, and how to close it

The residual danger window is: **the side effect succeeded, but the process
died before recording `completed`.** A later retry then re-executes.

- Truly foolproof requires the **side effect and the dedup-record write to be
  atomic.** That's only possible when they share a transaction — i.e. when the
  backend *is* the daemon's own DB, or when the backend has its own idempotency
  (tier 1). Tier 1 collapses the two systems into one and closes the gap; that
  is why it's the strongest.
- When daemon-dedup-store and backend are separate systems (tier 2), you accept
  a vanishingly small window and lean on tier 1 (the backend key) as the
  ultimate guard where the backend allows it. For backends that truly can't
  dedup (raw append), you minimize the window by recording `pending` *before*
  the write and `completed` immediately *after*, and accept that an
  ill-timed crash could double-apply — a documented, narrow residual risk,
  which is the honest state of the art for non-idempotent backends.

## 7. What this is NOT

- **Not a lock.** A lock is §4b's `pending` slice only (see §3).
- **Not rate limiting.** Rate limiting is an *abuse/cost* control; a single
  accidental retry is far below any threshold. Idempotency is *correctness*.
  Keep both — they're orthogonal — but neither substitutes for the other.
- **Not "just check the grant and run."** A live grant authorizes the
  operation; it says nothing about *how many times* it ran.
- **Reads need none of this.** A `read` hop is idempotent by nature — repeating
  it is harmless. This is strictly a write-path concern; gate the machinery on
  `action == write` (and custom write-like verbs).

## 8. Recommended design for hop

```
sender's client ──[idempotency_key]──> hop server ──[key == hop_id in dispatch]──> daemon ──> backend
                                            │                                        │            │
                                       tier 3: assign/                         tier 2: dedup     tier 1:
                                       reuse stable key,                       record on key,    deterministic
                                       skip redundant                          claim/replay      backend id
                                       dispatch                                                   (calendar)
```

Concretely:
1. **Key:** the `hop` tool accepts an optional `idempotency_key`; absent it, the
   server derives a stable one and uses it as `hop_id`. `hop_id` already flows
   to the daemon in the dispatch payload — so the plumbing exists.
2. **Daemon (writes only):** an idempotency table keyed on `hop_id` — atomic
   `INSERT` claim, `pending`→"in progress", `completed`→replay stored
   `response_text`. TTL the rows.
3. **Calendar (and any id-settable backend):** derive the event id from
   `hop_id` so the provider dedups (tier 1).
4. **Reads:** skip entirely.
5. **Rate limiting:** add separately, per (sender → receiver resource), for
   abuse and to bound parser cost.

## 9. Where hop is today, and the migration

Today (v1) the server runs **no server-side dedup at all**. It briefly had a
cheap front-line guard — an exact `(sender, raw message)` match within 2
minutes, *before* the LLM parse, replaying the prior hop's outcome — but it
was removed: tier-3 only, string-keyed, best-effort (check-then-insert, so a
true concurrent race could slip through; reworded retries dodged it), and it
didn't stop the sequential retry anyway. `HopRepository.FindRecentDuplicate`
still exists in the repo but is not wired to anything. For a local demo with
no real write traffic that is acceptable; the tiered design in this doc is
the v2 plan.

The migration to the design above, smallest-first:
1. Treat `hop_id` as **the** idempotency key everywhere (it already is, end to
   end — no schema change).
2. Add the daemon-side idempotency record on `hop_id` for **write** scopes
   (tier 2) — this is the single change that makes double-writes impossible
   from retries.
3. Derive backend ids from `hop_id` where the backend allows it (tier 1).
4. Add the client-supplied `idempotency_key` (replaces the server's derived
   key) and a rate-limit table.

Do **not** ship a daemon "write lock that says retry" as the fix — it demos
green on a concurrent test and silently double-writes on the sequential retry
(§3). The dedup record (tier 2) is the same amount of work and is correct.
