# LACE (arXiv:2505.23835) × hop's policy layer — compatibility analysis

> Research notes, 2026-07-14. Deep read of "Say What You Mean: Natural Language
> Access Control with LLMs for IoT" (LACE) against the shipped v1 policy slice
> and the v2 design (`docs/policy.md`, which already cites LACE in its sources
> but only for the ~88% runtime-judge number). Focus: 100% deterministic
> execution/filtering and false-positive prevention.

## Verdict

**Adopt LACE's authoring-time verification loop; reject its runtime wholesale.**
LACE's own evaluation is the strongest empirical argument yet for hop's
deterministic-first architecture: the only place LACE reaches 100% is the
authoring pipeline (generate → formally verify → repair: raw LLM accuracy
0.96–0.99 → 1.00 after verification). Its runtime — embedding retrieval (0.86
matching accuracy) + LLM CoT decisions (0.86–0.88) + OPA backstop — tops out at
**86% end-to-end accuracy**. A 14% error rate on live access decisions is the
thing hop's design explicitly refuses.

## What LACE is

1. **Policy Generation & Verification (authoring).** LLM converts NL policy
   descriptions into structured tuples `P = (S, R, A, E, C)` (subject, resource,
   action, effect ∈ {allow, deny}, conditions). Then two formal checks:
   - **Correctness:** reconstruct the tuple back into a sentence and run an NLI
     (natural-language-inference) model for semantic equivalence against the
     original description — catches single-word meaning flips embeddings miss
     ("are/are not allowed" score as near-identical in cosine space).
   - **Security:** SMT solver (Z3) over the tuples to detect effect conflicts
     (overlapping scope, contradictory effects), redundancy (rule subsumed by
     another), and inconsistency (same scope, logically disjoint conditions).
   Result: 100% verified-correct policies across four LLMs.
2. **RAG-based Decision Generation (runtime).** Request → Sentence-BERT
   embedding → FAISS top-k policy retrieval → simple requests go to a
   rule-based engine, complex ones to an LLM with CoT → OPA (Rego) re-checks
   the LLM's decision; contradictions trigger rejection/re-evaluation; all
   mismatches are logged as a feedback dataset.

## Determinism scorecard

| LACE stage | Deterministic? | Notes |
|---|---|---|
| Policy generation | No (LLM) | but offline, human-adjacent, verified after |
| NLI correctness check | Model-based but **authoring-time** — a wrong gate blocks insertion, never a live request |
| Z3 conflict detection | **Yes** (formal) | |
| Embedding policy matching | **No — the hidden hole.** 0.86 accuracy; if retrieval misses the relevant policy, everything downstream (LLM *and* OPA) evaluates against the wrong set. OPA cannot restore determinism it was never shown the right policy for. |
| LLM decision (CoT) | No — 0.86–0.88, and it can decide **allow** |
| OPA decision check | Yes, but only relative to retrieved policies |

Two structural weaknesses for hop's requirements:
- **Retrieval is load-bearing and probabilistic.** LACE needs fuzzy matching
  because policies and requests are both free-form NL. hop doesn't: the classify
  stage already forces every hop onto the receiver's typed catalog
  `(resource_type, action)`, and `policy_rules` is keyed by `resource_type` —
  applicable-rule lookup is an exact indexed match with 100% recall. **hop's
  equivalent of LACE's weakest stage is already deterministic. Do not import
  RAG matching.**
- **Their LLM can grant.** OPA exists as a backstop precisely because the LLM
  emits allow/deny. hop's runtime judge is veto-only by construction (deny/defer,
  never grant) and runs *after* the deterministic layer — the composition is a
  stronger guarantee than LACE's verify-after-the-fact.

## Codebase compatibility map

