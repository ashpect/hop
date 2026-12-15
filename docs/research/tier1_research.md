# tier1_research — the deterministic compiler: research input

> System-input doc, 2026-07-14. Everything the tier-1 (deterministic) policy
> compiler's design rests on: literature, techniques, **datasets (every URL
> below was fetched and verified on 2026-07-14 by an adversarial check pass —
> exceptions marked)**, and the evaluation methodology. The build spec that
> consumes this doc is `docs/tier1_implementation.md`. Companions:
> `docs/policy.md` (layer design), `docs/lace-analysis.md` (LACE deep-dive),
> `docs/tier1-compiler.md` (architecture sketch this doc supersedes on
> research detail).

## 1. Problem statement

Tier 1 parses one English policy clause into a deterministic **forbid
triplet** over the receiver's typed catalog:

```
(sender | anyone,  resource_type:verb,  optional time-window)
```

with the product promise "**enforced exactly, every time**" — so the compiler
must produce **zero false positives** (a tier-1 rule that doesn't mean what
the clause meant). When in any doubt it demotes: tier 2 (runtime judge,
veto-only) or tier 3 (refused with reason). Demotion is always safe; wrong
tier-1 is never acceptable.

Formally this is **selective prediction** (Geifman & El-Yaniv,
[arXiv:1705.08500](https://arxiv.org/abs/1705.08500)): "answer" = emit a
triplet, "abstain" = demote. Coverage = tier-1 compile rate; selective risk =
miscompile rate among emitted triplets. hop fixes risk ≈ 0 and grows
coverage — never the reverse.

## 2. What the literature establishes

**Raw LLM generation plateaus ≈80% on unconstrained text; every ≈99–100%
claim = tight schema + mechanical verification + abstention.**

| System | Setting | Number | Lesson |
|---|---|---|---|
| RAGent ([2409.07489](https://arxiv.org/abs/2409.07489)) | unconstrained org documents | 77.9% gen F1 → 80.6% after verify-refine | the honest open-text ceiling |
| LACE ([2505.23835](https://arxiv.org/abs/2505.23835)) | schema-constrained smart home | raw 0.96–0.99 → **1.00 after NLI+repair loop** | the verification loop closes the gap |
| DePLOI/IBAC ([2402.07332](https://arxiv.org/html/2402.07332v3)) | NL→SQL grants | F1 ≈ 0.99 | tight output space does the work |
| NLAC ([2606.06726](https://arxiv.org/html/2606.06726v1)) | network ACLs | 98.7% with embedding-similarity context pruning; per the paper's abstract, some models fall below 20% on larger networks without it | context discipline is make-or-break |
| Prose2Policy ([2603.15799](https://arxiv.org/abs/2603.15799)) | NL→Rego pipeline | 95.3% compile; **82.2% positive / 98.9% negative test-pass** | its positive-side semantic number sits at the ~80% plateau — what transfers is the negative-test machinery (the FP meter), not the headline |

hop's setting (per-clause input, catalog of ~6 types + custom, forbid-only,
no effect choice) is tighter than all of these — LACE-class numbers are
realistic **for the system**, never for the bare model.

## 3. Technique research

### 3.1 Constrained decoding (the generation layer)

- **Anthropic structured outputs are GA** (`output_config.format`,
  json_schema; strict tool use via `strict: true`): "guarantee schema-compliant
  responses through constrained decoding", supported on `claude-haiku-4-5`
  (hop's sampler default). Enum values supported (strings/numbers/bools/null).
  [docs](https://platform.claude.com/docs/en/build-with-claude/structured-outputs.md)
- **Three escape hatches, all must be handled**: `stop_reason: refusal`
  (output may ignore the schema), `stop_reason: max_tokens` (truncated), and
  the **enum-casing caveat** — "Claude may return a value that differs from
  your schema only in capitalization"; docs say compare case-insensitively.
  Unsupported schema features 400 (recursive schemas, min/max, minLength…).
- **Grammar compile & cache**: first use of a schema compiles a grammar
  (extra latency), cached 24h from last use; complexity limits (20 strict
  tools, 24 optional params, 16 anyOf unions). Per-receiver enum schemas are
  fine if the schema **structure** is constant and only enum lists vary; do
  NOT encode the (type,verb) cross-dependency in anyOf — validate in Go.
- **The guarantee is syntax-only, and even that is untrusted in the
  ecosystem**: JSONSchemaBench
  ([2501.10868](https://arxiv.org/html/2501.10868v1)) found shipped engines
  producing schema-violating output despite the guarantee (XGrammar 38
  under-constrained failures, Outlines 8, Guidance 1). Re-validate raw output
  in Go regardless of vendor.
- **The dominant residual failure class is "schema-valid but wrong"**: the
  Constraint Tax study ([2605.26128](https://arxiv.org/abs/2605.26128))
  measured hard constraints raising schema validity 61.5%→100% while accuracy
  fell 19.7%→11.0% and wrong-but-valid rose 49.5%→88.9% (small models; the
  class, not the magnitude, transfers). Prescriptions: **constrain late**
  (free-text analysis field before the constrained slots) and report schema
  validity / accuracy / wrong-valid as separate metrics.
- **Constraints help classification-shaped tasks**: "Let Me Speak Freely?"
  ([2408.02442](https://arxiv.org/html/2408.02442v1)) found JSON-mode *better*
  for classification (restricted answer space); the reasoning-degradation
  half was rebutted with matched prompts by
  [dottxt](https://blog.dottxt.ai/say-what-you-mean.html) and contradicted by
  JSONSchemaBench (+3% with constraints). hop's compile is
  classification-shaped.
- **Dynamic per-request schemas** are the known hard case engine-side
  (XGrammar-2, [2601.04426](https://arxiv.org/html/2601.04426)); as an API
  consumer hop inherits the mitigation via the 24h grammar cache — one
  compile per distinct catalog per day of use, an authoring-time cost.

### 3.2 Evidence spans (gate G1)

- **Citations API and structured outputs are mutually exclusive** — documented
  400 when combined
  ([citations docs](https://platform.claude.com/docs/en/build-with-claude/citations.md)).
  So spans go **in the schema** as a string field, verified mechanically.
- The published pattern ([LangExtract dissection](https://shanechang.com/p/demystifying-text-anchoring-langextract/)):
  never ask the model for character indices (models can't count characters);
  ask for the verbatim substring, then align: NFC unicode normalization +
  whitespace collapse + **exact substring match**. Under zero-FP, fuzzy
  matches are NOT accepted for tier-1 — an inexact span means paraphrase →
  demote. Fuzzy alignment (SequenceMatcher ≥0.85) is a harness diagnostic
  only (near-miss vs fabricated).

### 3.3 The round-trip equivalence gate (G3) — the load-bearing verifier

- **Direct precedent**: LACE reconstructs each tuple into a sentence via a
  fixed template and checks equivalence with "an advanced AI model
  specialized in NLI" — no named model, no threshold; result 0.96–0.99 → 1.00
  ([paper](https://arxiv.org/html/2505.23835)). hop copies the shape, picks
  its own operating point.
- **Never use embeddings/cosine anywhere in this gate** — LACE's own finding:
  "are allowed" vs "are not allowed" score near-identical in cosine space.
- **Bidirectional entailment is the established equivalence protocol**:
  Kuhn/Gal/Farquhar ([2302.09664](https://arxiv.org/abs/2302.09664), Nature
  follow-up [PMC11186750](https://pmc.ncbi.nlm.nih.gov/articles/PMC11186750/))
  — A ≡ B iff A⊨B and B⊨A; both LLM judges and DeBERTa-MNLI implementations
  published; LLM judges agreed with humans at least as well on short text.
- **Negation is where NLI models die — the reason G3 needs a deterministic
  Layer 0**: ScoNe ([2305.19426](https://ar5iv.labs.arxiv.org/html/2305.19426))
  — DeBERTa fine-tuned on MNLI/ANLI/Fever-NLI (i.e. a strong mix, just no
  negation-focused data) scores **5%** on scoped negation; MoNLI+ScoNe
  fine-tuning lifts it to 100%. davinci-003 in-context: 69%/43% on scoped
  conditions, statistically the "ignore the negation" baseline. Plus dataset
  artifacts ([Poliak 1805.01042](https://arxiv.org/abs/1805.01042), HANS):
  high lexical overlap biases toward ENTAILMENT (exactly the clause↔template
  situation) and negation tokens bias toward CONTRADICTION. Mitigation
  stack: (a) deterministic token-level negation/quantifier diff — the
  normative token list lives in `tier1_implementation.md` G3 (`not, never,
  only, except, no one, anyone, until, after, unless`); an unmatched token
  between clause and triplet ⇒ demote, no model consulted; (b) bidirectional
  requirement;
  (c) ScoNe/NaN-NLI-style minimal pairs in the harness
  ([NaN-NLI 2210.03256](https://arxiv.org/abs/2210.03256)) scored on
  flip-detection with a 100% target.
- **Model options**: DeBERTa-v3-large NLI (0.4B, MIT; MNLI 91.2 but ANLI-r3
  64 — adversarial inputs break it a third of the time)
  [HF](https://huggingface.co/MoritzLaurer/DeBERTa-v3-large-mnli-fever-anli-ling-wanli);
  ModernBERT-class encoders match DeBERTa-v3-large's aggregate NLI at ~20%
  higher throughput (parity+speed numbers are finecat-nli-l's;
  [tasksource/ModernBERT-large-nli](https://huggingface.co/tasksource/ModernBERT-large-nli)
  is the other reference card — encoder choice is not the risk axis); MiniCheck
  (GPT-4-level grounding checks at 400× lower cost; also the synthetic
  hard-negative recipe) [2404.10774](https://arxiv.org/abs/2404.10774).
- **Deployment verdict for v1**: LLM API judge (Haiku) — ≈$0.002/clause for a
  bidirectional check, 1–3s, zero new infrastructure; a local NLI sidecar
  (hugot/ONNX, <50ms CPU) works but adds a CGO-or-sidecar deployable for a
  low-volume authoring path
  ([hugot](https://github.com/knights-analytics/hugot),
  [pricing](https://platform.claude.com/docs/en/about-claude/pricing)).
- **Equivalence vs safe over-approximation — get the direction right**: a
  deliberately broader forbid is safe in a forbid-only system but fails
  strict equivalence. For prohibitions, **the broader statement entails the
  narrower one**: back-translation "Nobody may open the door" (over-broad
  rule) ⊨ clause "don't let dana open the door after 10pm" — so an over-broad
  rule shows **template⊨clause only**. The mirror signature —
  clause⊨template only — means the compiled rule is *narrower* than the
  clause: an under-restrictive leak, the zero-tolerance failure. G3 is
  therefore a **three-way verdict**: EQUIVALENT (both directions ⊨, conf
  ≥0.9) → tier-1-eligible; SAFE-BROADER (**template⊨clause holds,
  clause⊨template fails**, delta confined to sender/time) → tier-1 with
  mandatory human confirm showing the delta; anything else — including
  clause⊨template-only — → demote. Both direction-signatures go into the
  harness as minimal pairs so the judge's direction handling is itself
  tested. (This corrects an inference in the original research note that had
  the directions inverted.)
- **Round-trip validation is an established family**: VeriTrans NL→logic
  ([2604.10341](https://arxiv.org/html/2604.10341v1)), DeepMind Round-Trip
  Correctness ([2402.08699](https://arxiv.org/abs/2402.08699)), and
  **AutoCedar** ([2607.03656](https://arxiv.org/abs/2607.03656)) —
  verifier-guided NL→**Cedar** synthesis; read before building the compiler,
  same target language.

### 3.4 Self-consistency & calibration (gate G2)

Agreement across k independent samples is the standard consistency-based
uncertainty signal in the LLM literature (self-consistency, Wang et al.
[2203.11171](https://arxiv.org/abs/2203.11171); consistency-based
hallucination detection, e.g. RadFlag
[2411.00299](https://arxiv.org/pdf/2411.00299)). hop adopts it as a **design
choice** in its strictest form: k=3–5 compiles must agree **exactly** on the
structure; any disagreement = ambiguity = demote (a false demote costs
coverage, never safety). Once ~50–100 production labels exist, a tiny
logistic calibrator over the signals hop actually has — G2 agreement ratio,
G3 judge confidence, which-gate-failed pattern — tunes the demotion
threshold. (The Anthropic Messages API does not expose token logprobs, so
they are not an input.)

## 4. Datasets — verified catalog

Every row was URL-verified 2026-07-14 (fetch + content check) unless noted.

### 4.1 The LACE situation (the primary target)

- **LACE's artifacts are NOT public** (verified negatives: no link in paper,
  gh repo/code search zero hits, lab org github.com/BDS-SDU has no LACE repo,
  author homepage silent). Action: email the authors (Minghui Xu, Shandong
  Univ — minghuixu.com); paper is CC BY 4.0.
- **Reference [24] — the source of LACE's 300 policies — is RAGent**
  (verified verbatim from the LACE references). So "the house dataset from
  LACE" = ~300 RAGent-fold policies (general-domain, NOT IoT) + 200
  LLM-generated IoT policies. Which 300 rows is stated nowhere; faithful
  replication is impossible without author contact — hop reconstructs and
  documents its own sample (§5).

### 4.2 Primary corpora

| Dataset | What | Access | hop use |
|---|---|---|---|
| **RAGent folds** — [paperwave/RAGent](https://github.com/paperwave/RAGent) (official `accessframework/RAGent` is 404; this third-party mirror verified authentic by matching per-fold row counts to the paper) | sentence→structured ACP CSVs: `{input, acp, output{decision;subject;action;resource;purpose;condition}, origin}`. Measured rows: acre_acp 433, t2p_acp 341, ibm 114, cyber 104, collected 112, overall_acp 267; full folds incl. non-ACP negatives: acre 583, t2p 389, cyber 210, ibm 200, collected 140, overall 459 | public raw download; **NO license — archive now, don't redistribute derivatives without author contact** | the real-data seed: deny-rows → forbid-triplet positives; purpose/state conditions → **gold demotions**; acp=0 rows → tier-3 distractors |
| **RAGent verification set** ([data/verification](https://github.com/paperwave/RAGent/tree/main/data/verification)) | 29,611 rows (utrain 23,674 / uval 2,908 / utest 3,029, counted), 12 classes = correct + **11 error types** (wrong/missing decision, subject, action, resource, purpose, condition, ACR); `policies` column is python-literal, not JSON | public; same license caveat | the per-slot scoring rubric + the corruption recipe (decision-flip, component-swap/delete) for mass-producing hard negatives tier-1 must refuse |
| **RAGent vectorstores** ([data/vectorstores](https://github.com/paperwave/RAGent/tree/main/data/vectorstores)) | per-fold `{subjects,actions,resources,purposes,conditions}.json` entity lists (+FAISS in `*_index/` subdirs; **don't unpickle the .pkl from an untrusted mirror**) | public | synthetic receiver catalogs for catalog-grounding eval items |
| **HomeBench** ([BITHLP/HomeBench](https://github.com/BITHLP/HomeBench), ACL 2025) | 17,366 test items (counted): NL instruction → `room.device.method(args)` gold calls per home; `home_status_method.jsonl` = per-home device/verb catalogs; `unexist_device`/`error_input` labels | public; no license file | the **house catalogs** (door:open/close, light:on/off…) + ready-made catalog-mismatch (NotInCatalog → demote) cases |
| **He et al., USENIX Sec'18** ([page](https://www.usenix.org/conference/usenixsecurity18/presentation/he); direct fetch 403s — bot block; identity corroborated via NSF PAR) | 425-participant study: desired policies at **capability** granularity × 6 relationships (spouse…babysitter, visitor, neighbor) × context (time-of-day, location); in-paper default allow/deny matrix | paper-only (no raw data found) | the **labeling rubric** for house-dataset decisions — turns annotation into a citable standard |

### 4.3 Secondary / watch

| Dataset | Status | Note |
|---|---|---|
| **NLACBench** ([2606.06726](https://arxiv.org/html/2606.06726v1)) | pending release, **MIT promised** ("released upon publication") | closest published item shape to hop's row (NL→{subject, resource, effect, expiry}); its 50 scenarios × 3 abstraction × 3 style generation design is the phrasing-variation template. Watch it. |
| **CedarBench / AutoCedar** ([neselab/cedar-synthesis-engine](https://github.com/neselab/cedar-synthesis-engine)) | in-repo scenario folders (`policy_spec.md` + `.cedarschema` + reference `.cedar`); LICENSE = SPDX NOASSERTION | Cedar-native NL→policy scenarios — same target language as hop's v2 engine; use as private test material |
| **Role-Conditioned Refusals** ([klisura-code/LLM-Access-Control-Datasets](https://github.com/klisura-code/LLM-Access-Control-Datasets), [2510.07642](https://arxiv.org/abs/2510.07642); verified by direct repo fetch 2026-07-14, outside the main verify pass) | public, **MIT** — Spider/BIRD + RBAC GRANTs, ~55K user-query pairs (19.6K Spider + 35.8K BIRD) with PERMIT/DENY | adjacent task (decision, not compilation) — useful for tier-2/decision evals, clean license |
| **ABAC Lab** ([ABAC-Lab-Admin/ABAC-Lab](https://github.com/ABAC-Lab-Admin/ABAC-Lab), SACMAT'25) | public `.abac` files; 5 policies, 74 rules; 2 Decat-derived real-world sets | reverse-render rules→English for guaranteed-gold pairs; attribute conditions beyond hop's triplet = demotion cases |
| **SimuHome** ([holi-lab/SimuHome](https://github.com/holi-lab/SimuHome), ICLR'26) | public but **CC BY-NC-ND** — no derivative redistribution | Matter-protocol device/verb naming reference + time-window scenarios; private use only |
| AGentV DataPort ([page](https://ieee-dataport.org/documents/access-control-policy-generation-and-verification-datasets)) | **subscription-gated** (this is the follow-up AGentV release, not RAGent's) | skip — the GitHub mirror carries the substance |
| Text2Policy ([project page](https://sites.google.com/site/asergrp/projects/text2policy)) | page alive, download links dead | survives as the `t2p` fold in RAGent |
| Slankas/ACRE corpora | slankas.net hosts papers only (verify pass failed it as a dataset URL) | live only via RAGent folds + neselab redistributions |
| MuSimA ([tool page](https://facweb.iitkgp.ac.in/~shamik/tool.html#musima), sweep-verified only) | bespoke ABAC dataset generator | structure generator if we ever need synthetic ABAC at scale |
| IFTTT recipes (Ur et al. CHI'16, [UPOD](https://www.upod.io/datasets.html)) | **sweep-agent citation only — URL and attribution not independently verified**; confirm before use | trigger-action phrasing realism for house clauses |

### 4.4 The gap (why we must build)

**No public smart-home NL-policy corpus exists.** The Sensors 2023
"IoT policy" paper reused Slankas' org corpora
([PMC10536329](https://pmc.ncbi.nlm.nih.gov/articles/PMC10536329/)); the only
genuinely smart-home policy set (LACE's) is unreleased, and the closest
adjacent NL-preference set (Groschupp et al.
[2511.20284](https://arxiv.org/abs/2511.20284) — smartphone permissions, not
IoT) is unreleased too. hop's
house dataset fills a real hole — worth doing well and (license permitting)
publishing.

## 5. The hop-house dataset — reconstruction recipe

LACE-faithful in structure, hop-native in schema (full protocol in
`tier1_implementation.md` §6):

1. **Catalogs**: instantiate N houses from HomeBench `home_status_method.jsonl`
   inventories (`door:open/close`, `light:on/off/set_brightness`,
   `ac:set_temperature`…); cross-check verb naming against SimuHome's Matter
   clusters (reference only — ND license).
2. **Policies (~500)**: ~300 RAGent `*_acp` rows re-skinned onto household
   roles/devices (keep decision+condition structure; deny+condition rows give
   time-window triplets; document the sample) + ~200 LLM-generated IoT
   clauses replicating LACE's method — ≥2 model families, embedding-dedupe,
   each must reference a catalog device+verb; deliberately seed tier-1 traps:
   vague quantifiers, unresolvable referents, content-semantic clauses,
   verbs absent from the catalog (HomeBench `unexist_device` items ready-made).
3. **Gold labels**: two annotators independently record forbid-triplet OR
   demotion (tier + reason); **disagreement ⇒ automatic demotion** — the
   zero-FP rule operationalized at labeling time.
4. **Decisions (~1000 requests)**: per house, (sender-relationship,
   device:verb, time) requests, half policy-hitting; allow/deny labeled
   against the He et al. rubric, 2 annotators + adjudication, report IAA.
   Doubles as the tier-2 judge eval.

## 6. Evaluation methodology (how %passed/failed must be computed)

Distilled from text-to-SQL, slot-filling/DST, and selective-prediction
practice — full harness spec in `tier1_implementation.md` §5:

1. **Score semantics, not strings.** Spider's exact-set-match has a 2.5–8.1%
   false-negative rate from equivalent-but-different serializations
   ([2010.02840](https://arxiv.org/abs/2010.02840)); single-probe checking has
   the single-DB false-positive trap. Primary correctness = **decision
   equivalence on a distilled probe suite**: enumerate (test-roster senders ×
   catalog type:verb pairs × boundary timestamps — window edges, midnight
   crossings, DST) and require the compiled rule to render the same allow/deny
   as gold on every probe. hop's decision space is small enough to enumerate
   exhaustively — better than SQL fuzzing.
2. **Probe disagreement direction auto-classifies the failure**:
   under-restrictive (allows what gold denies) = the zero-tolerance red
   number; over-restrictive = availability cost; wrong-tier = routing error.
   Direction-split reporting per the abstention survey
   ([2407.18418](https://arxiv.org/html/2407.18418v3)).
3. **Headline = Coverage@Risk≈0**, the fixed-operating-point selective
   metric (Kamath [2006.09462](https://arxiv.org/abs/2006.09462)) — NOT
   AUACC/area metrics, which average over operating points hop never ships.
   All-or-nothing per item (JGA precedent,
   [2101.09374](https://ar5iv.labs.arxiv.org/html/2101.09374)); per-slot F1
   (sender / resource:verb / time-window) strictly diagnostic
   ([1902.10909](https://arxiv.org/abs/1902.10909)).
4. **Statistical honesty**: Wilson 95% CI on every proportion; one-sided
   Clopper-Pearson upper bound for the FP claim
   ([binomial CI](https://en.wikipedia.org/wiki/Binomial_proportion_confidence_interval));
   **rule of three** ([wiki](https://en.wikipedia.org/wiki/Rule_of_three_(statistics))):
   0 miscompiles / n answered ⇒ exact one-sided bound p ≤ 1−0.05^(1/n)
   (≈3/n): n=59 → ≤4.95%, n=299 → ≤0.997%, n=598 → ≤0.50%. Size the answered
   set ≥300 to claim 99%. Cluster SEs by
   clause-template/catalog and compare compiler versions by paired per-item
   differences (Anthropic error-bars guidance,
   [2411.00640](https://arxiv.org/html/2411.00640)).
5. **Report line format**:
   `N=500 | coverage 62% [58–66] | 0/310 miscompiles → FP ≤1.0% (95%, one-sided) | under-restrictive: 0 | over-demotion 11% | tier-routing confusion matrix + per-slot table attached`.

## 7. Reading list (ranked)

1. LACE ([2505.23835](https://arxiv.org/pdf/2505.23835)) — the verify loop; §
   our deep-dive `docs/lace-analysis.md`.
2. Test-suite execution accuracy ([2010.02840](https://arxiv.org/abs/2010.02840)) — the correctness definition hop transfers.
3. Constraint Tax ([2605.26128](https://arxiv.org/abs/2605.26128)) — the schema-valid-but-wrong class; constrain-late.
4. ScoNe ([2305.19426](https://ar5iv.labs.arxiv.org/html/2305.19426)) — why G3 needs the deterministic negation layer.
5. Semantic Uncertainty ([2302.09664](https://arxiv.org/abs/2302.09664)) — bidirectional entailment origin.
6. Anthropic structured outputs + citations docs ([1](https://platform.claude.com/docs/en/build-with-claude/structured-outputs.md), [2](https://platform.claude.com/docs/en/build-with-claude/citations.md)) — the exact API contract incl. casing caveat and the citations/structured-outputs 400.
7. RAGent ([2409.07489](https://arxiv.org/abs/2409.07489)) — datasets + the 11-error taxonomy.
8. AutoCedar ([2607.03656](https://arxiv.org/abs/2607.03656)) — verifier-guided NL→Cedar, same target language.
9. JSONSchemaBench ([2501.10868](https://arxiv.org/html/2501.10868v1)) — vendor guarantees are engineering claims.
10. Selective classification ([1705.08500](https://arxiv.org/abs/1705.08500)) + Anthropic error bars ([2411.00640](https://arxiv.org/html/2411.00640)) — the metric frame and the stats hygiene.
