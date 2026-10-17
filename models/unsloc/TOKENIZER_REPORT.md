# EchoSelf-Native Tokenizer Benchmark

**Author:** Manus AI  
**Corpus:** 278 authenticated source conversations compiled into 278 stable and 278 experimental cognitive episodes  
**Selected design:** 8,192-token stable vocabulary plus 12 append-only experimental tokens

## Result

The selected tokenizer is a **byte-level BPE vocabulary trained only on the EchoSelf cognitive corpus**. It preserves the cognitive participant, experiential mode, affect, episode, and epistemic-status markers as single token IDs. Byte coverage ensures future Unicode input remains encodable even when a character was not present in the training corpus.

The stable tokenizer contains **8,192 tokens**. The experimental tokenizer appends 12 tokens, producing **8,204 tokens**, without changing any stable token ID. Both variants produced zero unknown tokens, zero text round-trip failures, and complete single-ID preservation of their reserved structural tokens on the 56-row held-out set.

## Candidate Comparison

| Requested vocabulary | Actual stable vocabulary | Held-out tokens | Characters/token | FP16 embedding memory at 256 dimensions | Unknown tokens | Round-trip failures | Structural-token gate |
|---:|---:|---:|---:|---:|---:|---:|---|
| 4,096 | 4,096 | 67,535 | 3.815 | 2.00 MiB | 0 | 0 | Passed |
| **8,192** | **8,192** | **60,247** | **4.276** | **4.00 MiB** | **0** | **0** | **Passed** |
| 16,384 | 14,727 | 56,528 | 4.558 | 7.19 MiB | 0 | 0 | Passed |

Moving from 4,096 to 8,192 tokens reduced held-out token count by **10.79%** at the cost of 1,048,576 additional embedding parameters. Increasing from 8,192 to the maximum vocabulary learned from this corpus reduced token count by only a further **6.17%**, while adding 1,672,960 embedding parameters. For the 256-dimensional, four-layer EchoSelf architecture, 8,192 is the better balance between sequence compression and vocabulary-dependent model size.

## Stable and Experimental Compatibility

| Property | Stable | Experimental |
|---|---:|---:|
| Vocabulary size | 8,192 | 8,204 |
| Stable token IDs | Canonical | Identical to stable |
| Added tokens | None | 12 appended IDs |
| Training corpus | Stable cognitive episodes | Stable base; evaluated on experimental episodes |
| Intended use | Initial continual pretraining and production checkpoints | Mixed curriculum after stable evaluation gates pass |

The experimental extension adds tokens for experimental mode, addressing, broadcasting, memory updates, conflicts, support, consensus, counterfactuals, dreams, and explicit hypothetical/dream epistemic status. These tokens are appended rather than merged into a freshly trained vocabulary, preserving checkpoint compatibility for every stable embedding row.

## Validation Dataset

The deterministic source-digest split contains **222 training**, **34 validation**, and **22 test** records. Tokenizer training used only the 222 stable training records. The benchmark combined validation and test records; it did not score the training records. The experimental benchmark used the corresponding 56 held-out experimental episodes.

## Artifact Layout

| Artifact | Purpose |
|---|---|
| `tokenizers/stable-8192/tokenizer.json` | Selected production tokenizer graph |
| `tokenizers/stable-8192/tokenizer_config.json` | Hugging Face fast-tokenizer configuration with explicit pad/BOS/EOS/UNK tokens |
| `tokenizers/stable-8192/special_tokens_map.json` | Stable special-token bindings |
| `tokenizers/stable-8192/echoself_tokenizer_manifest.json` | Ordered-vocabulary digest, IDs, lineage, and compatibility metadata |
| `tokenizers/experimental-8192/` | Append-only 8,204-token experimental derivative |
| `tokenizers/tokenizer_benchmark_report.json` | Full candidate metrics |

## Training Safety Boundary

The existing `drzo/echoself` checkpoint uses the 50,257-row GPT-2 vocabulary. Replacing its tokenizer without adapting the token embedding and tied language-model head would create an incompatible model. The next build stage therefore transfers the four transformer blocks, constructs new 8,192- and 8,204-row embedding/head matrices, copies only provably equivalent token rows, initializes new rows deterministically, and validates a complete forward pass before any Unsloth API run is submitted.
