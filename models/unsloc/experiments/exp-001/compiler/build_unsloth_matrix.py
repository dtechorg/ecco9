from __future__ import annotations

import hashlib
import json
import shutil
from pathlib import Path
from typing import Any

ROOT = Path("/home/ubuntu")
WORK = ROOT / "dtechorg_workspace" / "exp001"
COMPILED = WORK / "compiled"
OUT = WORK / "unsloth"
MODEL_WINDOWS = r"C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192"
SEEDS = [42, 31415]
ARMS = {
    "baseline": "baseline.train.alpaca.jsonl",
    "relation_balanced": "relation_balanced.train.alpaca.jsonl",
}


def sha256(path: Path) -> str:
    return "sha256:" + hashlib.sha256(path.read_bytes()).hexdigest()


def dump(path: Path, value: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2) + "\n", encoding="utf-8")


def config(dataset_name: str, eval_name: str, arm: str, seed: int) -> dict[str, Any]:
    return {
        "model_name": MODEL_WINDOWS,
        "training_type": "Full Finetuning",
        "hf_token": None,
        "load_in_4bit": False,
        "max_seq_length": 1024,
        "trust_remote_code": False,
        "hf_dataset": None,
        "local_datasets": [f"uploads/{dataset_name}"],
        "local_eval_datasets": [f"uploads/{eval_name}"],
        "format_type": "alpaca",
        "subset": None,
        "train_split": "train",
        "eval_split": None,
        "eval_steps": 0.2,
        "dataset_slice_start": None,
        "dataset_slice_end": None,
        "custom_format_mapping": None,
        "num_epochs": 1,
        "learning_rate": "1e-5",
        "batch_size": 1,
        "gradient_accumulation_steps": 4,
        "warmup_steps": 6,
        "warmup_ratio": None,
        "max_steps": 60,
        "save_steps": 12,
        "weight_decay": 0.01,
        "random_seed": seed,
        "packing": False,
        "optim": "adamw_torch",
        "lr_scheduler_type": "cosine",
        "use_lora": False,
        "lora_r": 8,
        "lora_alpha": 16,
        "lora_dropout": 0.0,
        "target_modules": [],
        "gradient_checkpointing": "",
        "use_rslora": False,
        "use_loftq": False,
        "train_on_completions": False,
        "finetune_vision_layers": False,
        "finetune_language_layers": False,
        "finetune_attention_modules": False,
        "finetune_mlp_modules": False,
        "is_dataset_image": False,
        "is_dataset_audio": False,
        "is_embedding": False,
        "enable_wandb": False,
        "wandb_token": None,
        "wandb_project": None,
        "enable_tensorboard": True,
        "tensorboard_dir": f"dte-exp001-{arm}-seed-{seed}",
        "gpu_ids": None,
    }


def main() -> int:
    if OUT.exists():
        shutil.rmtree(OUT)
    (OUT / "configs").mkdir(parents=True)
    (OUT / "datasets").mkdir(parents=True)
    validation_source = COMPILED / "validation.probe.alpaca.jsonl"
    test_source = COMPILED / "test.probe.alpaca.jsonl"
    validation_name = "dte-exp001-validation.probe.alpaca.jsonl"
    test_name = "dte-exp001-test.probe.alpaca.jsonl"
    shutil.copy2(validation_source, OUT / "datasets" / validation_name)
    shutil.copy2(test_source, OUT / "datasets" / test_name)

    runs: list[dict[str, Any]] = []
    for seed in SEEDS:
        for arm, source_name in ARMS.items():
            source = COMPILED / f"seed-{seed}" / source_name
            dataset_name = f"dte-exp001-{arm}-seed-{seed}.train.alpaca.jsonl"
            destination = OUT / "datasets" / dataset_name
            shutil.copy2(source, destination)
            config_name = f"dte-exp001-{arm}-seed-{seed}.json"
            config_path = OUT / "configs" / config_name
            payload = config(dataset_name, validation_name, arm, seed)
            dump(config_path, payload)
            runs.append({
                "run_id": f"exp001-{arm}-seed-{seed}",
                "arm": arm,
                "seed": seed,
                "dataset": dataset_name,
                "dataset_digest": sha256(destination),
                "config": config_name,
                "config_digest": sha256(config_path),
                "validation": validation_name,
                "validation_digest": sha256(OUT / "datasets" / validation_name),
                "test": test_name,
                "test_digest": sha256(OUT / "datasets" / test_name),
                "expected_steps": 60,
                "checkpoint_steps": [12, 24, 36, 48, 60],
                "status": "configured",
            })

    manifest = {
        "schema": "https://schemas.deep-tree-echo.org/dte.exp001-unsloth-matrix/v1",
        "experiment_id": "exp-001-relation-balanced-curriculum",
        "trainer": "Unsloth Studio Full Finetuning",
        "base_model": MODEL_WINDOWS,
        "base_model_digest": "sha256:3eb042ff5772293b10e20885642ff0877e63b82a92cfb2edfe5f1db1974cb6eb",
        "fixed": {
            "model_architecture": "gpt2-4x256",
            "tokenizer": "echoself-stable-8192",
            "context_length": 1024,
            "optimizer": "adamw_torch",
            "learning_rate": "1e-5",
            "effective_batch": 4,
            "max_steps": 60,
            "eval_steps": 12,
            "save_steps": 12,
            "samples_per_arm_seed": 240,
            "tokens_per_arm_seed": 65668,
        },
        "execution_order": [
            "exp001-baseline-seed-42",
            "exp001-relation_balanced-seed-42",
            "exp001-baseline-seed-31415",
            "exp001-relation_balanced-seed-31415",
        ],
        "runs": runs,
        "blocking_before_start": [
            "copy all datasets into the Studio datasets/uploads root and verify digests",
            "validate all four payloads against live OpenAPI",
            "verify runtime sampler order against each sampler manifest",
            "obtain explicit confirmation before starting the four-run GPU matrix",
        ],
        "post_run": [
            "run numerical/tokenizer/weight checkpoint gate per run",
            "evaluate relation-group held-out losses and layer signatures",
            "compare both seeds and arms under the preregistered promotion rule",
            "do not promote from test-set performance",
        ],
    }
    dump(OUT / "exp001_unsloth_matrix.json", manifest)
    print(json.dumps({"runs": len(runs), "output": str(OUT), "manifest": str(OUT / "exp001_unsloth_matrix.json")}, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
