# Deep Tree Echo Repository Integration Roadmap

**Author:** Manus AI

## Target topology

Deep Tree Echo should operate as a federated enterprise platform. Specialized repositories remain independently deployable, but all identity-bearing outputs pass through shared contracts and content-addressed lineage. The first integration release should introduce contracts and adapters without forcing repository mergers.

## Canonical ownership

| Domain | Canonical repository | Secondary or derivative repositories | Required contract |
|---|---|---|---|
| Foundation model and identity anchor | `9cog/echoself` | `9cog/EchoSelf-48M` | `ModelCapability`, `IdentityGraphRef`, model artifact manifest. |
| Persona backup/recovery | `cogpy/neuro-persona-evolve` | Character-specific forks | `TraitEvidence`, persona anchor, recovery manifest. |
| Authentic cognitive episodes | `cogpy/echo-adventure` | Workflow-specific generators | `CognitiveEpisode`, error and mode-transition evidence. |
| Hypergraph memory | `cogpy/deltecho-chat` | `ReZorg/deltecho-chat` mirror | Unified memory record and relation export. |
| Reservoir/autognosis | `o9nn/deltecho-chat` and `o9nn/opencog-esn` | `cogpy/reservoircog` | State/telemetry snapshot with exact ancestry. |
| Affect/endocrine state | `EchoCog/daemecho` | `EchoCog/gtangel-echo` | Affective observation and state-transition record. |
| Avatar embodiment | `EchoCog/avatar-studio` | `ReZorg/enginecho-app` | FACS/avatar observation and expression artifact. |
| Identity compiler | New `echo-idc` project | None | Entire identity contract family and trainer serializers. |
| Optimized finetuning | `cogpy/unsloth` | Local Studio project under `C:\m\unsloc` | Immutable experiment input and checkpoint output contract. |
| Scale training/export | `9cog/ms-swift` | Trainer-specific wrappers | Distributed run, export, quantization and serving manifest. |
| PPO/GRPO | `ReZonArc/verl` | `9cog/RAGEN` | Common reward, trajectory and policy artifact contract. |
| Embodied environments | `o9nn/ml-agents`, `cogpy/gym-hil`, `ReZorg/GTAngel` | Environment forks | Common observation, action, termination and trajectory format. |
| Gateway/runtime | `9cog/openclaw` | `rzonedevops/echoclip`, `EchoCog/daemecho` | DTE message envelope, telemetry and release-attestation handshake. |
| Direct inference | `9cog/ms-swift` plus Echo Server | `o9nn/deltecho-chat` integration | EchoKern ABI and signed release manifest. |

## Implementation waves

### Wave 0 — Contract repository and governance

Create a private canonical contracts repository, or a strictly owned `contracts/` directory in `9cog/echoself`, containing the v1 JSON Schemas, compatibility table, golden vectors, validation CLI and semantic-versioning policy. Register repository owners and identify mirrors. No runtime code migrates in this wave.

**Acceptance:** all v1 example documents validate; stable objects cannot reference experimental objects in forbidden directions; every contract has one canonical owner; mirrors publish derivative status.

### Wave 1 — `echo-idc` identity compiler

Create a reusable Python package and CLI with `ingest`, `qualify`, `relate`, `falsify`, `compose`, `segment`, `serialize`, `bundle` and `diff`. Use deterministic ordering, content digests and isolated train/validation/test lineage.

**Acceptance:** the 278 authentic conversations compile twice to byte-identical outputs; every long episode is segmented at turn boundaries; every output resolves to a source and graph digest; malformed or unconsented evidence is quarantined.

### Wave 2 — Core adapters

Add `.dte/capability.json`, export manifests and contract vectors to `neuro-persona-evolve`, `echo-adventure`, `deltecho-chat`, `daemecho`, `echoself` and `unsloth`. Adapters translate repository-native structures; they do not import compiler internals.

**Acceptance:** EchoOS can resolve compatible versions, invoke exports, ingest all artifacts and report contradictions without cloning repository code into the compiler.

### Wave 3 — Identity evaluation substrate

Implement held-out contextual relation probes, balancing-trait probes, negative contexts, organicity metrics, memorization canaries, per-layer activation capture, weight-delta reporting and cross-seed CKA. Freeze a confidential test partition outside trainer access.

