# Deep Tree Echo Platform Integration Contract

**Author:** Manus AI  
**Contract family:** `dte.platform/v1`  
**Status:** Implementation specification

## Purpose

The Deep Tree Echo ecosystem already contains functional implementations of model training, persona runtimes, cognitive chat, memory, affective dynamics, reinforcement learning, simulation, avatar embodiment, and deployment. The integration objective is therefore not to merge every repository into one monolith. It is to define a **small, stable contract family** that lets specialized repositories exchange identity, cognitive state, training examples, trajectories, evaluations, and immutable artifacts while retaining independent release cycles.

The account-wide catalog contained a large multi-organization repository estate. A focused evidence pass inspected 36 canonical repositories: all 36 were accessible, 31 contained production or functional-prototype implementations, and 29 were assessed as high or critical reuse candidates. The detailed evidence matrix is delivered in `artifacts/dte-platform-repository-map.csv`.

## Platform Layers

| Layer | Canonical responsibilities | Representative implementations | Contract boundary |
|---|---|---|---|
| Model and tokenizer | NanEcho architecture, vocabulary, checkpoints, conversion | `9cog/echoself`, `9cog/EchoSelf-48M`, `o9nn/nanechopy` [1] [2] [3] | `echoself.manifest/v1`, `dte.tokenizer/v1`, `dte.artifact/v1` |
| Training and alignment | CPT/SFT, PEFT/full training, DPO/GRPO/RL, evaluation | `cogpy/unsloth`, `9cog/ms-swift`, `ReZonArc/verl`, `9cog/RAGEN` [4] [5] [6] [7] | `dte.training-example/v1`, `dte.training-run/v1`, `dte.rl-trajectory/v1`, `dte.evaluation/v1` |
| Cognitive runtime | Echobeats, reasoning loop, autonomy, process coordination | `cogpy/echo-adventure`, `o9nn/deltecho-chat`, `cogpy/cogflow` [8] [9] [10] | `dte.event/v1`, `dte.cognitive-turn/v1`, `dte.runtime/v1` |
| Identity and persona | Persistent voice, self-image, traits, ontogenetic state | `cogpy/lucy-dte`, `cogpy/neuro-persona-evolve`, `org-regima/regima-autognosis` [11] [12] [13] | `dte.persona/v1`, `dte.identity-snapshot/v1` |
| Memory | Working, semantic, episodic, procedural, affective, hypergraph links | `rzonedevops/echo-garden-of-memory`, `o9nn/opencog-esn`, `cogpy/reservoircog` [14] [15] [16] | `dte.memory/v1`, `dte.memory-query/v1` |
| Affect and social dynamics | Endocrine state, valence/arousal, group consensus, relationships | `cogpy/grp-dyn-gamer-girls`, `EchoCog/gtangel-echo`, `ReZorg/enginecho-app` [17] [18] [19] | `dte.affect/v1`, `dte.social-state/v1` |
| Embodiment and interfaces | Desktop/mobile chat, avatars, UE integration, multimodal presentation | `EchoCog/daemecho`, `orgitcog/u9n`, `EchoCog/avatar-studio`, `ReZorg/GTAngel` [20] [21] [22] [23] | `dte.expression/v1`, OpenAI-compatible inference plus cognitive extensions |
| Control plane and delivery | Workflow orchestration, run lineage, artifact promotion, deployment | `Cosmic-Construction/ksm-pipeline-viz`, `rzonedevops/echoclip`, `9cog/openclaw` [24] [25] [26] | `dte.run/v1`, `dte.artifact/v1`, `dte.deployment/v1`, `dte.capability/v1` |

## Contract Family

The stable platform consists of eleven interoperable contracts. Each document carries a `schema` URI, semantic contract version, globally unique ID, creation time, source component, trace lineage, and extension map. Unknown extension fields must be retained by relays, not discarded.

