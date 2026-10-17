# EchoSelf Checkpoint Gate Report

**Run directory:** `C:\m\unsloc\training_runs\full_smoke_20260902`  
**Baseline model:** `C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192`  
**Selected checkpoint:** `C:\m\unsloc\training_runs\full_smoke_20260902\checkpoint-5`  
**Promotion result:** **PASS**

## Baseline

| Metric | Value |
|---|---:|
| Trainer-aligned validation loss | 9.048703 |
| Full-coverage validation loss | 9.050224 |
| Validation rows truncated at context limit | 20 / 34 |

## Candidate checkpoints

| Checkpoint | Step | Validation loss | Full-coverage loss | Max grad norm | Relative weight delta | Eligible |
|---|---:|---:|---:|---:|---:|---|
| checkpoint-5 | 5 | 9.006273 | 9.011609 | 3.3968236446380615 | 0.000708 | Yes |

## Gate policy

The gate requires finite metrics, gradient norm at or below 10.0, tokenizer integrity, both validation losses below the starting baseline, and relative weight movement at or below 0.02. Test loss is measured only for the selected validation winner and is not used for selection.

## Selected-checkpoint test evaluation

| Metric | Value |
|---|---:|
| Trainer-aligned test loss | 9.010131 |
| Full-coverage test loss | 9.011153 |
| Unknown tokens | 0 |
| Round-trip failures | 0 |