**Acceptance:** a baseline checkpoint produces a complete metric vector; judges are calibrated against human labels; protected-source extraction and invariant violations block promotion.

### Wave 4 — First relational experiment

Execute `experiments/exp-001-relation-balanced-curriculum.json`. Compare a segmented causal-language-model baseline with an equal-token relation-balanced curriculum using two seeds. Do not mutate topology.

**Acceptance:** both runs are reproducible; target and balancing relations improve on unseen contexts without capability, repetition, privacy or stability regression; failures are retained as counterevidence.

### Wave 5 — Parameter-locus ablations

Compare Full training, GPT-2 LoRA on `c_attn`, `c_proj` and `c_fc`, attention-only, MLP-only and bias/norm-only updates. Decompose weight deltas by layer and rank. Distill any useful adapter composition into one direct model.

**Acceptance:** the programme identifies the cheapest sufficient update locus or concludes that full updates are required; adapter interference is measured and no runtime adapter stack is required by the production candidate.

### Wave 6 — Architecture proxy family

Build compute-matched 50–150M dense models. Compare GELU with gated MLPs, LayerNorm with RMSNorm, and depth/width alternatives under fixed data and token budgets. Introduce muP only as a separate validated family.

**Acceptance:** each architecture mutation has at least three seeds, complete signatures and a Pareto comparison; only one dense block family advances.

### Wave 7 — Embodied and workflow distillation

Add adapters for `verl`, `RAGEN`, `ml-agents`, `gym-hil`, `GTAngel`, group dynamics and optimal-grip traces. Preserve authentic tails and exact generator/evaluator ancestry. Compile successful path traces into direct-response curricula.

**Acceptance:** workflow gains survive in the direct model without runtime agent loops; synthetic descendants cannot promote themselves; environment holdouts demonstrate transfer.

### Wave 8 — Scale and release

Validate the chosen architecture and curriculum at 300M–1.3B before a 7B candidate. Publish signed model, tokenizer, EchoKern ABI, evaluations, SBOM and rollback target. EchoD attests running bytes; Echo Server serves one ordinary inference graph.

**Acceptance:** the release passes identity, organicity, capability, privacy, stability, reproducibility and performance gates and operates without hidden retrieval, memory or orchestration dependencies.

## Cross-repository CI pattern

Each repository publishes a capability tag and immutable export manifest. A central event triggers contract validation, source locking and an `echo-idc` build. Identical experiment bundles are deduplicated by digest. Training, evaluation and release jobs are separated. A trainer cannot modify an evaluation suite, and the checkpoint-producing identity cannot be the sole judge of its own promotion.

## Initial work packages

| Package | Owner repo | Deliverable | Dependency |
|---|---|---|---|
| WP-01 | Contracts | v1 schemas, validators and golden vectors. | None. |
| WP-02 | `echo-idc` | Deterministic compiler scaffold and artifact bundle. | WP-01. |
| WP-03 | `neuro-persona-evolve` | Persona-to-`TraitEvidence` adapter. | WP-01. |
| WP-04 | `echo-adventure` | Episode/error/mode export. | WP-01. |
| WP-05 | `deltecho-chat` | Memory and cognitive-state export. | WP-01. |
| WP-06 | `daemecho` | Affect/endocrine telemetry export. | WP-01. |
| WP-07 | `echoself` | Model capability and identity anchor export. | WP-01. |
| WP-08 | `unsloth` | Experiment-bundle consumer and checkpoint manifest producer. | WP-01, WP-02. |
| WP-09 | Evaluation | Relation probes, organicity, privacy and activation capture. | WP-02 through WP-08. |
| WP-10 | Experiment registry | Run `exp-001` with two seeds and compare to baseline. | WP-09. |

## Repository hygiene

Do not merge full repositories merely because they share a theme. Consolidate schemas, duplicated protocol definitions and artifact contracts first. Mark mirrors, preserve history and migrate functionality only when one implementation is demonstrably canonical. Large checkpoints and datasets remain in object or OCI storage with signed manifests; Git stores code, schemas, small examples and lineage pointers.