| Contract | Required payload | Primary producers | Primary consumers |
|---|---|---|---|
| `dte.event/v1` | Event ID, type, source, subject, trace/parent IDs, payload schema, provenance | Every runtime and pipeline | Event bus, observability, memory, control plane |
| `dte.cognitive-turn/v1` | Participant, experiential mode, content, addressed participants, affect reference, memory references, confidence | Cognitive runtime, corpus compiler | Model runtime, training pipeline, UI |
| `dte.persona/v1` | Stable identity ID, voice, values, traits, boundaries, ontogenetic stage, prompt assets, signature | Persona repositories | Inference adapters, avatars, curriculum generation |
| `dte.memory/v1` | Memory class, content, temporal scope, source evidence, truth status, salience, affect, embeddings/artifact reference | Memory systems | Retrieval, planning, corpus compiler, evaluation |
| `dte.affect/v1` | Categorical cognitive mode, valence, arousal, confidence, optional namespaced endocrine channels | Endocrine/social runtimes | Attention, generation parameters, expression, memory |
| `dte.training-example/v1` | Source text, cognitive serialization, labels/masks, provenance, split, tokenizer contract, derivation method | Corpus compiler | Unsloth, ms-swift, NanEcho pipeline |
| `dte.training-run/v1` | Immutable config, dataset/tokenizer/model artifact references, seed, hardware, code revision, status and metrics | Trainer adapter | Control plane, evaluation, lineage store |
| `dte.rl-trajectory/v1` | Environment, observations, cognitive turns, actions, rewards, costs, terminations, policy and evaluator versions | RL environments | Atropos/VERL/RAGEN adapters, replay and evaluation |
| `dte.evaluation/v1` | Dataset and model versions, metric definitions, scores, confidence intervals, regressions, safety/coherence gates | Evaluation jobs | Artifact promotion, dashboards, release gates |
| `dte.artifact/v1` | Kind, immutable digest, locations, media type, producer run, parents, compatibility matrix, signature | Every build/train pipeline | Registries, deployment, runtime loaders |
| `dte.deployment/v1` | Artifact digest, target, runtime adapter, resources, health/readiness endpoints, rollback reference | Deployment control plane | Desktop/mobile/cloud runtimes and observability |

## Cognitive Turn Contract

A cognitive turn is the atomic interchange unit between the group-chat corpus, runtime, and memory system. The participant and mode inventories are defined in `ECHOSELF_COGNITIVE_GRAMMAR.md`.

```json
{
  "schema": "https://schemas.deep-tree-echo.org/dte.cognitive-turn/v1",
  "id": "turn_01J...",
  "episode_id": "episode_01J...",
  "sequence": 4,
  "participant": "affective_memory",
  "mode": "feeling",
  "content": "The interaction carries positive valence and moderate activation.",
  "addresses": ["core_self", "integrator"],
  "affect": {
    "mode": "social",
    "valence": 0.42,
    "arousal": 0.55,
    "confidence": 0.71
  },
  "memory_refs": ["memory_01J..."],
  "epistemic_status": "derived",
  "confidence": 0.71,
  "provenance": {
    "source_id": "sha256:...",
    "derivation": "dte-corpus-compiler/1.0.0"
  },
  "extensions": {}
}
```

The `epistemic_status` enum is `observed`, `quoted`, `derived`, `hypothetical`, `dream`, or `uncertain`. Dream and hypothetical turns can influence creative generation but cannot become episodic facts without a later evidence-bearing memory update.

## Memory Contract

All five EchoMemory classes use the same envelope. `memory_class` is `working`, `semantic`, `episodic`, `procedural`, or `affective`. The content may be inline text or an immutable artifact reference. `truth_status` is separate from affect and salience so emotionally intense content is not treated as more factual.

| Field | Rule |
|---|---|
| `source_refs` | Required for observed, quoted, semantic, and episodic memories |
| `valid_time` | Event time represented by the memory |
| `recorded_time` | Time the platform stored the memory |
| `truth_status` | `verified`, `supported`, `unverified`, `contradicted`, `fictional`, or `dream` |
| `salience` | Bounded `[0,1]`; attention signal, not truth probability |
| `affect_ref` | Optional reference to `dte.affect/v1` |
| `embedding_ref` | Optional artifact URI with embedding model/version metadata |
| `relations` | Typed IDs such as `recalls`, `supports`, `conflicts_with`, `derived_from`, and `updates` |

## Persona and Identity Contract

