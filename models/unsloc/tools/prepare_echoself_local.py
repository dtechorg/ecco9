#!/usr/bin/env python3
"""Prepare a complete local EchoSelf model for Unsloth Studio training.

This utility never edits the source model. It copies the verified complete weights,
downloads the public GPT-2 tokenizer assets, fixes special-token IDs, validates the
normalized JSONL dataset, and writes a provenance report.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import shutil
import sys
import urllib.request
from pathlib import Path
from typing import Any

END_OF_TEXT = "<|endoftext|>"
END_OF_TEXT_ID = 50256
TOKENIZER_BASE = "https://huggingface.co/openai-community/gpt2/resolve/main"
TOKENIZER_FILES = ("vocab.json", "merges.txt", "tokenizer.json")


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def download(url: str, destination: Path) -> None:
    request = urllib.request.Request(url, headers={"User-Agent": "EchoSelf-Local-Prep/1.0"})
    temporary = destination.with_suffix(destination.suffix + ".part")
    try:
        with urllib.request.urlopen(request, timeout=60) as response, temporary.open("wb") as output:
            shutil.copyfileobj(response, output)
        temporary.replace(destination)
    finally:
        temporary.unlink(missing_ok=True)


def validate_dataset(path: Path) -> dict[str, int]:
    rows = 0
    messages = 0
    with path.open("r", encoding="utf-8-sig") as stream:
        for line_number, line in enumerate(stream, start=1):
            if not line.strip():
                continue
            rows += 1
            try:
                item = json.loads(line)
            except json.JSONDecodeError as exc:
                raise ValueError(f"Invalid JSON on line {line_number}: {exc}") from exc
            if set(item) != {"conversations"}:
                raise ValueError(
                    f"Row {line_number} must contain only 'conversations'; found {sorted(item)}"
                )
            conversations = item["conversations"]
            if not isinstance(conversations, list) or not conversations:
                raise ValueError(f"Row {line_number}: conversations must be a non-empty array")
            for message_index, message in enumerate(conversations):
                messages += 1
                if not isinstance(message, dict):
                    raise ValueError(
                        f"Row {line_number}, message {message_index}: expected object"
                    )
                if not isinstance(message.get("from"), str):
                    raise ValueError(
                        f"Row {line_number}, message {message_index}: 'from' must be a string"
                    )
                if not isinstance(message.get("value"), str):
                    raise ValueError(
                        f"Row {line_number}, message {message_index}: 'value' must be a string"
                    )
    if rows == 0:
        raise ValueError("Dataset is empty")
    return {"rows": rows, "messages": messages}


def write_json(path: Path, value: Any) -> None:
    path.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, default=Path(r"C:\m\echoself-complete"))
    parser.add_argument("--output", type=Path, default=Path(r"C:\m\echoself-trainable"))
    parser.add_argument(
        "--dataset", type=Path, default=Path(r"C:\m\echoself_training_complete.jsonl")
    )
    parser.add_argument("--overwrite", action="store_true")
    args = parser.parse_args()

    source = args.source.resolve()
    output = args.output.resolve()
    dataset = args.dataset.resolve()
    source_config = source / "config.json"
    source_weights = source / "pytorch_model.bin"

    for required in (source_config, source_weights, dataset):
        if not required.is_file():
            print(f"ERROR: required file not found: {required}", file=sys.stderr)
            return 2
    if source_weights.stat().st_size < 100_000_000:
        print(
            f"ERROR: source weights are only {source_weights.stat().st_size:,} bytes; "
            "this appears to be the incomplete lm_head-only model.",
            file=sys.stderr,
        )
        return 3

    config = json.loads(source_config.read_text(encoding="utf-8-sig"))
    expected = {
        "model_type": "gpt2",
        "vocab_size": 50257,
        "n_layer": 4,
        "n_head": 4,
        "n_embd": 256,
    }
    mismatches = {key: (config.get(key), value) for key, value in expected.items() if config.get(key) != value}
    if mismatches:
        print(f"ERROR: source architecture mismatch: {mismatches}", file=sys.stderr)
        return 4

    dataset_stats = validate_dataset(dataset)

    if output.exists():
        if not args.overwrite:
            print(f"ERROR: output already exists: {output}; use --overwrite to replace it", file=sys.stderr)
            return 5
        if output == source or source in output.parents:
            print("ERROR: refusing to overwrite the source model or a child of it", file=sys.stderr)
            return 6
        shutil.rmtree(output)
    output.mkdir(parents=True)

    shutil.copy2(source_weights, output / "pytorch_model.bin")
    config.update(
        {
            "bos_token_id": END_OF_TEXT_ID,
            "eos_token_id": END_OF_TEXT_ID,
            "pad_token_id": END_OF_TEXT_ID,
        }
    )
    write_json(output / "config.json", config)

    for filename in TOKENIZER_FILES:
        print(f"Downloading public GPT-2 tokenizer asset: {filename}")
        download(f"{TOKENIZER_BASE}/{filename}", output / filename)

    tokenizer_config = {
        "tokenizer_class": "GPT2TokenizerFast",
        "model_max_length": 1024,
        "bos_token": END_OF_TEXT,
        "eos_token": END_OF_TEXT,
        "unk_token": END_OF_TEXT,
        "pad_token": END_OF_TEXT,
        "clean_up_tokenization_spaces": True,
    }
    special_tokens = {
        "bos_token": END_OF_TEXT,
        "eos_token": END_OF_TEXT,
        "unk_token": END_OF_TEXT,
        "pad_token": END_OF_TEXT,
    }
    generation_config = {
        "_from_model_config": True,
        "bos_token_id": END_OF_TEXT_ID,
        "eos_token_id": END_OF_TEXT_ID,
        "pad_token_id": END_OF_TEXT_ID,
    }
    write_json(output / "tokenizer_config.json", tokenizer_config)
    write_json(output / "special_tokens_map.json", special_tokens)
    write_json(output / "generation_config.json", generation_config)

    report = {
        "source_model": str(source),
        "prepared_model": str(output),
        "dataset": str(dataset),
        "architecture": expected,
        "special_tokens": {
            "bos_token_id": END_OF_TEXT_ID,
            "eos_token_id": END_OF_TEXT_ID,
            "pad_token_id": END_OF_TEXT_ID,
            "pad_token": END_OF_TEXT,
        },
        "dataset_validation": dataset_stats,
        "files": {
            path.name: {"bytes": path.stat().st_size, "sha256": sha256(path)}
            for path in sorted(output.iterdir())
            if path.is_file()
        },
    }
    write_json(output / "PREPARATION_REPORT.json", report)

    print(json.dumps(report, indent=2, ensure_ascii=False))
    print("\nPrepared model is ready for a local-path Unsloth training request.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
