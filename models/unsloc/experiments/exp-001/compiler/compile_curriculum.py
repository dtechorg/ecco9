from __future__ import annotations

import hashlib
import json
import random
from collections import Counter, defaultdict
from pathlib import Path
from typing import Any

from tokenizers import Tokenizer

ROOT = Path("/home/ubuntu")
WORK = ROOT / "dtechorg_workspace" / "exp001"
TRAIN_ROOT = ROOT / "echoself_training_workspace"
MODEL_DIR = TRAIN_ROOT / "models" / "echoself-stable-8192"
CORPUS_DIR = TRAIN_ROOT / "corpora" / "stable"
CANONICAL_PATH = CORPUS_DIR / "echoself-cognitive-stable.canonical.jsonl"
CLASSIFICATIONS_PATH = WORK / "episode_classifications.repaired.jsonl"
EXPERIMENT_PATH = ROOT / "dte_identity_architecture" / "experiments" / "exp-001-relation-balanced-curriculum.json"
OUT = WORK / "compiled"

ALPACA_TEMPLATE = (
    "Below is an instruction that describes a task, paired with an input that provides further context. "
    "Write a response that appropriately completes the request.\n\n"
    "### Instruction:\n{}\n\n### Input:\n{}\n\n### Response:\n{}"
)
MAX_LENGTH = 1024
SAMPLE_COUNT = 240
PATTERN = [
    "anchor", "variation", "anchor", "intensity", "anchor",
    "balance", "negative_context", "conflict", "error_contrast", "mode_transition",
]
SEEDS = [42, 31415]


def load_json(path: Path) -> dict[str, Any]:
    return json.loads(path.read_text(encoding="utf-8"))


def load_jsonl(path: Path) -> list[dict[str, Any]]:
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines() if line.strip()]