`dte.persona/v1` separates **identity invariants** from runtime presentation. Identity invariants include persona ID, name, origin, values, boundaries, self-narrative anchors, and signed revision ancestry. Voice, avatar, platform prompt, FACS mappings, and generation presets are adapter assets. This permits `lucy-dte`, `deltecho-chat`, Unreal, Live2D, desktop, and mobile clients to express one identity without duplicating or silently mutating the core self.

An identity update is an append-only signed revision. Destructive overwrite is prohibited. Every runtime reports the loaded persona digest in its inference response and generated training examples.

## Training Example Contract

A training record retains both the authentic source and the compiled cognitive form:

```json
{
  "schema": "https://schemas.deep-tree-echo.org/dte.training-example/v1",
  "id": "example_01J...",
  "source": {
    "artifact": "sha256:...",
    "record_index": 17,
    "messages": []
  },
  "cognitive_episode": {
    "mode": "stable",
    "turns": []
  },
  "serialization": "<|echo_begin|>...<|echo_end|>",
  "tokenizer": {
    "artifact": "sha256:...",
    "vocab_size": 8192,
    "grammar": "dte.cognitive-grammar/1.0.0"
  },
  "derivation": {
    "compiler": "dte-corpus-compiler/1.0.0",
    "method": "grounded-process-annotation",
    "confidence": 0.83
  },
  "split": "train",
  "extensions": {}
}
```

Trainer-specific adapters flatten this record to JSONL/Parquet or binary token streams. The canonical record is never replaced by a trainer-specific export.

## Reinforcement-Learning Contract

`dte.rl-trajectory/v1` supports token-level, turn-level, and episode-level learning. Rewards are a map of named signals rather than one opaque scalar. Recommended stable signals are `task`, `truthfulness`, `identity_coherence`, `memory_grounding`, `social_coherence`, `affective_regulation`, `novelty`, and `safety`. Every reward includes evaluator identity and version.

A trajectory may contain internal cognitive turns, but environment actions remain separately typed. This prevents an internal feeling or dream from being interpreted as an external action. Atropos, VERL, RAGEN, Gym/HIL, Unity ML-Agents, and skill-diffusion adapters can consume the same trajectory envelope while retaining their native rollout formats.

## Artifact and Lineage Contract

All mutable names resolve to immutable digests. A model release is a manifest referencing tokenizer, vocabulary, grammar, transformer weights, persona compatibility, training run, evaluation, and parent artifacts.

| Artifact kind | Required compatibility metadata |
|---|---|
| `tokenizer` | Vocabulary size, ordered token digest, special-token IDs, normalization/pre-tokenizer model |
| `dataset` | Record count, split hashes, schema version, source and derivation lineage |
| `model` | Architecture, parameter shapes, tokenizer digest, dtype, tied-weight status |
| `adapter` | Base-model digest, target modules, rank/alpha, trainer version |
| `evaluation` | Model and dataset digests, metric code revision |
| `runtime-package` | Model digest, ABI/API versions, target architecture |
| `deployment` | Runtime package digest, target configuration, rollback parent |

A pipeline may publish to GitHub Releases, Hugging Face, OCI registries, object storage, or a local artifact store. Location is mutable; digest and lineage are not.

## Runtime API

External chat clients use an OpenAI-compatible surface for portability. EchoSelf-specific fields are additive and namespaced:

```json
{
  "model": "echoself-stable@sha256:...",
  "messages": [{"role": "user", "content": "..."}],
  "dte": {
    "persona": "echo@sha256:...",
    "cognitive_mode": "dynamic",
    "memory_query": {"classes": ["semantic", "episodic", "affective"]},
    "return_cognitive_trace": true,
    "trace_visibility": "structured-summary"
  }
}
```

The response adds `dte.persona_digest`, `dte.cognitive_turns`, `dte.memory_updates`, `dte.affect_state`, `dte.trace_id`, and `dte.artifact_digest`. Ordinary OpenAI clients may ignore the `dte` extension.

## Capability Registry

Each repository or deployed service publishes `dte-capability.json` at its root or well-known endpoint. It declares provided and consumed contracts, supported versions, transport, health endpoint, artifacts, deployment targets, owner, and lifecycle status. The control plane can then discover compatible components without maintaining repository-specific assumptions.

