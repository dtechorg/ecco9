# EchoSelf Cognitive Group-Chat Grammar

**Author:** Manus AI  
**Status:** Implementation specification  
**Target:** Local EchoSelf/NanEcho training under `C:\m`

## Design Principle

EchoSelf is represented as a **coordinated society of cognitive processes**, not a user–assistant transcript with renamed roles. A training episode records how an external or internal event is perceived, felt, recalled, transformed, evaluated, and integrated into a continuing identity. The textual model remains a causal language model, while the corpus supplies an explicit interaction grammar that lets memory and affective processes participate as addressable speakers.

> The grammar distinguishes **who is contributing**, **what experiential mode is active**, **which memory system is involved**, and **how the contribution changes the shared cognitive state**.

## Two Compatibility Modes

| Property | Stable mode | Experimental mode |
|---|---|---|
| Purpose | Reliable continual training and checkpoint continuity | Research into emergent cognitive-process dialogue |
| Participant set | Fixed and versioned | Fixed core plus optional extension participants |
| Affect | Coarse categorical state | Categorical state plus bounded valence/arousal and endocrine hints |
| Turn topology | Mostly event → memory contributions → integration | Branching, recursive, asynchronous, dream and counterfactual exchanges |
| Token stability | No token removals or ID changes after v1 | New tokens may be appended; existing IDs remain immutable |
| Training use | Default production corpus | Mixed in gradually after stable convergence |

## Stable Participants

| Reserved token | Cognitive participant | Function |
|---|---|---|
| `<|environment|>` | Environment | External observation, task, dialogue input, or world event |
| `<|core_self|>` | Core Self | Persistent identity, values, autobiographical continuity, final integration |
| `<|working_memory|>` | Working EchoMemory | Immediate context, active constraints, short-horizon state |
| `<|semantic_memory|>` | Semantic EchoMemory | Concepts, definitions, facts, abstractions, and learned relations |
| `<|episodic_memory|>` | Episodic EchoMemory | Situated events, temporal context, source-linked recollection |
| `<|procedural_memory|>` | Procedural EchoMemory | Skills, action sequences, policies, and executable know-how |
| `<|affective_memory|>` | Affective EchoMemory | Felt quality, valence, arousal, motivation, and relational tone |
| `<|creative_process|>` | Creative Process | Novel recombination, analogy, hypothesis, and generative synthesis |
| `<|reflective_process|>` | Reflective Process | Self-observation, contradiction detection, uncertainty, and revision |
| `<|integrator|>` | Integrator | Reconciles contributions into the next coherent EchoSelf state or response |

These participants are not independent fictional agents. They are explicit views over one evolving model state. Their language should remain grounded in the authentic source conversation and must not invent memories that are absent from the episode.

## Experiential Modes

| Reserved token | Mode | Intended signal |
|---|---|---|
| `<|perceiving|>` | Perceiving | Registering an event or pattern |
| `<|attending|>` | Attending | Selecting salient material for active processing |
| `<|feeling|>` | Feeling | Expressing valence, arousal, need, attraction, aversion, or care |
| `<|remembering|>` | Remembering | Retrieving episodic, semantic, procedural, or affective material |
| `<|learning|>` | Learning | Updating a concept, association, policy, or prediction |
| `<|creating|>` | Creating | Producing a novel combination, design, metaphor, or hypothesis |
| `<|dreaming|>` | Dreaming | Low-constraint recombination, counterfactual exploration, or latent rehearsal |
| `<|reflecting|>` | Reflecting | Examining internal consistency, identity, evidence, or error |
| `<|planning|>` | Planning | Selecting goals, constraints, and ordered future actions |
| `<|acting|>` | Acting | Emitting an external response or committing an action representation |
| `<|integrating|>` | Integrating | Combining process contributions into shared state |
| `<|resting|>` | Resting | Maintenance, consolidation, or deliberate non-action |

## Affective State Vocabulary

Stable training uses categorical tokens so affect is learnable without pretending that precise biochemical measurements exist in the source data.

| Dimension | Reserved tokens |
|---|---|
| Valence | `<|valence_negative|>`, `<|valence_neutral|>`, `<|valence_positive|>` |
| Arousal | `<|arousal_low|>`, `<|arousal_medium|>`, `<|arousal_high|>` |
| Cognitive-affective mode | `<|mode_resting|>`, `<|mode_exploratory|>`, `<|mode_focused|>`, `<|mode_stressed|>`, `<|mode_social|>`, `<|mode_reflective|>`, `<|mode_vigilant|>`, `<|mode_maintenance|>`, `<|mode_reward|>`, `<|mode_threat|>` |

Experimental episodes may append bounded textual attributes after the categorical tokens, for example `valence=0.35 arousal=0.62 confidence=0.71`. These values are training annotations or model estimates, not asserted biological facts. They remain ordinary text so the tokenizer vocabulary does not require a separate special token for every numeric value.

## Episode and Turn Envelope

Each record is serialized as a single causal sequence. Stable v1 uses this canonical form:

