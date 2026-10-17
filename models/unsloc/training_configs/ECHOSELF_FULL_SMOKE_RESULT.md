# EchoSelf Full-Training Smoke-Test Result

**Date:** 2 September 2026  
**Job:** `job_20260902_204638_e37c929e`  
**Result:** **Passed — 5/5 training steps completed**

## Configuration

| Field | Value |
|---|---|
| Model | `C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192` |
| Architecture | `GPT2LMHeadModel`, four layers, 8,192-token native vocabulary |
| Method | Full Finetuning |
| Dataset | `C:\Users\d\.unsloth\studio\assets\datasets\uploads\echoself-cognitive-stable.train.alpaca.jsonl` |
| Dataset validation | 222 valid rows; rows 0–31 selected |
| Sequence length | 256 |
| Maximum steps | 5 |
| Batch / accumulation | 1 / 4 |
| Learning rate | `1e-5`, linear schedule |
| Optimizer | `adamw_torch` |
| 4-bit loading | Disabled |

## Outcome

The run entered the optimizer loop and completed all five requested steps. The saved model is located at:

`C:\Users\d\.unsloth\studio\outputs\echoself-stable-8192_1788374854`

| Step | Loss | Learning rate | Gradient norm |
|---:|---:|---:|---:|
| 1 | 9.043209 | 0.000000 | 2.907049 |
| 2 | 9.046514 | 0.000010 | 2.981662 |
| 3 | 9.018268 | 0.0000075 | 2.959512 |
| 4 | 9.012517 | 0.000005 | 2.595300 |
| 5 | 9.009344 | 0.0000025 | 3.396824 |

Final API state: `phase=completed`, `step=5`, `total_steps=5`, `epoch=0.62`, `error=null`.

## Resolved causes

The first failure used `C:\m\echoself-complete`, which had complete weights but lacked the matched self-contained tokenizer. The second failure used CPT/LoRA with Studio's default Llama target modules (`q_proj`, `k_proj`, `v_proj`, `o_proj`, `gate_proj`, `up_proj`, and `down_proj`), which do not exist in GPT-2. The initial corrected API request then referenced a dataset outside Studio's permitted dataset root. The final successful run used the self-contained stable model package, Full Finetuning, and a checksum-verified corpus copied into Studio's uploads directory.

## Interpretation

This smoke test validates the complete execution path: local model loading, native tokenizer and pad-token recognition, Alpaca corpus parsing, full-model gradients, optimizer updates, metric collection, and checkpoint export. Five steps are not evidence of model quality or convergence. A longer run should add an evaluation split, compare validation loss, and use staged checkpoints before promoting the output.
