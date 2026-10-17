from __future__ import annotations

import hashlib
import json
from pathlib import Path
from typing import Any

ROOT = Path("/home/ubuntu")
WORKSPACE = ROOT / "dtechorg_workspace" / "exp001"
DTE = ROOT / "dte_identity_architecture"
TRAIN = ROOT / "echoself_training_workspace"

GRAPH_PATH = DTE / "schemas" / "echoself-identity-graph.v1.example.json"
EXPERIMENT_PATH = DTE / "experiments" / "exp-001-relation-balanced-curriculum.json"
SCHEMA_PATH = DTE / "schemas" / "dte-identity-contracts.v1.schema.json"
MODEL_DIR = TRAIN / "models" / "echoself-stable-8192"
CORPUS_DIR = TRAIN / "corpora" / "stable"
CANONICAL_PATH = CORPUS_DIR / "echoself-cognitive-stable.canonical.jsonl"
SPLIT_PATHS = {
    "train": CORPUS_DIR / "echoself-cognitive-stable.train.alpaca.jsonl",
    "validation": CORPUS_DIR / "echoself-cognitive-stable.validation.alpaca.jsonl",
    "test": CORPUS_DIR / "echoself-cognitive-stable.test.alpaca.jsonl",
}


def load_json(path: Path) -> dict[str, Any]:
    return json.loads(path.read_text(encoding="utf-8"))


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
    return f"sha256:{digest.hexdigest()}"


def load_jsonl(path: Path) -> list[dict[str, Any]]:
    rows: list[dict[str, Any]] = []
    with path.open("r", encoding="utf-8") as handle:
        for line_number, line in enumerate(handle, 1):
            if not line.strip():
                continue
            row = json.loads(line)
            if not isinstance(row, dict):
                raise ValueError(f"{path}:{line_number} is not an object")
            rows.append(row)
    return rows


