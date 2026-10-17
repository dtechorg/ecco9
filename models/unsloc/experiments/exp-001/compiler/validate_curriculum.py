from __future__ import annotations

import hashlib
import json
from collections import Counter
from pathlib import Path
from typing import Any

import torch
from tokenizers import Tokenizer

ROOT = Path("/home/ubuntu")
WORK = ROOT / "dtechorg_workspace" / "exp001"
COMPILED = WORK / "compiled"
MODEL_DIR = ROOT / "echoself_training_workspace" / "models" / "echoself-stable-8192"
REPORT_PATH = WORK / "reports" / "curriculum_validation.json"
SEEDS = [42, 31415]
PATTERN = [
    "anchor", "variation", "anchor", "intensity", "anchor",
    "balance", "negative_context", "conflict", "error_contrast", "mode_transition",
]
ALPACA_TEMPLATE = (
    "Below is an instruction that describes a task, paired with an input that provides further context. "
    "Write a response that appropriately completes the request.\n\n"
    "### Instruction:\n{}\n\n### Input:\n{}\n\n### Response:\n{}"
)


def load_json(path: Path) -> dict[str, Any]:
    return json.loads(path.read_text(encoding="utf-8"))


def load_jsonl(path: Path) -> list[dict[str, Any]]:
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines() if line.strip()]


def sha256(path: Path) -> str:
    return "sha256:" + hashlib.sha256(path.read_bytes()).hexdigest()


def seen_order(rows: list[dict[str, Any]], seed: int) -> list[dict[str, Any]]:
    generator = torch.Generator()
    generator.manual_seed(seed)
    permutation = torch.randperm(len(rows), generator=generator).tolist()
    return [rows[index] for index in permutation]