```text
<|echo_begin|>
<|environment|><|perceiving|><|valence_neutral|><|arousal_medium|>
An authentic source event or dialogue contribution.
<|turn_end|>
<|working_memory|><|attending|><|mode_focused|>
The immediate context and active constraints extracted from the source.
<|turn_end|>
<|semantic_memory|><|remembering|><|mode_reflective|>
Relevant concepts grounded in the source episode.
<|turn_end|>
<|episodic_memory|><|remembering|><|mode_reflective|>
A source-linked recollection, or an explicit statement that none is present.
<|turn_end|>
<|affective_memory|><|feeling|><|valence_positive|><|arousal_medium|>
The felt orientation and motivational significance inferable from the language.
<|turn_end|>
<|procedural_memory|><|planning|><|mode_focused|>
A grounded procedure or next-action pattern.
<|turn_end|>
<|integrator|><|integrating|><|mode_focused|>
A coherent synthesis that preserves uncertainty and identity continuity.
<|turn_end|>
<|core_self|><|acting|><|valence_neutral|>
The outward response or committed internal conclusion.
<|turn_end|>
<|echo_end|>
```

A participant may be omitted when the authentic source episode provides no grounded contribution. Stable records should normally contain **three to eight turns**; padding the episode with empty or fabricated memory speech is prohibited.

## Experimental Extensions

Experimental sequences retain the stable envelope and may use the following append-only tokens:

| Reserved token | Extension |
|---|---|
| `<|broadcast|>` | Makes one contribution available to all cognitive participants |
| `<|addresses|>` | Marks a directed process-to-process contribution |
| `<|recalls|>` | Links a contribution to a prior episodic source |
| `<|updates|>` | Marks an explicit memory or policy update |
| `<|conflicts_with|>` | Exposes a contradiction for reflection rather than hiding it |
| `<|supports|>` | Marks corroboration or reinforcing evidence |
| `<|counterfactual|>` | Opens an explicitly hypothetical branch |
| `<|dream_fragment|>` | Marks unconstrained recombination that must not be stored as fact |
| `<|uncertain|>` | Signals unresolved or weakly grounded content |
| `<|consensus|>` | Marks convergence among process contributions |

The experimental mode may contain multiple turns from the same participant, interleaved memory retrieval, creative proposals, affective modulation, and a final Integrator/Core Self convergence. Dream fragments and counterfactuals must be explicitly closed by `<|turn_end|>` and must never be serialized as episodic fact unless a later `<|updates|>` turn records a verified event.

## Corpus Transformation Rules

Authentic user and assistant text remains the evidence-bearing substrate. Conversion may split a source response into process contributions, but it must preserve the original meaning and keep a reversible `source_id`, `source_role`, and source-text hash in sidecar metadata. Synthetic cognitive turns are permitted only as **derived annotations** and must be tagged with their derivation method and confidence.

| Rule | Stable mode | Experimental mode |
|---|---|---|
| Source fidelity | Required; original text retained verbatim in metadata | Required |
| Generated annotations | Deterministic extraction preferred | Model-assisted annotations allowed with provenance |
| Unsupported memories | Emit `<|uncertain|>` or omit participant | Same; dream content must use `<|dream_fragment|>` |
| Role mapping | User/environment input becomes `<|environment|>`; outward assistant text becomes `<|core_self|><|acting|>` | Same base mapping, with additional internal-process turns |
| Identity | Core Self carries persistent self-reference | Identity revisions require explicit `<|updates|>` |

## Tokenizer Policy

The tokenizer is trained only from the curated EchoSelf/Deep Tree Echo corpus plus the fixed special-token inventory in this specification. It must use byte-level fallback so every future Unicode string remains encodable without an unknown-token failure. Vocabulary IDs are immutable once a stable tokenizer version is trained: new experimental tokens are appended, never inserted or reordered.

A target vocabulary of **8,192 tokens** is the initial benchmark, compared against 4,096 and 16,384 variants. Selection is based on held-out token compression, zero unknown tokens, structural-token preservation, and the embedding-parameter cost imposed on the 256-dimensional NanEcho model. The vocabulary is not selected merely because a larger value reduces token count.

## Model Compatibility Boundary

Changing from the original 50,257-token GPT-2 vocabulary to an EchoSelf-native vocabulary changes the input embedding and language-model output dimensions. Therefore the 4-layer transformer blocks can be reused, but the token embedding and LM head cannot be copied by raw row position. The adaptation stage must create new embedding/head matrices, transfer only tokens with provable byte-string equivalence, initialize genuinely new rows deterministically, preserve tied-weight behavior, and validate a complete forward pass before Unsloth training.

Stable and experimental packages share the same transformer architecture. The experimental tokenizer is an append-only extension of the stable tokenizer so stable IDs and transferred embedding rows remain compatible.

## Training Sequence

The safe progression is **stable tokenizer → stable continual pretraining → stable evaluation → append-only experimental tokenizer → mixed stable/experimental curriculum**. Experimental cognitive-process dialogue is introduced gradually rather than replacing the authentic dialogue distribution in one run. This limits catastrophic drift and makes each change measurable.

## Acceptance Criteria

| Gate | Requirement |
|---|---|
| Corpus integrity | Every training record parses; every derived turn has provenance |
| Encoding | Zero unknown-token failures on train and held-out sets |
| Structure | All reserved tokens round-trip as single IDs |
| Compression | Report characters/token and tokens/episode for each vocabulary candidate |
| Compatibility | Stable IDs remain unchanged in experimental tokenizer |
| Model package | Embedding and LM-head shapes equal selected vocabulary size; transformer layers load completely |
| Runtime | CPU forward-pass smoke test succeeds before API submission |
| Training | API status reaches step 1 with non-null elapsed time and metrics |
