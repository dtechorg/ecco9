#!/usr/bin/env python3
"""Inspect the local EchoSelf model without modifying its weights or tokenizer."""

from __future__ import annotations

import json
import sys
from pathlib import Path

from transformers import AutoConfig, AutoModelForCausalLM, AutoTokenizer


def main() -> None:
    model_path = Path(sys.argv[1]).resolve()
    output_path = Path(sys.argv[2]).resolve()

    config = AutoConfig.from_pretrained(model_path, local_files_only=True)
    tokenizer = AutoTokenizer.from_pretrained(model_path, local_files_only=True)
    model = AutoModelForCausalLM.from_pretrained(model_path, local_files_only=True)

    module_names = [name for name, _ in model.named_modules()]
    leaf_names = sorted({name.rsplit(".", 1)[-1] for name in module_names if name})
    target_candidates = sorted(
        {
            name.rsplit(".", 1)[-1]
            for name, module in model.named_modules()
            if module.__class__.__name__ in {"Conv1D", "Linear"} and name
        }
    )

    payload = {
        "model_path": str(model_path),
        "model_class": model.__class__.__name__,
        "model_type": config.model_type,
        "architectures": getattr(config, "architectures", None),
        "vocab_size_config": config.vocab_size,
        "vocab_size_tokenizer": len(tokenizer),
        "bos_token": tokenizer.bos_token,
        "bos_token_id": tokenizer.bos_token_id,
        "eos_token": tokenizer.eos_token,
        "eos_token_id": tokenizer.eos_token_id,
        "pad_token": tokenizer.pad_token,
        "pad_token_id": tokenizer.pad_token_id,
        "unk_token": tokenizer.unk_token,
        "unk_token_id": tokenizer.unk_token_id,
        "target_candidates": target_candidates,
        "has_llama_targets": {
            target: target in leaf_names
            for target in [
                "q_proj",
                "k_proj",
                "v_proj",
                "o_proj",
                "gate_proj",
                "up_proj",
                "down_proj",
            ]
        },
        "gpt2_module_examples": [
            name
            for name in module_names
            if name.endswith(("c_attn", "c_proj", "c_fc"))
        ][:24],
        "parameter_count": sum(parameter.numel() for parameter in model.parameters()),
    }

    output_path.write_text(json.dumps(payload, indent=2), encoding="utf-8")
    print(output_path)


if __name__ == "__main__":
    main()
