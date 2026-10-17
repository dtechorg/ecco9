# EchoSelf Unsloth Training Fix

## Diagnosis

The corrected package loads, including its native tokenizer and explicit padding token. The remaining CPT error is architectural: EchoSelf is a `GPT2LMHeadModel`, but Studio's default LoRA preset targets Llama-style modules (`q_proj`, `k_proj`, `v_proj`, `o_proj`, `gate_proj`, `up_proj`, and `down_proj`). Those module names do not exist in GPT-2, so Unsloth reports **“No layers to finetune.”**

## Recommended smoke test

Use `echoself_full_smoke.json`. Its important settings are:

| Setting | Value | Reason |
|---|---:|---|
| Model | `C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192` | Complete four-layer model plus matched native tokenizer. |
| Method | `Full Finetuning` | Bypasses PEFT/LoRA target-module discovery. |
| 4-bit loading | `false` | Full training of this small GPT-2 model; avoids quantized-weight constraints. |
| Sequence length | 256 | Conservative first run; model supports up to 1,024. |
| Dataset | Stable `train.alpaca.jsonl` | Matched 222-row validated training split. |
| Slice | Rows 0–31 | Limits the first validation to 32 examples. |
| Steps | 5 | Confirms model, data, optimizer, gradients, and checkpointing quickly. |
| Batch / accumulation | 1 / 4 | Conservative MX550 memory use. |
| Learning rate | `1e-5` | Conservative full-model update. |
| Optimizer | `adamw_torch` | Avoids requiring the 8-bit optimizer in the first Windows smoke test. |
| LoRA targets | Empty | Required in Full mode; prevents the Llama preset error. |

The payload has passed non-destructive validation against the exact model and corpus: `model_type=gpt2`, `vocab_size=8192`, `pad_token_id=0`, 222 valid Alpaca rows, and 32 rows selected for the smoke test.

## Optional GPT-2 LoRA experiment

`echoself_gpt2_lora_smoke.json` explicitly targets `c_attn`, `c_proj`, and `c_fc`. This is secondary. Run Full mode first because it avoids PEFT compatibility as a confounding variable and the model is only about 16.3 million parameters.

## Safe command sequence

Validation only:

```bat
cd /d C:\m\unsloc
python configure_echoself_training.py
```

After explicit approval to replace the failed step-0 job:

```bat
cd /d C:\m\unsloc
python configure_echoself_training.py --status --reset-failed --confirm-reset --start --confirm-start --wait-for-step 1
```

Authentication is read from `UNSLOTH_API_KEY` or `UNSLOTH_API`; alternatively pass `--username` and enter the password when prompted. The helper never prints the key and refuses reset/start unless the confirmation flags are present.