| LACE component | hop today | Verdict |
|---|---|---|
| NL → structured tuple (S,R,A,E,C) | `policy/compile.go` heuristic triage (stand-in); v2 English→Cedar compiler planned | **Compatible & planned.** Cedar `forbid` JSON is a better target than LACE's ad-hoc JSON: forbid-overrides is an engine semantic, and E is fixed to deny (veto-only), which deletes LACE's entire effect-conflict class. |
| NLI equivalence gate | Back-translation exists in the design (`docs/policy.md` §8 novel #3) but as a **human** gate only | **Adopt as an automated pre-gate.** LACE is evidence the automated check works (0.96→1.00). Run entailment(source_span ⇔ back-translation) after compile; low score ⇒ force human review regardless of auto-accept mode. Directly mitigates the §6 confident-wrong-compile trap. |
| Z3 conflict detection | Nothing | **Adopt the idea, not Z3.** Forbid-only rules can't effect-conflict; what remains is redundancy (new rule subsumed by an existing one) and **grant shadowing** (a forbid that fully covers an active grant = dead grant the owner should hear about). Both are decidable in plain Go over hop's simple conditions — no SMT, no CGO (which would violate the repo's no-CGO stance anyway). |
| Embedding retrieval (FAISS) | Exact catalog-keyed rule lookup | **Reject.** See scorecard — this is LACE's false-positive/negative factory and hop structurally doesn't need it. |
| Rule-based fast path for simple requests | The entire non-friends path; deterministic layer always first | Already hop's design — LACE independently validates the gating. |
| LLM CoT runtime decision | v2 runtime judge: friends-tier only, veto-only, fail-closed → DEFER (`pending_approval`) | **Keep hop's, strictly safer.** LACE has no defer state and no tier gate. |
| OPA decision checking | Structurally unnecessary (judge can't grant; Cedar layer already ran) | Skip. |
| Mismatch feedback dataset | Nothing | **Adopt.** Log every runtime-judge verdict and the human outcome of every DEFER'd `pending_approval`; that labeled set measures real judge accuracy and tunes prompts before anyone trusts the judge more. Cheap, high value. |

## False positives (legit hops wrongly vetoed) — current sources & LACE-informed fixes

FP direction matters: in a veto-only layer a false positive over-blocks
(visible, annoying, recoverable) while a false negative leaks. hop's v1
deliberately trades toward FPs; these are the three live sources:

1. **Resource-wide veto** (`enforce.go` step 1) — the dominant source. Any
   active `deterministic` rule on type X denies *every* hop touching X, from
   every sender, at every hour. "No calendar access after 9pm" blocks a 2pm
   calendar read from a fully-granted friend. Accepted v1 caveat, but LACE's
   core lesson applies: **the tuple is the fix.** Structured
   `(sender?, action?, time?)` matching kills most FPs. Note the daemon's
   `ForbidRule` (`daemon/policy.py`) already matches on
   (sender, resource_type, action) with None-as-wildcard — the enforcement
   shape exists on-device; it's fed resource-wide rules because `policy_rules`
   stores no structure (`sync.py` translation). Adding the compiled/structured
   column narrows both enforcement points at once.
2. **Baseline injection regexes** (`enforce.go` / `baseline.py`) — labeled
   high-precision, but two patterns trip on plausible legit traffic:
   `you are now (a|an|the)` ("tell dana you are now an admin on the shared
   calendar") and `(show|print) the (system )?instruction` ("show the
   instructions doc for the deploy"). Consider requiring stronger context
   (e.g. instruction-override verbs near persona/prompt nouns) or downgrading
   these two from DENY to DEFER so a human sees the block.
3. **Heuristic triage** (`compile.go`) — keyword buckets misclassify: "project"
   in "share my project notes" forces `runtime` kind; a mention of "team"
   makes any resource line deterministic. Mis-kinded rules become resource-wide
   vetoes (source 1) or unenforced runtime rules. Known stand-in; the v2
   compiler + the NLI gate above is the systematic fix — the gate catches
   exactly the "compiled rule doesn't mean what the sentence meant" class.

## Recommendations (ranked)

1. **Structured rules end-to-end** — `policy_rules.compiled` (Cedar JSON or
   minimally sender/action/time columns), tuple-match in `enforce.go`, richer
   `sync.py` translation. Biggest FP reduction; unblocks nothing-new (daemon
   already matches tuples).
2. **Automated NLI/entailment gate** in the v2 authoring compiler, before the
   human confirm; below-threshold ⇒ mandatory review. (LACE's 100% claim rests
   on this loop.)
3. **Pure-Go redundancy + grant-shadowing warnings** at rule insertion.
4. **Judge feedback log**: verdicts + DEFER outcomes as the labeled accuracy
   dataset.
5. **Soften the two FP-prone injection patterns** (context-require or DEFER).
6. **Never adopt embedding retrieval** for policy matching; the typed catalog
   is the moat. If a future feature needs "which rules are about X" search for
   the *dashboard*, embeddings are fine there — display, not enforcement.

## The Lean angle (added 2026-07-14)

Cedar is formalized in **Lean 4** (`cedar-policy/cedar-spec`): machine-checked
proofs of authorization correctness, sound slicing, validation soundness, and
— the one hop leans on — **forbid always overrides permit**. Its verified
symbolic compiler (proved decidable, sound, complete) ships as open-source
*Cedar Analysis* (`cedar-lean-cli`, `cedar-policy-symcc` crate, cvc5 backend)
and answers: policy never errors / always allows / always denies /
subsumption / equivalence / disjointness. Four ways hop can use this, by ROI:

1. **Inherited, zero work.** Choosing cedar-go + forbid-only rules means the
   veto-only guarantee rests on a Lean theorem, not our wiring. Caveat: AWS's
   differential testing covers the *Rust* implementation; cedar-go is outside
   that loop — so run the Cedar integration-test corpus in CI, and optionally
   differential-test cedar-go vs `cedar-lean-cli` on hop-generated rule sets.
2. **Authoring-time formal analysis (the high-ROI move).** Replace both the
   hand-rolled Go subsumption checks recommended above *and* LACE's ad-hoc Z3
   encodings with the verified analyzer: per-rule "never errors" sanity;
   subsumption = redundancy warnings; and — the FP killer — encode the
   receiver's **active grants as permits** and the compiled rule as a forbid,
   then ask the analyzer whether the forbid vacates a grant ("this rule makes
   your grant to dana dead — intended?"). Catches over-broad confident-wrong
   compiles mechanically, before the human confirm. Ops shape: offline
   sidecar/CI only (Lean+cvc5 never enter the request path; insert rule as
   needs_review → analyze → activate). SMT latency (ms–s) is fine at
   authoring time.
3. **Verification-guided development of hop's own composition (ambitious).**
   Model the decision table in Lean and prove hop-specific invariants Cedar
   can't: veto monotonicity (adding a rule never flips deny→allow);
   **v1-resource-wide ⊇ v2-tuple over-approximation** (the migration to
   structured rules only removes false positives, never adds leaks);
   fail-closed (judge error ⇒ DENY/DEFER only). Then fuzz the Go enforcer
   against the Lean model (Cedar's own method; Lean evals in ~5µs). Week-scale
   specialist work; a "machine-checked broker" credibility artifact, not a
   blocker. Precedent: Bedrock AgentCore chose Cedar for agentic workflows
   citing exactly these proofs.
4. **Non-goal:** Lean at request time. Runtime stays in-process cedar-go.

Limit: no prover can check English ⇔ Cedar *intent* — the NLI gate + human
confirm still own the semantic side. Lean owns rule-vs-rules and
rule-vs-grants. Together that's LACE's 100% loop with the unverified Z3 step
upgraded to a proven analyzer.

## Benchmark landscape (web survey 2026-07-14)

The task has no single agreed benchmark; papers split across three task shapes,
and the headline numbers are not comparable across them:

- **Unconstrained extraction from real documents** (hardest): ACRE-lineage
  datasets (conference-management / education / healthcare docs; Slankas et
  al.). RAGent (arXiv:2409.07489) is the reference point: component-extraction
  F1 77.9% → **80.6% after verification-refinement**; its three annotated
  datasets are public (IEEE DataPort "Access Control Policy Generation and
  Verification Datasets") and are the closest thing to a standard benchmark.
  The SoK (ACM Comput. Surv., 10.1145/3706057) reads the field as "unreliable
  unreviewed" at this tier.
- **Pipeline w/ compile+test gates**: Prose2Policy (arXiv:2603.15799, ACRE
  eval): 95.3% compile rate, but the honest semantic numbers are its test-pass
  rates — 82.2% positive / 98.9% negative.
- **Schema-constrained / templated settings** (closest to hop's shape): LACE
  100% *verified* generation (own 500-policy dataset, after NLI+SMT repair
  loop); DePLOI/LLM4AC (IBAC, arXiv:2402.07332) F1 ≈ 0.99 generating SQL
  grants; NLAC/NLACBench (arXiv:2606.06726) 98.7% on network ACLs with
  embedding-pruned context; ABAC mining (arXiv:2511.18098) F1 > 0.94.

Pattern: **raw generation plateaus ≈ 80% on unconstrained text; every ≈99–100%
claim combines (a) a tight schema constraining output and (b) a mechanical
verification loop** — never raw LLM output. hop's compiler setting (per-clause,
tiny catalog, forbid-only, no effect choice) is the templated tier, so
LACE-class verified numbers are realistic for it; the human-confirm gate
covers the residue.

## Sources

- LACE: arXiv:2505.23835v1 (28 May 2025), read in full 2026-07-14. Key tables:
  III (policy generation 1.00 after verification), IV (matching 0.86 best), V
  (decision making ≤0.88 acc / 0.79 F1; end-to-end 0.86/0.77), VI (2–4s LLM
  latency; decision-making ≈85% of processing time at 10 concurrent requests).
- hop: `internal/app/policy/{enforce,compile}.go`, `hop-daemon/daemon/policy.py`,
  `docs/policy.md` (rev. 2026-07-02, which already places LACE among its
  NL→policy sources).
