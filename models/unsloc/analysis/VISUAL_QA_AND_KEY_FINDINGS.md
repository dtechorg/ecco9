# EchoSelf Analysis Visual QA and Key Findings

## Visual quality

Both charts render cleanly without clipping or overlapping labels. `tokenizer_distribution.png` clearly shows a long-tailed frequency profile, sequence lengths far beyond both the 256-token smoke setting and the 1,024-token model limit, an ASCII-heavy vocabulary, and concentration in lower token-ID bands. `checkpoint_evaluation.png` clearly shows the five observed training losses, bounded gradient norms, and the small but consistent held-out loss reduction after the smoke run.

## Tokenizer findings

The 8,192-token tokenizer encoded 308,086 tokens across the 278 stable rows with zero unknown tokens and zero round-trip failures. It activated 7,752 vocabulary types (94.63%), leaving 440 types unused in this corpus. The top 100 types account for 45.63% of occurrences, while the effective vocabulary size derived from entropy is approximately 1,058 types. The vocabulary contains 48 Echo structural control tokens, with four registered as tokenizer special tokens.

The central risk is context coverage rather than out-of-vocabulary behavior. Median encoded lengths are roughly 1,120 tokens for training, 1,141 for validation, and 989 for test. At the model's 1,024-token limit, 125 of 222 train rows, 18 of 34 validation rows, and 10 of 22 test rows exceed the limit in the direct corpus analysis. A longer run should therefore use deterministic context-preserving segmentation or accept documented truncation; silently training at 256 tokens would discard most episode content.

## Checkpoint findings

The five-step run completed 4,997 input tokens in 52.95 seconds. Observed loss moved from 9.0432 at step 1 to 9.0093 at step 5. Gradient norms remained finite between 2.5953 and 3.3968.

Independent held-out evaluation at a 1,024-token first-window limit found validation loss improved from 9.04870 to 9.00627 and test loss from 9.05068 to 9.01013. Full-coverage chunked validation loss improved from 9.05022 to 9.01161, and full-coverage test loss from 9.04745 to 9.01115. Nearly all parameters changed, but the aggregate update was small: relative L2 weight movement was 0.000708, with a maximum absolute parameter change of approximately 5.54e-5. This is consistent with a successful smoke test rather than convergence.
