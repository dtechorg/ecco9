# EchoSelf Checkpoint and 8,192-Token Vocabulary Analysis

**Author:** Manus AI  
**Analysis date:** 2 September 2026  
**Evaluated run:** `job_20260902_204638_e37c929e`

## Executive finding

The five-step checkpoint is technically healthy and improved loss consistently on the training slice, held-out validation split, and untouched test split. The update was deliberately small: nearly every parameter changed, but aggregate relative L2 movement was only **0.000708**. This is appropriate for an execution smoke test, not evidence of convergence.

The 8,192-token EchoSelf tokenizer is lossless on the current stable corpus: it produced **zero unknown tokens** and **zero encode/decode round-trip failures**. It uses 7,752 vocabulary entries across all 278 rows. Its main weakness is not vocabulary coverage but sequence length: most cognitive episodes are too long for the earlier 256-token smoke setting, and roughly half of the held-out examples exceed the model's 1,024-token context.

## Completed checkpoint metrics

| Metric | Result |
|---|---:|
| Completed steps | 5 / 5 |
| Epoch coverage reported by trainer | 0.625 |
| Input tokens seen | 4,997 |
| Runtime | 52.9467 seconds |
| Observed loss, step 1 | 9.043209 |
| Observed loss, step 5 | 9.009344 |
| Gradient norm range | 2.595300–3.396824 |
| Numerical failures | None |
| Saved checkpoint | `checkpoint-5` |

The trainer state did not contain evaluation metrics because the smoke payload had no evaluation split. Independent evaluation therefore reloaded both the starting and trained weights and measured them on the immutable held-out datasets.

| Split and coverage | Starting loss | Five-step loss | Absolute change | Relative improvement |
|---|---:|---:|---:|---:|
| Train smoke slice, first 1,024-token window | 9.053868 | 9.009052 | -0.044816 | 0.4950% |
| Validation, first 1,024-token window | 9.048704 | 9.006273 | -0.042431 | 0.4689% |
| Test, first 1,024-token window | 9.050681 | 9.010131 | -0.040550 | 0.4480% |
| Validation, all non-overlapping 1,024-token windows | 9.050224 | 9.011609 | -0.038615 | 0.4267% |
| Test, all non-overlapping 1,024-token windows | 9.047448 | 9.011153 | -0.036295 | 0.4012% |

The similar validation and test improvements indicate that the five-step update did not merely memorize its 32-row training slice. The loss remains high, as expected for the adapted small checkpoint and brief run.

## Weight movement

| Parameter group | Relative L2 movement | Maximum absolute change |
|---|---:|---:|
| Token embeddings | 0.001188 | 5.5410e-5 |
| Attention | 0.000955 | 5.4710e-5 |
| MLP | 0.000951 | 5.4821e-5 |
| Position embeddings | 0.000450 | 5.4166e-5 |
| Layer normalization | 0.000029 | 2.5084e-5 |
| **Whole model** | **0.000708** | **5.5410e-5** |

The checkpoint changed 5,518,774 of 5,518,848 stored parameters. The broad but shallow movement is consistent with Full Finetuning at a low learning rate.

## Tokenizer distribution

| Measure | Result |
|---|---:|
| Vocabulary size | 8,192 |
| Registered tokenizer special tokens | 4 |
| Echo structural control tokens | 48 |
| Corpus tokens encoded | 308,086 |
| Active vocabulary entries | 7,752 (94.63%) |
| Unused vocabulary entries | 440 (5.37%) |
| Unknown-token occurrences | 0 |
| Round-trip failures | 0 |
| Mean UTF-8 bytes per token | 4.54 train; 4.24 validation; 4.32 test |
| Entropy-derived effective vocabulary | Approximately 1,058 entries |
| Top-100 occurrence concentration | 45.63% |
| Top-1,000 occurrence concentration | 73.97% |
| Train-to-validation Jensen–Shannon divergence | 0.1044 bits |

The vocabulary is intentionally long-tailed. Although 440 entries are unused by the final split, 94.63% utilization is high for an 8K vocabulary trained on this small corpus. Lower ID bands carry most traffic: IDs 0–1,023 represent 62.38% of all token occurrences, while IDs 4,096–8,191 still contribute 11.70%, demonstrating that the specialized tail is not wholly dormant.

The stable corpus uses core controls such as `<|echo_begin|>`, `<|echo_end|>`, `<|turn_end|>`, `<|environment|>`, `<|core_self|>`, `<|working_memory|>`, `<|semantic_memory|>`, `<|attending|>`, `<|perceiving|>`, `<|integrating|>`, `<|learning|>`, `<|observed|>` and `<|derived|>`. Twenty-four structural tokens are unused in stable mode, including affective, episodic, procedural, creative, reflective, dreaming, feeling and several dynamic-mode controls. This is expected because those tokens were reserved for the experimental grammar; they should not be removed if stable/experimental checkpoint compatibility is required.

## Sequence-length risk

| Split | Median tokens | P95 tokens | Maximum | Rows over 1,024 |
|---|---:|---:|---:|---:|
| Train | 1,119.5 | 1,988.8 | 5,118 | 125 / 222 |
| Validation | 1,141.0 | 2,509.1 | 2,663 | 18 / 34 in direct corpus analysis |
| Test | 988.5 | 1,965.6 | 2,975 | 10 / 22 in direct corpus analysis |

Trainer-aligned serialization adds an Alpaca prefix and EOS marker. Under that exact serialization, 20 of 34 validation rows and 11 of 22 test rows exceed 1,024 tokens. The planned 60-step run raises the smoke length from 256 to the model maximum of 1,024, but it does not eliminate truncation. Independent gates therefore measure both the trainer-aligned first window and every non-overlapping window of each held-out episode.

## Longer-run configuration

The validated continuation payload starts from `C:\m\unsloc\training_runs\full_smoke_20260902`, trains all 222 rows for 60 optimizer steps, evaluates 34 held-out rows every 12 steps, and saves checkpoints at the same cadence. With batch 1 and accumulation 4, the run processes approximately 240 effective examples, or 1.081 passes over the training set. The linear runtime baseline from the smoke run is about 10.59 minutes before validation passes and checkpoint writes.

Checkpoint promotion is external and independent of the final step. Candidates at steps 12, 24, 36, 48 and 60 must have finite metrics, gradient norm no greater than 10, unchanged tokenizer identity, zero held-out unknown tokens, both validation losses below the starting baseline, no regression greater than 0.02 from the best earlier checkpoint, and relative weight movement no greater than 0.02. The lowest full-coverage validation loss wins. Test loss is measured only after validation selection and never chooses the checkpoint.

## Artifacts

| Artifact | Location |
|---|---|
| Longer-run payload | `training_configs\echoself_full_long_60.json` |
| Longer-run design | `training_configs\ECHOSELF_LONG_RUN_PLAN.md` |
| Checkpoint gate | `gate_echoself_checkpoints.py` |
| Gate launcher | `Run EchoSelf Checkpoint Gate.cmd` |
| Tokenizer metrics | `analysis\tokenizer\tokenizer_distribution.json` |
| Token frequencies | `analysis\tokenizer\token_frequencies.csv` |
| Tokenizer chart | `analysis\tokenizer\tokenizer_distribution.png` |
| Checkpoint metrics | `analysis\checkpoint\checkpoint_evaluation.json` |
| Weight deltas | `analysis\checkpoint\tensor_weight_deltas.csv` |
| Checkpoint chart | `analysis\checkpoint\checkpoint_evaluation.png` |