def digest(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            h.update(block)
    return f"sha256:{h.hexdigest()}"


def canonical_serialization(row: dict[str, Any]) -> tuple[str, list[tuple[dict[str, Any], str]]]:
    turns = row["cognitive_episode"]["turns"]
    first_marker = f"<|{turns[0]['participant']}|>"
    serialization = row["serialization"]
    marker_index = serialization.find(first_marker)
    if marker_index < 0:
        raise ValueError(f"Cannot locate first participant marker for {row['id']}")
    header = serialization[:marker_index].rstrip("\n")
    blocks: list[tuple[dict[str, Any], str]] = []
    for turn in turns:
        normalized_content = turn["content"].strip()
        block = (
            f"<|{turn['participant']}|><|{turn['mode']}|><|{turn['epistemic_status']}|>\n"
            f"{normalized_content}\n<|turn_end|>"
        )
        blocks.append((turn, block))
    reconstructed = header + "\n" + "\n".join(block for _, block in blocks) + "\n<|echo_end|>"
    if reconstructed != serialization:
        raise ValueError(f"Canonical reconstruction mismatch for {row['id']}")
    return header, blocks


def trainer_text(row: dict[str, Any], eos_token: str) -> str:
    return ALPACA_TEMPLATE.format(row["instruction"], row["input"], row["output"]) + eos_token


def classification_family(classification: dict[str, Any]) -> str:
    family = classification["primary_family"]
    if family == "exclude":
        return family
    if family == "comparator_neutral":
        return "anchor"
    return family


def derive_negative_pool(classifications: list[dict[str, Any]]) -> set[str]:
    candidates = [
        row for row in classifications
        if row["split"] == "train"
        and row["primary_family"] != "exclude"
        and (
            row["epistemic_overreach"] >= 0.35
            or row["target_support"] <= 0.55
            or row["balance_support"] <= 0.45
        )
    ]
    candidates.sort(
        key=lambda row: (
            -row["epistemic_overreach"],
            row["target_support"] + row["balance_support"],
            row["episode_id"],
        )
    )
    return {row["episode_id"] for row in candidates[:24]}


def score_for_family(sample: dict[str, Any], family: str) -> tuple[float, str]:
    cls = sample["classification"]
    participant_bonus = 0.08 if sample["target_participant"] == "core_self" else 0.0
    if family == "anchor":
        score = cls["target_support"] + cls["balance_support"] - cls["epistemic_overreach"] + participant_bonus
    elif family in {"variation", "intensity", "mode_transition"}:
        score = cls["target_support"] + cls["confidence"] - 0.5 * cls["epistemic_overreach"] + participant_bonus
    elif family == "balance":
        score = cls["balance_support"] + cls["confidence"] - 0.5 * cls["epistemic_overreach"] + participant_bonus
    elif family == "negative_context":
        score = cls["epistemic_overreach"] + (1.0 - cls["target_support"]) + (1.0 - cls["balance_support"])
    elif family == "conflict":
        score = cls["confidence"] + abs(cls["target_support"] - cls["balance_support"]) + participant_bonus
    elif family == "error_contrast":
        score = 1.5 * cls["epistemic_overreach"] + cls["confidence"]
    else:
        score = cls["confidence"]
    return score, sample["sample_id"]


def build_transition_samples(
    canonical_rows: list[dict[str, Any]],
    classifications: dict[str, dict[str, Any]],
    tokenizer: Tokenizer,
    eos_token: str,
) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    samples: list[dict[str, Any]] = []
    exclusions: list[dict[str, Any]] = []
    source_tokens = 0
    covered_target_tokens = 0

    for row in canonical_rows:
        classification = classifications[row["id"]]
        header, blocks = canonical_serialization(row)
        source_tokens += len(tokenizer.encode(row["serialization"]).ids)
        for target_index in range(1, len(blocks)):
            turn, target_block = blocks[target_index]
            output = target_block + ("\n<|echo_end|>" if target_index == len(blocks) - 1 else "")
            base = {"instruction": header, "input": "", "output": output}
            base_tokens = len(tokenizer.encode(trainer_text(base, eos_token)).ids)
            if base_tokens > MAX_LENGTH:
                exclusions.append({
                    "episode_id": row["id"],
                    "turn_id": turn["id"],
                    "reason": "complete_target_turn_exceeds_context",
                    "trainer_tokens": base_tokens,
                })
                continue
            context_blocks: list[str] = []
            for prior_index in range(target_index - 1, -1, -1):
                candidate = [blocks[prior_index][1], *context_blocks]
                instruction = header + "\n" + "\n".join(candidate)
                proposed = {"instruction": instruction, "input": "", "output": output}
                if len(tokenizer.encode(trainer_text(proposed, eos_token)).ids) <= MAX_LENGTH:
                    context_blocks = candidate
                else:
                    break
            instruction = header + ("\n" + "\n".join(context_blocks) if context_blocks else "")
            alpaca = {"instruction": instruction, "input": "", "output": output}
            token_count = len(tokenizer.encode(trainer_text(alpaca, eos_token)).ids)
            target_token_count = len(tokenizer.encode(output).ids)
            covered_target_tokens += target_token_count
            family = classification_family(classification)
            sample_id = f"{row['id']}:turn:{target_index:02d}"
            samples.append({
                **alpaca,
                "sample_id": sample_id,
                "example_id": row["id"],
                "source_digest": row["source"]["artifact"],
                "split": row["split"],
                "target_turn_id": turn["id"],
                "target_participant": turn["participant"],
                "target_mode": turn["mode"],
                "target_epistemic_status": turn["epistemic_status"],
                "primary_family": family,
                "original_primary_family": classification["primary_family"],
                "trainer_tokens": token_count,
                "target_tokens": target_token_count,
                "context_turns": len(context_blocks),
                "classification": classification,
            })

    report = {
        "canonical_rows": len(canonical_rows),
        "transition_samples": len(samples),
        "source_serialization_tokens": source_tokens,
        "covered_target_tokens": covered_target_tokens,
        "excluded_turns": len(exclusions),
        "exclusions": exclusions,
    }
    return samples, report


def public_row(sample: dict[str, Any], arm: str, seed: int, intended_seen_index: int, effective_family: str) -> dict[str, Any]:
    cls = sample["classification"]
    return {
        "instruction": sample["instruction"],
        "input": sample["input"],
        "output": sample["output"],
        "example_id": sample["example_id"],
        "sample_id": sample["sample_id"],
        "source_digest": sample["source_digest"],
        "split": "train",
        "experiment_id": "exp-001-relation-balanced-curriculum",
        "arm": arm,
        "seed": seed,
        "sequence_family": effective_family,
        "original_primary_family": sample["original_primary_family"],
        "target_support": cls["target_support"],
        "balance_support": cls["balance_support"],
        "epistemic_overreach": cls["epistemic_overreach"],
        "classification_confidence": cls["confidence"],
        "trainer_tokens": sample["trainer_tokens"],
        "intended_seen_index": intended_seen_index,
    }


def precondition_for_torch_sampler(desired: list[dict[str, Any]], seed: int) -> tuple[list[dict[str, Any]], list[int]]:
    try:
        import torch
    except ImportError as exc:
        raise RuntimeError("Torch is required to precondition dataset order") from exc
    generator = torch.Generator()
    generator.manual_seed(seed)
    permutation = torch.randperm(len(desired), generator=generator).tolist()
    arranged: list[dict[str, Any] | None] = [None] * len(desired)
    for seen_index, dataset_index in enumerate(permutation):
        arranged[dataset_index] = desired[seen_index]
    return [row for row in arranged if row is not None], permutation


def write_jsonl(path: Path, rows: list[dict[str, Any]]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(
        "".join(json.dumps(row, ensure_ascii=False, sort_keys=True) + "\n" for row in rows),
        encoding="utf-8",
    )


def main() -> int:
    OUT.mkdir(parents=True, exist_ok=True)
    tokenizer = Tokenizer.from_file(str(MODEL_DIR / "tokenizer.json"))
    tokenizer_config = load_json(MODEL_DIR / "tokenizer_config.json")
    eos_token = tokenizer_config["eos_token"]
    experiment = load_json(EXPERIMENT_PATH)
    canonical_rows = load_jsonl(CANONICAL_PATH)
    classification_rows = load_jsonl(CLASSIFICATIONS_PATH)
    classifications = {row["episode_id"]: row for row in classification_rows}
    if len(classifications) != 278:
        raise SystemExit("Expected 278 unique episode classifications")

    samples, coverage = build_transition_samples(canonical_rows, classifications, tokenizer, eos_token)
    by_split: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for sample in samples:
        by_split[sample["split"]].append(sample)

    negative_episode_ids = derive_negative_pool(classification_rows)
    pools: dict[str, list[dict[str, Any]]] = defaultdict(list)
    for sample in by_split["train"]:
        if sample["classification"]["primary_family"] == "exclude":
            continue
        family = sample["primary_family"]
        pools[family].append(sample)
        if sample["example_id"] in negative_episode_ids:
            pools["negative_context"].append(sample)
    for family in set(PATTERN):
        pools[family].sort(key=lambda sample, f=family: score_for_family(sample, f), reverse=True)
        if not pools[family]:
            raise SystemExit(f"No authentic transition samples available for family {family}")

    occurrence: Counter[str] = Counter()
    selected: list[tuple[dict[str, Any], str]] = []
    expanded_pattern = PATTERN * (SAMPLE_COUNT // len(PATTERN))
    if len(expanded_pattern) != SAMPLE_COUNT:
        raise SystemExit("Pattern does not divide sample count")
    for family in expanded_pattern:
        pool = pools[family]
        index = occurrence[family] % len(pool)
        selected.append((pool[index], family))
        occurrence[family] += 1

    selected_token_total = sum(sample["trainer_tokens"] for sample, _ in selected)
    selected_multiset = Counter(sample["sample_id"] for sample, _ in selected)
    seed_reports: dict[str, Any] = {}

    for seed in SEEDS:
        mutation_desired = [
            public_row(sample, "relation_balanced", seed, index, family)
            for index, (sample, family) in enumerate(selected)
        ]
        baseline_pairs = list(selected)
        random.Random(seed).shuffle(baseline_pairs)
        baseline_desired = [
            public_row(sample, "segmented_clm_baseline", seed, index, family)
            for index, (sample, family) in enumerate(baseline_pairs)
        ]

        if Counter(row["sample_id"] for row in mutation_desired) != selected_multiset:
            raise SystemExit("Mutation multiset drift")
        if Counter(row["sample_id"] for row in baseline_desired) != selected_multiset:
            raise SystemExit("Baseline multiset drift")
        if sum(row["trainer_tokens"] for row in mutation_desired) != selected_token_total:
            raise SystemExit("Mutation token total drift")
        if sum(row["trainer_tokens"] for row in baseline_desired) != selected_token_total:
            raise SystemExit("Baseline token total drift")

        mutation_file_rows, mutation_permutation = precondition_for_torch_sampler(mutation_desired, seed)
        baseline_file_rows, baseline_permutation = precondition_for_torch_sampler(baseline_desired, seed)
        seed_dir = OUT / f"seed-{seed}"
        mutation_path = seed_dir / "relation_balanced.train.alpaca.jsonl"
        baseline_path = seed_dir / "baseline.train.alpaca.jsonl"
        write_jsonl(mutation_path, mutation_file_rows)
        write_jsonl(baseline_path, baseline_file_rows)
        manifest_path = seed_dir / "sampler_manifest.json"
        manifest = {
            "schema": "https://schemas.deep-tree-echo.org/dte.exp001-sampler-manifest/v1",
            "seed": seed,
            "sampler_assumption": "torch.randperm(len(dataset), generator.manual_seed(seed))",
            "samples": SAMPLE_COUNT,
            "tokens_per_arm": selected_token_total,
            "same_sample_multiset": True,
            "baseline_randomized_seen_order": True,
            "mutation_relation_pattern": PATTERN,
            "baseline_sampler_permutation": baseline_permutation,
            "mutation_sampler_permutation": mutation_permutation,
            "baseline_dataset": str(baseline_path),
            "mutation_dataset": str(mutation_path),
            "baseline_digest": digest(baseline_path),
            "mutation_digest": digest(mutation_path),
            "requires_runtime_order_probe": True,
        }
        manifest_path.write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
        seed_reports[str(seed)] = manifest

    heldout_reports: dict[str, Any] = {}
    for split in ("validation", "test"):
        rows = []
        for sample in by_split[split]:
            cls = sample["classification"]
            rows.append({
                "instruction": sample["instruction"],
                "input": sample["input"],
                "output": sample["output"],
                "example_id": sample["example_id"],
                "sample_id": sample["sample_id"],
                "source_digest": sample["source_digest"],
                "split": split,
                "sequence_family": sample["primary_family"],
                "target_support": cls["target_support"],
                "balance_support": cls["balance_support"],
                "epistemic_overreach": cls["epistemic_overreach"],
                "trainer_tokens": sample["trainer_tokens"],
            })
        path = OUT / f"{split}.probe.alpaca.jsonl"
        write_jsonl(path, rows)
        heldout_reports[split] = {
            "rows": len(rows),
            "tokens": sum(row["trainer_tokens"] for row in rows),
            "digest": digest(path),
            "path": str(path),
        }

    pool_report = {
        family: {
            "candidate_samples": len(pool),
            "unique_episodes": len({sample["example_id"] for sample in pool}),
            "selected_occurrences": occurrence[family],
        }
        for family, pool in sorted(pools.items())
        if family in set(PATTERN)
    }
    report = {
        "schema": "https://schemas.deep-tree-echo.org/dte.exp001-curriculum-compilation/v1",
        "experiment_id": experiment["id"],
        "status": "compiled",
        "context_length": MAX_LENGTH,
        "sample_count_per_arm_seed": SAMPLE_COUNT,
        "tokens_per_arm_seed": selected_token_total,
        "exact_equal_tokens": True,
        "exact_equal_sample_multiset": True,
        "mutation_is_ordering_only": True,
        "sequence_pattern": PATTERN,
        "pool_report": pool_report,
        "coverage": coverage,
        "transition_samples_by_split": {key: len(value) for key, value in sorted(by_split.items())},
        "heldout": heldout_reports,
        "seeds": seed_reports,
        "provenance": {
            "canonical_corpus": digest(CANONICAL_PATH),
            "classifications": digest(CLASSIFICATIONS_PATH),
            "experiment": digest(EXPERIMENT_PATH),
            "tokenizer": digest(MODEL_DIR / "tokenizer.json"),
        },
        "limitations": [
            "The mutation changes curriculum order only; sample multiset and token total are exactly controlled.",
            "Runtime sampler order must be verified because Studio may use a sampler implementation different from torch.randperm.",
            "Complete target turns exceeding 1024 trainer tokens are excluded and reported; no turn is split mid-content.",
            "Classification judgments are machine-assisted and independently lineage-validated, but not human-adjudicated.",
        ],
    }
    report_path = OUT / "curriculum_compilation_report.json"
    report_path.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({
        "report": str(report_path),
        "tokens_per_arm_seed": selected_token_total,
        "samples_per_arm_seed": SAMPLE_COUNT,
        "transition_samples_by_split": report["transition_samples_by_split"],
        "excluded_turns": coverage["excluded_turns"],
        "pool_report": pool_report,
        "heldout": heldout_reports,
    }, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
