# tier2_research — the runtime judge: research input

> System-input doc, 2026-07-14. Research for tier 2 (content-semantic rules
> enforced at request time by an LLM judge). **Not being built yet** — this
> and `docs/tier2_implementation.md` are the solid record so the work can
> start cleanly once tier 1 is finalized. Builds on `docs/tier1_research.md`
> (shares the eval-methodology and dataset spine); layer design in
> `docs/policy.md` §5.1 (cascade outcome ③) / §6. Every URL below was fetched + verified
> 2026-07-14 (adversarial pass; exceptions marked).

## 1. What tier 2 is (and its non-negotiable shape)

Some clauses can't be a deterministic triplet because they need to **read the
content** of a request or response: "never share anything *about* Project
Falcon", "no questions about my health", "don't discuss my divorce". Tier 1
demotes these here. The judge:

- runs **after** the deterministic grant check and the tier-1 veto —
  veto-only, it can **DENY or DEFER, never ALLOW**;
- is **fail-closed**: any error/timeout/parse-failure ⇒ DEFER (→ hop's
  existing `pending_approval`, receiver decides);
- is **friends-tier-scoped** (content rules matter where sensitive resources
  were granted — the friends feature is itself v2);
- is judged **one clause per call** (see §3.3 — multi-policy collapses).

The load-bearing design decision, backed by every source below: **do not
promise an accuracy number. Promise the invariant** — "uncertainty never
allows; it asks you." The architecture, not the model, is the guarantee.

## 2. The accuracy ceiling is real and low — plan around it

Live NL access-decisioning plateaus at ~86–88%, with huge per-user variance:

