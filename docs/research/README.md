# Papers read for hop

Read in July 2026 for two approaches that hop has dropped since: compiling a rule into a policy, and a model that judges each request. The full notes are in git history (`docs/research/tier1_research.md`, `docs/research/tier2_research.md`). `lace-analysis.md` is kept whole: it is the paper closest to hop.

## Rules written in plain language

| Paper | What it showed |
|---|---|
| [2505.23835](https://arxiv.org/abs/2505.23835), LACE | Plain language rules for a smart home. Near perfect once a check and repair loop runs on the model's output |
| [2409.07489](https://arxiv.org/abs/2409.07489), RAGent | Rules from free company documents. About 80% even after a repair step: free text is hard |
| [2402.07332](https://arxiv.org/abs/2402.07332), DePLOI | Plain language to database grants. A small, fixed output makes it work |
| [2510.07642](https://arxiv.org/abs/2510.07642), Role-Conditioned Refusals | Whether models keep to access rules by role. Its data has an open licence |
| [2511.20284](https://arxiv.org/abs/2511.20284), Groschupp et al. | Privacy wishes people wrote in plain language: the closest data set to hop's rules |

## Model output that can be trusted

| Paper | What it showed |
|---|---|
| [2501.10868](https://arxiv.org/abs/2501.10868), JSONSchemaBench | A schema guarantees the form, never the meaning |
| [2605.26128](https://arxiv.org/abs/2605.26128), Constraint Tax | The common failure that is left: valid in form, wrong in content |
| [2408.02442](https://arxiv.org/abs/2408.02442), Let Me Speak Freely? | A fixed form helps when the task is to choose, and hurts when it is to reason |
| [2402.08699](https://arxiv.org/abs/2402.08699), Round-Trip Correctness | Turn the result back into words and compare with the start |
| [1705.08500](https://arxiv.org/abs/1705.08500), [2006.09462](https://arxiv.org/abs/2006.09462) | Selective prediction: answer only when sure, else ask |

## A model as the judge, and attacks on it

| Paper | What it showed |
|---|---|
| [2403.17710](https://arxiv.org/abs/2403.17710), JudgeDeceiver | Planted text turns a model judge's verdict most of the time |
| [2403.14720](https://arxiv.org/abs/2403.14720), Spotlighting | Marking untrusted text so the model can tell it from instructions |
| [2505.03574](https://arxiv.org/abs/2505.03574), LlamaFirewall | A small filter for planted instructions, before the model |
| [2410.22770](https://arxiv.org/abs/2410.22770), InjecGuard | Such filters also stop honest text that only uses the same words |
| [2509.02563](https://arxiv.org/abs/2509.02563), DynaGuard | Judges with fixed categories fail on rules people write themselves |
| [2405.20947](https://arxiv.org/abs/2405.20947), OR-Bench | Measuring how often a model refuses what is fine |
| [2407.18370](https://arxiv.org/abs/2407.18370), Trust or Escalate | When a judge should pass the decision to a person |