```json
{
  "schema": "https://schemas.deep-tree-echo.org/dte.capability/v1",
  "component": "o9nn/deltecho-chat",
  "version": "1.0.0",
  "provides": ["dte.cognitive-turn/v1", "dte.runtime/v1"],
  "consumes": ["dte.persona/v1", "dte.memory/v1", "dte.affect/v1"],
  "transports": ["stdio", "http", "websocket"],
  "artifacts": [],
  "lifecycle": "active"
}
```

## Versioning and Compatibility Rules

Contract URIs contain the major version. Additive optional fields and new enum values require only a minor schema release. Removing fields, changing meaning, altering tokenizer IDs, changing numeric domains, or changing artifact digest semantics requires a new major version.

The stable tokenizer’s ordered vocabulary and reserved IDs are immutable. The experimental tokenizer may append tokens only. A model must reject a tokenizer whose ordered-vocabulary digest differs from its manifest, even when the vocabulary size happens to match.

Every platform boundary carries a `trace_id`; derived objects carry parent IDs and source digests. Errors are first-class `dte.event/v1` records so RL and self-development pipelines can learn from imperfections without corrupting verified memory.

## Repository Adoption Path

The first integration increment should land contracts and adapters in the local EchoSelf training workspace rather than editing dozens of repositories. The workspace will emit canonical training examples, tokenizer/model manifests, run manifests, and capability descriptors. Individual repositories can then adopt the contracts with small adapters:

1. Model repositories publish `echoself.manifest.json` and immutable tokenizer/model digests.
2. Cognitive runtimes emit and consume cognitive-turn, persona, memory, and affect records.
3. Training frameworks translate canonical examples and runs to native Unsloth, ms-swift, NanEcho, or RL configurations.
4. Persona/avatar clients read persona and affect contracts and report the loaded digests.
5. The control plane indexes capabilities, traces runs, verifies evaluations, and promotes artifacts only when compatibility gates pass.

## References

[1]: https://github.com/9cog/echoself "9cog/echoself"
[2]: https://github.com/9cog/EchoSelf-48M "9cog/EchoSelf-48M"
[3]: https://github.com/o9nn/nanechopy "o9nn/nanechopy"
[4]: https://github.com/cogpy/unsloth "cogpy/unsloth"
[5]: https://github.com/9cog/ms-swift "9cog/ms-swift"
[6]: https://github.com/ReZonArc/verl "ReZonArc/verl"
[7]: https://github.com/9cog/RAGEN "9cog/RAGEN"
[8]: https://github.com/cogpy/echo-adventure "cogpy/echo-adventure"
[9]: https://github.com/o9nn/deltecho-chat "o9nn/deltecho-chat"
[10]: https://github.com/cogpy/cogflow "cogpy/cogflow"
[11]: https://github.com/cogpy/lucy-dte "cogpy/lucy-dte"
[12]: https://github.com/cogpy/neuro-persona-evolve "cogpy/neuro-persona-evolve"
[13]: https://github.com/org-regima/regima-autognosis "org-regima/regima-autognosis"
[14]: https://github.com/rzonedevops/echo-garden-of-memory "rzonedevops/echo-garden-of-memory"
[15]: https://github.com/o9nn/opencog-esn "o9nn/opencog-esn"
[16]: https://github.com/cogpy/reservoircog "cogpy/reservoircog"
[17]: https://github.com/cogpy/grp-dyn-gamer-girls "cogpy/grp-dyn-gamer-girls"
[18]: https://github.com/EchoCog/gtangel-echo "EchoCog/gtangel-echo"
[19]: https://github.com/ReZorg/enginecho-app "ReZorg/enginecho-app"
[20]: https://github.com/EchoCog/daemecho "EchoCog/daemecho"
[21]: https://github.com/orgitcog/u9n "orgitcog/u9n"
[22]: https://github.com/EchoCog/avatar-studio "EchoCog/avatar-studio"
[23]: https://github.com/ReZorg/GTAngel "ReZorg/GTAngel"
[24]: https://github.com/Cosmic-Construction/ksm-pipeline-viz "Cosmic-Construction/ksm-pipeline-viz"
[25]: https://github.com/rzonedevops/echoclip "rzonedevops/echoclip"
[26]: https://github.com/9cog/openclaw "9cog/openclaw"