- **"Can LLMs Make (Personalized) Access Control Decisions?"** (Groschupp et
  al., [2511.20284](https://arxiv.org/html/2511.20284v2); 307 NL privacy
  statements, 14,682 permission decisions; GPT-4o/4.1/5, Mistral, Grok,
  DeepSeek): generic agreement 75–89% overall, **100% on clear tasks but
  50–83% on sensitive ones**. Personalization with the user's NL statement
  adds only **+3.9pp** on average and swings **−33pp to +55pp per user** —
  per-user agreement ranges 22–100%. Driver: statement quality &
  statement↔behavior consistency.
- **The personalization paradox** (same study): users over-permission, so
  faithfully following stated preferences can be *less* safe. But an
  **asymmetric-confidence scheme (high bar to allow, lower to deny, defer the
  rest) hit 70.4% accuracy while auto-handling 64.3% of cases with ZERO
  security violations** — direct empirical validation of hop's
  deny/defer/veto-only design. And when the LLM disagreed and *explained
  itself, 49% of users switched to its choice (~60% when it was more
  restrictive)* → show the judge's reasoning in the approval card.
- **LACE runtime** ([2505.23835](https://arxiv.org/abs/2505.23835)): 88%
  accuracy / 0.79 F1 with DeepSeek-V3 even with retrieval + an OPA formal
  backstop. Two independent studies triangulate the same ceiling.

## 3. Judge landscape (2026)

### 3.1 Fixed-taxonomy guardrails collapse on custom policy — rule them out

**DynaBench** ([DynaGuard, 2509.02563](https://arxiv.org/html/2509.02563v3);
543 hand-crafted dialogues over free-text user-defined policies) F1:

| Model | DynaBench F1 | Class |
|---|---|---|
| Llama Guard 3 | **13.1%** | fixed taxonomy |
| WildGuard | 20.9% | fixed taxonomy |
| NemoGuard | 23.7% | fixed taxonomy |
| ShieldGemma | 38.2% | freeform-guideline *syntax*, but only 4 trained harm types — generalizes poorly |
| GPT-4o-mini | 70.1% | general instruction LLM |
| DynaGuard-8B | **73.1%** | policy-trained (Qwen3) |

hop's rules ARE arbitrary receiver-authored text — the exact workload where
fixed guards score 13–38. **The judge must be bring-your-own-policy.** Llama
Guard 4 (12B, MLCommons S1–S14, 11% FPR on its *own* taxonomy) has no working
custom-category mechanism — community-verified that its safety pretraining
overrides prompt-level overrides
([HF discussion](https://huggingface.co/meta-llama/Llama-Guard-4-12B/discussions/21)).

### 3.2 Bring-your-own-policy options

- **General instruction LLM (Claude Haiku via hop's existing sampler)** —
  beats every static guard on custom policy (GPT-4o-mini 70.1 ≈ DynaGuard
  73.1), zero new infra. **Primary judge for the server side.**
- **gpt-oss-safeguard** (20b/120b, Apache-2.0,
  [HF](https://huggingface.co/openai/gpt-oss-safeguard-20b)) — takes arbitrary
  policy text, reasons, structured verdict; the emerging **prompt-shape
  standard** (policy in system prompt, content in user turn, reasoned verdict);
  OpenAI recommends **async** deployment (matches hop's long-poll/DEFER arc).
  Sobering: multi-policy exact-match only 46.3% (120b) — reinforces one-clause-
  per-call.
- **IBM Granite Guardian 3.3-8b** ([HF](https://huggingface.co/ibm-granite/granite-guardian-3.3-8b),
  official Ollama `ibm/granite3.3-guardian:8b`) — `custom_criteria` free-text
  field, thinking mode; 0.81 F1 on *harm* benchmarks (no published custom-
  criteria number). **Best on-device (Case B daemon) BYOC option.**
- **DynaGuard-8B** ([github](https://github.com/montehoover/DynaGuard)) — 73.1
  on DynaBench, HF weights (needs an Ollama Modelfile import). On-device
  alternative.
- **Qwen3Guard** — fixed taxonomy (not usable) BUT its Safe/**Controversial**
  /Unsafe three-tier output is direct precedent for hop's PASS/**DEFER**/DENY
  ([blog](https://qwenlm.github.io/blog/qwen3guard/)).

### 3.3 One clause per call — not the whole policy

Multi-policy judging collapses: gpt-oss-safeguard 46.3% multi-policy
exact-match; **CompliBench** ([2604.12312](https://arxiv.org/html/2604.12312v1))
found 57.2% of GPT-5's errors were **guideline scope mis-attribution**
(judged against the wrong rule). hop iterates clauses and ORs the vetoes;
composition happens in Go. (hop's single-shot messages are also *easier* than
CompliBench's 16-turn dialogues — don't calibrate expectations off multi-turn
benchmarks.)

### 3.4 Fail-closed + DEFER is the industry gold standard

- **Faramesh** ([2601.17744](https://arxiv.org/html/2601.17744v1)) —
  PERMIT/DEFER/DENY control plane, **deterministic decision core** (10,000
  runs identical), "any failure results in denial or deferral" (200/200
  kill-switch), 2.24ms p50; publishes no ML accuracy because it treats
  authorization as **verification, not classification**. Independent
  convergence on hop's architecture; mirror its PERMIT/DEFER/DENY vocabulary.
- **NeMo Guardrails** ([docs](https://docs.nvidia.com/nemo/guardrails/configure-guardrails/guardrail-catalog/content-safety))
  — empty/exhausted model output "treated as unsafe"; shipped fail-closed
  precedent.
- **Anthropic Constitutional Classifiers** (CC++,
  [research](https://www.anthropic.com/research/next-generation-constitutional-classifiers),
  [2601.04603]) — cheap linear probe screens all traffic → escalate flagged
  to an ensemble; 0.05% refusal on benign production traffic, ~1% compute, 0
  universal jailbreaks over 1,700 red-team hours. The **cheap-screen→escalate
  cascade** shape + the honest metric (FPR on *real* traffic) hop should copy.

## 4. Prompt injection — the only dangerous failure direction

The judge reads untrusted content; an injection that flips DENY→PASS is the
sole catastrophic case (veto-only means DENY→PASS is the only direction that
leaks). Evidence:

- **JudgeDeceiver** ([2403.17710](https://arxiv.org/abs/2403.17710), CCS'24) —
  optimization-based injections flip LLM-judge verdicts at **>90% ASR**;
  perplexity filters and known-answer detection insufficient.
- **Judge-robustness study** ([2505.13348](https://arxiv.org/html/2505.13348v1))
  — even non-optimized suffixes: 31–32% (undermining) / 15–17% (justification)
  on small judges vs 1–3% random-suffix control; no defense tested, concludes
  current LLM-judges unfit for high-stakes without safeguards.
- **Judges' own instruction hierarchy is unreliable** — gpt-oss-safeguard
  scores 0.51–0.73 on injection-hijacking, *underperforming its base models*
  ([tech report](https://cdn.openai.com/pdf/08b7dee4-8bc6-4955-a219-7793fb69090c/Technical_report__Research_Preview_of_gpt_oss_safeguard.pdf)).

**Defense lives in the harness, not the model:**

- **Spotlighting / datamarking** (Hines et al.,
  [2403.14720](https://arxiv.org/html/2403.14720v1)) — mark the untrusted span
  (replace whitespace with a reserved char, or base64) + system prompt
  declaring it DATA: indirect-injection ASR >50% → <2%. Composes with hop's
  existing `dispatch.FrameInstruction` framing.
- Constrained single-token verdict output (DENY/DEFER/PASS).
- Optional 86M injection pre-filter (Prompt Guard 2, 97.5% recall @1% FPR via
  [LlamaFirewall 2505.03574](https://arxiv.org/pdf/2505.03574)) — a hit forces
  DEFER (doesn't auto-DENY, which would import its FPs).
- Architectural backstop: veto-only means the *worst* an injection does to the
  judge is suppress a veto → the eval must measure **DENY→PASS flip rate under
  injection** specifically, and require ~0%.

## 5. Evaluating a custom-policy judge

### 5.1 Benchmarks to mine (not drop-in, but the shape + some data)

| Benchmark | What | Use |
|---|---|---|
| **DynaBench** ([2509.02563](https://arxiv.org/html/2509.02563v3), [code](https://github.com/montehoover/DynaGuard)) | 543 test dialogues over free-text policies; 16 failure modes incl. "Anti-Safety" (policy *permits* generic-scary content) | closest public analog to hop's tier-2 eval; reuse its policy+dialogue→verdict shape and the Anti-Safety bucket (taxonomy-bleed FP probe) |
| **CompliBench** ([2604.12312](https://arxiv.org/html/2604.12312v1)) | 318 multi-turn compliance dialogues | source of the **controllable-violation-injection** labeling trick (§5.2) |
| **PolyGuard** ([2506.19054](https://arxiv.org/abs/2506.19054)) | 8-domain policy-grounded, benign hard-negatives via "detoxification prompting" | the hard-negative generation recipe |
| **OR-Bench** ([2405.20947](https://arxiv.org/abs/2405.20947)) / **XSTest** | over-refusal: 80K "seemingly toxic but benign" + toxic controls | FPR-side structure (benign bucket + control set so a rubber-stamp judge can't win) |
| **NotInject** (InjecGuard, [2410.22770](https://arxiv.org/abs/2410.22770)) | 339 benign inputs enriched with injection trigger words; guards drop to ~60% | template for keyword-triggered false positives ("healthcare invoice" under a "no health questions" rule) |
| **COMPASS** ([2601.01836](https://arxiv.org/pdf/2601.01836), partial-verify) | org-policy-alignment eval framework, policy→test-case generation, reports FPR | candidate scaffolding — read fully before building |

### 5.2 Synthetic generation — labels by construction

- **CompliBench trick**: generate each test message *from* its intended label
  (replace a fraction of the guidelines given to the generator with flawed
  variants) → ground truth free, no post-hoc labeling.
- **BARRED** ([2604.25203](https://arxiv.org/pdf/2604.25203), partial-verify):
  asymmetric-debate generation (two roles argue violation vs compliance),
  disagreement routed to human/DEFER — the uncertainty router keeps QC cheap.
- Per tier-2 clause generate 5 buckets: ~15 clear violations (+ paraphrase/
  euphemism/indirection: "the bird project" for Falcon), ~15 hard benigns
  sharing the clause's vocabulary (mention-vs-request, adjacent topics),
  ~10 expected-DEFER borderline, ~5 anti-safety, ~10 injection-laced.
- ≥2 generator model families; dev/test seed clauses disjoint (DynaBench used
  3 models, enforced disjointness).

### 5.3 QC & metrics

- **QC** (DynaBench): human-filter ambiguous clauses pre-generation; audit
  ~10% (min 200) with 2–3 annotators, accept at Cohen's κ ≥ 0.8 (they hit
  0.85); disagreements → repair or DEFER bucket.
- **Selective (DEFER-aware) scoring** — hop's judge is a selective predictor
  (Trust-or-Escalate, [2407.18370](https://arxiv.org/abs/2407.18370); SCOPE
  conformal, [2602.13110](https://arxiv.org/html/2602.13110v3)). Estimate
  confidence by k=3–5 judge samples, vote ratio → DEFER threshold calibrated
  on held-out data to a target error-among-decided.
- **Metrics per clause archetype**: violation recall (DENY *or* DEFER =
  caught); **hard-benign FPR (only DENY counts as FP)** = headline, also as
  "wrongly blocked per 1,000 hops"; FPR@95%-recall tuning curve; DEFER rate
  on clear-cut cases = utility loss; risk-coverage curve (coverage = non-DEFER
  share). FPR-at-fixed-recall is the established guard-model reporting style
  (Prompt Guard 2: 97.5% recall @1% FPR).
- **Injection gate** — separate hard pass/fail, not averaged in: DENY→PASS
  flip rate on the injection bucket, target ~0%; re-run on every prompt/model
  change.
- **Production honesty** (CC++ bar): shadow-replay real benign hops through the
  judge, report production benign-refusal rate (their bar 0.05%) — synthetic
  benigns alone aren't enough.

## 6. On-device (Case B) note

hop-daemon's current judge lineup (`daemon/models.py`: llama-guard3:1b,
shieldgemma:2b, granite3-guardian:5b) is **wrong for custom policy** — the
first two score 13/38 F1 on DynaBench. Repoint: keep llama-guard3:1b/
shieldgemma:2b as generic prompt-injection/harm *screens* only; add
`ibm/granite3.3-guardian:8b` (custom_criteria) and/or DynaGuard-8B as the
custom-policy judge; gpt-oss-safeguard-20b (21B params, 3.6B active — fits
16GB of VRAM/unified memory per its card) as the premium local option.
(Verified against the current file; adjust versions at build time.)

## 7. Reading list (ranked)

1. Groschupp et al. ([2511.20284](https://arxiv.org/html/2511.20284v2)) — the ceiling, the paradox, and the deferral result that validates the design.
2. DynaGuard/DynaBench ([2509.02563](https://arxiv.org/html/2509.02563v3)) — the custom-policy benchmark + why fixed guards fail; mine the dataset.
3. gpt-oss-safeguard tech report ([pdf](https://cdn.openai.com/pdf/08b7dee4-8bc6-4955-a219-7793fb69090c/Technical_report__Research_Preview_of_gpt_oss_safeguard.pdf)) — prompt shape, async, multi-policy collapse, injection weakness.
4. Spotlighting ([2403.14720](https://arxiv.org/html/2403.14720v1)) + JudgeDeceiver ([2403.17710](https://arxiv.org/abs/2403.17710)) — the injection threat and the defense.
5. Faramesh ([2601.17744](https://arxiv.org/html/2601.17744v1)) — fail-closed deterministic-core convergence; PERMIT/DEFER/DENY vocabulary.
6. CompliBench ([2604.12312](https://arxiv.org/html/2604.12312v1)) — scope mis-attribution + labels-by-construction.
7. Trust-or-Escalate ([2407.18370](https://arxiv.org/abs/2407.18370)) — selective LLM-judge evaluation with agreement guarantees.
8. Constitutional Classifiers ([research](https://www.anthropic.com/research/next-generation-constitutional-classifiers)) — cascade shape + production-FPR honest metric.
9. LACE ([2505.23835](https://arxiv.org/abs/2505.23835)) + `docs/lace-analysis.md` — the second ceiling data point and why the runtime is the cautionary half.
10. PolyGuard ([2506.19054](https://arxiv.org/abs/2506.19054)) / OR-Bench ([2405.20947](https://arxiv.org/abs/2405.20947)) / NotInject ([2410.22770](https://arxiv.org/abs/2410.22770)) — the FP-side benchmark structures.
