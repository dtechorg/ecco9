from __future__ import annotations

import gc
import json
import sys
import traceback
from pathlib import Path

import torch

MODEL_PATH = Path(
    r"C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192"
)
RESULT_PATH = Path(r"C:\ddd\deltecho-chat\studio_gpt2_patch_result.json")
BACKEND_PATH = (
    Path.home()
    / ".unsloth"
    / "studio"
    / "unsloth_studio"
    / "Lib"
    / "site-packages"
    / "studio"
    / "backend"
)
TARGET_MODULES = ["c_attn", "c_proj", "c_fc"]


def write_result(result: dict) -> None:
    with RESULT_PATH.open("w", encoding="utf-8", newline="\n") as handle:
        json.dump(result, handle, indent=2, default=str)
        handle.write("\n")


def main() -> int:
    result: dict = {
        "schema": "echoself.studio-gpt2-patch-validation.v1",
        "backend_path": str(BACKEND_PATH),
        "model_path": str(MODEL_PATH),
        "target_modules": TARGET_MODULES,
        "status": "starting",
    }
    write_result(result)
    try:
        sys.path.insert(0, str(BACKEND_PATH))
        from core.training.trainer import UnslothTrainer

        trainer = UnslothTrainer()
        loaded = trainer.load_model(
            model_name=str(MODEL_PATH),
            max_seq_length=128,
            load_in_4bit=False,
            full_finetuning=False,
            local_files_only=True,
        )
        if not loaded:
            raise RuntimeError(f"Studio trainer did not load the model: {trainer.model_load_error}")

        prepared = trainer.prepare_model_for_training(
            use_lora=True,
            target_modules=TARGET_MODULES,
            lora_r=4,
            lora_alpha=8,
            lora_dropout=0.0,
            use_gradient_checkpointing=False,
            modules_to_save=[],
        )
        if not prepared:
            raise RuntimeError("Studio trainer did not prepare GPT-2 adapters")

        trainable = sum(
            parameter.numel()
            for parameter in trainer.model.parameters()
            if parameter.requires_grad
        )
        total = sum(parameter.numel() for parameter in trainer.model.parameters())
        result.update(
            {
                "status": "passed",
                "model_type": trainer.model.config.model_type,
                "trainable_parameters": trainable,
                "total_parameters": total,
                "trainable_percent": 100.0 * trainable / total,
                "cuda_available": torch.cuda.is_available(),
                "cuda_device": torch.cuda.get_device_name(0)
                if torch.cuda.is_available()
                else None,
            }
        )
        if trainable <= 0:
            raise RuntimeError("Patched Studio path produced no trainable parameters")
        write_result(result)
        print(json.dumps(result, indent=2))
        return 0
    except Exception as exc:
        result.update(
            {
                "status": "failed",
                "error_type": type(exc).__name__,
                "error": str(exc),
                "traceback": traceback.format_exc(),
            }
        )
        write_result(result)
        print(json.dumps(result, indent=2), file=sys.stderr)
        return 1
    finally:
        gc.collect()
        if torch.cuda.is_available():
            torch.cuda.empty_cache()


if __name__ == "__main__":
    raise SystemExit(main())
