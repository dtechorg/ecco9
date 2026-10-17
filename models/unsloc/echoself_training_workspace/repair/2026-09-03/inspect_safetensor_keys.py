#!/usr/bin/env python3
"""Inspect a safetensors file's parameter keys without loading tensor data."""

from __future__ import annotations

import json
import sys
from collections import Counter
from pathlib import Path

from safetensors import safe_open


def main() -> None:
    model_path = Path(sys.argv[1]).resolve()
    output_path = Path(sys.argv[2]).resolve()
    tensor_path = model_path / "model.safetensors"

    with safe_open(tensor_path, framework="pt", device="cpu") as handle:
        keys = list(handle.keys())

    leaf_names = Counter()
    matched_keys: list[str] = []
    for key in keys:
        parts = key.split(".")
        if len(parts) >= 2:
            leaf_names[parts[-2]] += 1
        if any(name in key for name in ("c_attn", "c_proj", "c_fc", "q_proj")):
            matched_keys.append(key)

    payload = {
        "tensor_path": str(tensor_path),
        "tensor_count": len(keys),
        "module_leaf_counts": dict(sorted(leaf_names.items())),
        "matched_keys": matched_keys,
    }
    output_path.write_text(json.dumps(payload, indent=2), encoding="utf-8")
    print(output_path)


if __name__ == "__main__":
    main()