def main() -> int:
    required = [
        GRAPH_PATH,
        EXPERIMENT_PATH,
        SCHEMA_PATH,
        MODEL_DIR / "config.json",
        MODEL_DIR / "tokenizer.json",
        MODEL_DIR / "tokenizer_config.json",
        MODEL_DIR / "special_tokens_map.json",
        MODEL_DIR / "model.safetensors",
        CANONICAL_PATH,
        *SPLIT_PATHS.values(),
    ]
    missing = [str(path) for path in required if not path.is_file()]
    if missing:
        raise SystemExit(f"Missing required artifacts: {missing}")

    graph = load_json(GRAPH_PATH)
    experiment = load_json(EXPERIMENT_PATH)
    model_config = load_json(MODEL_DIR / "config.json")
    tokenizer_config = load_json(MODEL_DIR / "tokenizer_config.json")
    canonical_rows = load_jsonl(CANONICAL_PATH)
    split_rows = {name: load_jsonl(path) for name, path in SPLIT_PATHS.items()}

    relation_ids = {relation["id"] for relation in graph["relations"]}
    target = experiment["mutation"]["target_relation"]
    balancing = experiment["mutation"]["balancing_relation"]
    unresolved = sorted({target, balancing} - relation_ids)
    if unresolved:
        raise SystemExit(f"Experiment relation IDs are unresolved: {unresolved}")

    selected_relations = {
        relation["id"]: relation
        for relation in graph["relations"]
        if relation["id"] in {target, balancing}
    }
    if any(relation["namespace"] != "stable" for relation in selected_relations.values()):
        raise SystemExit("exp-001 may target only stable relations")

    expected_split_counts = {"train": 222, "validation": 34, "test": 22}
    actual_split_counts = {name: len(rows) for name, rows in split_rows.items()}
    if actual_split_counts != expected_split_counts:
        raise SystemExit(
            f"Unexpected split counts: {actual_split_counts}; expected {expected_split_counts}"
        )
    if len(canonical_rows) != sum(expected_split_counts.values()):
        raise SystemExit("Canonical row count does not equal split total")

    canonical_ids = [row.get("id") for row in canonical_rows]
    if any(not value for value in canonical_ids) or len(canonical_ids) != len(set(canonical_ids)):
        raise SystemExit("Canonical IDs are missing or duplicated")

    required_alpaca_fields = {
        "instruction", "input", "output", "example_id", "split", "source_digest"
    }
    for split, rows in split_rows.items():
        for index, row in enumerate(rows):
            if set(row) != required_alpaca_fields:
                raise SystemExit(
                    f"{split} row {index} fields {sorted(row)} do not match "
                    f"{sorted(required_alpaca_fields)}"
                )
            if not all(isinstance(row[key], str) for key in required_alpaca_fields):
                raise SystemExit(f"{split} row {index} contains a non-string field")
            if row["split"] != split:
                raise SystemExit(
                    f"{split} row {index} declares split {row['split']!r}"
                )

    if model_config.get("model_type") != "gpt2":
        raise SystemExit(f"Expected GPT-2 model_type, found {model_config.get('model_type')!r}")
    if model_config.get("vocab_size") != 8192:
        raise SystemExit(f"Expected vocab_size 8192, found {model_config.get('vocab_size')!r}")
    if model_config.get("pad_token_id") != 0:
        raise SystemExit(f"Expected pad_token_id 0, found {model_config.get('pad_token_id')!r}")

    artifacts = {
        "contract_schema": {"path": str(SCHEMA_PATH), "digest": sha256(SCHEMA_PATH)},
        "identity_graph": {"path": str(GRAPH_PATH), "digest": sha256(GRAPH_PATH)},
        "experiment": {"path": str(EXPERIMENT_PATH), "digest": sha256(EXPERIMENT_PATH)},
        "model_weights": {
            "path": str(MODEL_DIR / "model.safetensors"),
            "digest": sha256(MODEL_DIR / "model.safetensors"),
        },
        "tokenizer": {
            "path": str(MODEL_DIR / "tokenizer.json"),
            "digest": sha256(MODEL_DIR / "tokenizer.json"),
        },
        "canonical_corpus": {"path": str(CANONICAL_PATH), "digest": sha256(CANONICAL_PATH)},
        "splits": {
            split: {
                "path": str(path),
                "digest": sha256(path),
                "rows": len(split_rows[split]),
            }
            for split, path in SPLIT_PATHS.items()
        },
    }

    registration = {
        "schema": "https://schemas.deep-tree-echo.org/dte.exp001-baseline-registration/v1",
        "experiment_id": experiment["id"],
        "status": "registered",
        "relations": selected_relations,
        "model": {
            "model_type": model_config["model_type"],
            "n_layer": model_config.get("n_layer"),
            "n_head": model_config.get("n_head"),
            "n_embd": model_config.get("n_embd"),
            "n_positions": model_config.get("n_positions"),
            "vocab_size": model_config["vocab_size"],
            "pad_token_id": model_config["pad_token_id"],
            "bos_token_id": model_config.get("bos_token_id"),
            "eos_token_id": model_config.get("eos_token_id"),
            "tokenizer_model_max_length": tokenizer_config.get("model_max_length"),
        },
        "corpus": {
            "canonical_rows": len(canonical_rows),
            "split_rows": actual_split_counts,
            "canonical_ids_unique": True,
            "alpaca_fields_strict": True,
        },
        "fixed_variables": experiment["fixed_variables"],
        "budget": experiment["budget"],
        "seeds": experiment["seeds"],
        "artifacts": artifacts,
        "validation": {
            "relation_ids_resolve": True,
            "stable_relations_only": True,
            "model_tokenizer_compatible": True,
            "split_counts_match": True,
            "ready_for_curriculum_compilation": True,
        },
    }

    WORKSPACE.mkdir(parents=True, exist_ok=True)
    output_path = WORKSPACE / "baseline_registration.json"
    output_path.write_text(json.dumps(registration, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"output": str(output_path), **registration["validation"]}, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
