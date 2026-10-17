# EchoSelf Longer Full-Training Plan

**Prepared:** 2 September 2026  
**Starting checkpoint:** `C:\m\unsloc\training_runs\full_smoke_20260902`  
**Payload:** `echoself_full_long_60.json`

## Schedule

| Setting | Configured value | Rationale |
|---|---:|---|
| Training method | Full Finetuning | EchoSelf is GPT-2-based; this avoids incompatible Llama LoRA defaults. |
| Maximum steps | 60 | Approximately 240 effective examples at accumulation 4, or 1.081 passes over 222 training rows. |
| Sequence length | 1,024 | Maximum supported by the current EchoSelf position embeddings. |
| Batch / accumulation | 1 / 4 | Conservative MX550 memory footprint with effective batch 4. |
| Learning rate | `8e-6` | Slightly below the successful smoke-test peak for a longer continuation run. |
| Scheduler | Cosine | Smooth decay after six warmup steps. |
| Validation split | 34 held-out stable rows | Never used for gradient updates. |
| Validation cadence | 0.2 of the run | Evaluates at roughly the same 12-step cadence as checkpoints. |
| Checkpoint cadence | Every 12 steps | Produces comparable candidates at steps 12, 24, 36, 48 and 60. |
| Logging | Every step plus TensorBoard | Preserves loss, learning rate, gradient norm, tokens and validation loss. |
| Optimizer | `adamw_torch` | Already validated on Windows; removes 8-bit optimizer as a confounder. |

The observed five-step runtime was 52.95 seconds. A linear baseline for 60 training steps is approximately 10.59 minutes before validation passes, checkpoint writes, compilation variance and Windows scheduling. The actual run should therefore be treated as a bounded longer experiment rather than an unattended production job.

## Context-limit finding

The native tokenizer has zero unknown tokens and perfect encode/decode round trips on the stable corpus, but many cognitive episodes exceed the model's 1,024-token context. Under trainer-aligned serialization, 20 of 34 validation rows and 11 of 22 test rows exceed 1,024 tokens. The run therefore evaluates the first 1,024-token window used by the current trainer; the independent checkpoint gate also measures full-coverage chunked loss so promotion cannot rely only on truncated-window metrics.

A later corpus revision should segment long episodes at cognitive-turn boundaries. This run intentionally does not mutate the validated corpus while the checkpoint-gating path is being proven.

## Checkpoint gates

A checkpoint is **eligible**, not automatically promoted, when all of the following hold:

| Gate | Threshold |
|---|---|
| Execution | Checkpoint, tokenizer, trainer state and model config are complete and load locally. |
| Numerical health | No NaN/Inf loss or gradient norm; maximum gradient norm ≤ 10.0. |
| Tokenizer integrity | Vocabulary size 8,192; `pad=0`, `unk=1`, `bos=2`, `eos=3`; zero unknown tokens and zero round-trip failures on validation. |
| Validation improvement | Trainer-aligned validation loss is lower than the source baseline of 9.048704. |
| Full-coverage improvement | Chunked full-validation loss is lower than the source baseline of 9.050224. |
| Generalization | Test data is not used for selection. It is evaluated only after a candidate passes validation gates. |
| Overfit guard | Validation loss must not degrade by more than 0.02 from the best earlier checkpoint. |
| Update bound | Relative model-weight L2 movement must remain ≤ 0.02 from the smoke-test starting checkpoint. |

The selected artifact is the checkpoint with the lowest full-coverage validation loss among all eligible candidates. The final step is not promoted merely because it is latest.