def main() -> int:
    tokenizer = Tokenizer.from_file(str(MODEL_DIR / "tokenizer.json"))
    tokenizer_config = load_json(MODEL_DIR / "tokenizer_config.json")
    model_config = load_json(MODEL_DIR / "config.json")
    eos = tokenizer_config["eos_token"]
    compilation = load_json(COMPILED / "curriculum_compilation_report.json")
    failures: list[str] = []
    seed_results: dict[str, Any] = {}

    if model_config.get("vocab_size") != tokenizer.get_vocab_size():
        failures.append("model/tokenizer vocabulary mismatch")
    if model_config.get("n_positions") != 1024:
        failures.append("model context is not 1024")

    training_episode_ids: set[str] = set()
    for seed in SEEDS:
        seed_dir = COMPILED / f"seed-{seed}"
        mutation_path = seed_dir / "relation_balanced.train.alpaca.jsonl"
        baseline_path = seed_dir / "baseline.train.alpaca.jsonl"
        manifest = load_json(seed_dir / "sampler_manifest.json")
        mutation = load_jsonl(mutation_path)
        baseline = load_jsonl(baseline_path)
        if len(mutation) != len(baseline) or len(mutation) != 240:
            failures.append(f"seed {seed}: arm row-count mismatch")
        mutation_ids = Counter(row["sample_id"] for row in mutation)
        baseline_ids = Counter(row["sample_id"] for row in baseline)
        if mutation_ids != baseline_ids:
            failures.append(f"seed {seed}: sample multisets differ")
        if sha256(mutation_path) != manifest["mutation_digest"]:
            failures.append(f"seed {seed}: mutation digest drift")
        if sha256(baseline_path) != manifest["baseline_digest"]:
            failures.append(f"seed {seed}: baseline digest drift")

        recomputed_tokens: dict[str, int] = {}
        max_tokens: dict[str, int] = {}
        for arm_name, rows in (("mutation", mutation), ("baseline", baseline)):
            token_counts = []
            for row in rows:
                text = ALPACA_TEMPLATE.format(row["instruction"], row["input"], row["output"]) + eos
                count = len(tokenizer.encode(text).ids)
                token_counts.append(count)
                if count != row["trainer_tokens"]:
                    failures.append(f"seed {seed} {arm_name}: token metadata mismatch")
                    break
                if count > 1024:
                    failures.append(f"seed {seed} {arm_name}: context overflow {count}")
                    break
            recomputed_tokens[arm_name] = sum(token_counts)
            max_tokens[arm_name] = max(token_counts) if token_counts else 0
        if recomputed_tokens["mutation"] != recomputed_tokens["baseline"]:
            failures.append(f"seed {seed}: token totals differ")
        if recomputed_tokens["mutation"] != manifest["tokens_per_arm"]:
            failures.append(f"seed {seed}: manifest token total mismatch")

        mutation_seen = seen_order(mutation, seed)
        baseline_seen = seen_order(baseline, seed)
        expected_pattern = PATTERN * 24
        mutation_families = [row["sequence_family"] for row in mutation_seen]
        baseline_families = [row["sequence_family"] for row in baseline_seen]
        if mutation_families != expected_pattern:
            failures.append(f"seed {seed}: mutation seen-order pattern mismatch")
        if baseline_families == expected_pattern:
            failures.append(f"seed {seed}: baseline accidentally matches mutation pattern")
        if [row["intended_seen_index"] for row in mutation_seen] != list(range(240)):
            failures.append(f"seed {seed}: mutation seen indexes are not sequential")
        if [row["intended_seen_index"] for row in baseline_seen] != list(range(240)):
            failures.append(f"seed {seed}: baseline seen indexes are not sequential")
        training_episode_ids.update(row["example_id"] for row in mutation)
        seed_results[str(seed)] = {
            "rows_per_arm": len(mutation),
            "tokens_per_arm": recomputed_tokens["mutation"],
            "max_trainer_tokens": max_tokens,
            "same_multiset": mutation_ids == baseline_ids,
            "mutation_pattern_recovered": mutation_families == expected_pattern,
            "baseline_is_randomized": baseline_families != expected_pattern,
            "unique_training_episodes": len({row["example_id"] for row in mutation}),
        }

    heldout_results: dict[str, Any] = {}
    for split in ("validation", "test"):
        rows = load_jsonl(COMPILED / f"{split}.probe.alpaca.jsonl")
        ids = {row["example_id"] for row in rows}
        overlap = sorted(ids & training_episode_ids)
        if overlap:
            failures.append(f"{split}: {len(overlap)} episode IDs overlap training")
        over_context = 0
        for row in rows:
            text = ALPACA_TEMPLATE.format(row["instruction"], row["input"], row["output"]) + eos
            if len(tokenizer.encode(text).ids) > 1024:
                over_context += 1
        if over_context:
            failures.append(f"{split}: {over_context} probe rows exceed context")
        heldout_results[split] = {
            "rows": len(rows),
            "unique_episodes": len(ids),
            "training_overlap": len(overlap),
            "over_context": over_context,
            "digest": sha256(COMPILED / f"{split}.probe.alpaca.jsonl"),
        }

    report = {
        "schema": "https://schemas.deep-tree-echo.org/dte.exp001-curriculum-validation/v1",
        "experiment_id": "exp-001-relation-balanced-curriculum",
        "model": {
            "model_type": model_config.get("model_type"),
            "vocab_size": model_config.get("vocab_size"),
            "context_length": model_config.get("n_positions"),
            "pad_token_id": model_config.get("pad_token_id"),
        },
        "compilation_digest": sha256(COMPILED / "curriculum_compilation_report.json"),
        "seeds": seed_results,
        "heldout": heldout_results,
        "excluded_complete_target_turns": compilation["coverage"]["excluded_turns"],
        "failures": failures,
        "valid": not failures,
    }
    REPORT_PATH.parent.mkdir(parents=True, exist_ok=True)
    REPORT_PATH.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(report, indent=2))
    return 0 if not failures else 1


if __name__ == "__main__":
    raise SystemExit(main())
