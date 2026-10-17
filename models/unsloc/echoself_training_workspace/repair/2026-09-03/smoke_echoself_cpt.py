from __future__ import annotations

import json
import os
import sys
import time
import traceback
from datetime import datetime, timezone
from pathlib import Path

# Keep the smoke test deterministic and lightweight on the 2 GB MX550.
os.environ.setdefault("TOKENIZERS_PARALLELISM", "false")
os.environ.setdefault("WANDB_DISABLED", "true")

MODEL_PATH = Path(
    r"C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192"
)
DATASET_PATH = Path(
    r"C:\m\unsloc\echoself_training_workspace\data\echoself-cognitive-stable.cpt-text.jsonl"
)
OUTPUT_DIR = Path(
    r"C:\m\unsloc\echoself_training_workspace\smoke\gpt2-lora-cpt"
)
RESULT_PATH = Path(r"C:\ddd\deltecho-chat\echoself_cpt_smoke_result.json")
TARGET_MODULES = ["c_attn", "c_proj", "c_fc"]


def write_result(payload: dict) -> None:
    RESULT_PATH.parent.mkdir(parents=True, exist_ok=True)
    with RESULT_PATH.open("w", encoding="utf-8", newline="\n") as handle:
        json.dump(payload, handle, indent=2, default=str)
        handle.write("\n")


def main() -> int:
    started = time.monotonic()
    result: dict = {
        "schema": "echoself.cpt-smoke.v1",
        "started_at": datetime.now(timezone.utc).isoformat(),
        "model": str(MODEL_PATH),
        "dataset": str(DATASET_PATH),
        "target_modules": TARGET_MODULES,
        "max_seq_length": 128,
        "max_steps": 1,
        "status": "starting",
    }
    write_result(result)

    try:
        if not MODEL_PATH.is_dir():
            raise FileNotFoundError(MODEL_PATH)
        if not DATASET_PATH.is_file():
            raise FileNotFoundError(DATASET_PATH)

        import torch
        from datasets import load_dataset
        from peft import LoraConfig, TaskType, get_peft_model
        from unsloth import FastLanguageModel
        from trl import SFTConfig, SFTTrainer

        result["runtime"] = {
            "python": sys.version,
            "torch": torch.__version__,
            "cuda_available": torch.cuda.is_available(),
            "cuda_device_count": torch.cuda.device_count(),
            "cuda_device": torch.cuda.get_device_name(0) if torch.cuda.is_available() else None,
            "cuda_capability": list(torch.cuda.get_device_capability(0))
            if torch.cuda.is_available()
            else None,
        }
        if not torch.cuda.is_available():
            raise RuntimeError("CUDA is unavailable in the Unsloth training environment")

        free_before, total_memory = torch.cuda.mem_get_info(0)
        result["runtime"]["vram_total_bytes"] = total_memory
        result["runtime"]["vram_free_before_bytes"] = free_before

        model, tokenizer = FastLanguageModel.from_pretrained(
            model_name=str(MODEL_PATH),
            max_seq_length=128,
            dtype=None,
            load_in_4bit=False,
            full_finetuning=False,
            local_files_only=True,
        )
        result["tokenizer"] = {
            "pad_token": tokenizer.pad_token,
            "pad_token_id": tokenizer.pad_token_id,
            "eos_token": tokenizer.eos_token,
            "eos_token_id": tokenizer.eos_token_id,
            "vocab_size": len(tokenizer),
        }
        if tokenizer.pad_token != "<|pad|>" or tokenizer.pad_token_id != 0:
            raise RuntimeError(
                f"Unexpected persistent padding token: {tokenizer.pad_token!r} / {tokenizer.pad_token_id}"
            )

        # Unsloth 2026.8.22 routes GPT-2 through a Llama/vision target selector
        # that recognizes Linear projection families but rejects GPT-2 Conv1D blocks.
        # PEFT natively supports GPT-2 c_attn/c_proj/c_fc and sets fan_in_fan_out.
        lora_config = LoraConfig(
            task_type=TaskType.CAUSAL_LM,
            r=4,
            lora_alpha=8,
            lora_dropout=0.0,
            bias="none",
            target_modules=TARGET_MODULES,
            fan_in_fan_out=True,
        )
        model = get_peft_model(model, lora_config)
        result["adapter_backend"] = "peft-native-gpt2"
        total_parameters = sum(parameter.numel() for parameter in model.parameters())
        trainable_parameters = sum(
            parameter.numel() for parameter in model.parameters() if parameter.requires_grad
        )
        result["parameters"] = {
            "total": total_parameters,
            "trainable": trainable_parameters,
            "trainable_percent": 100.0 * trainable_parameters / total_parameters,
        }
        if trainable_parameters <= 0:
            raise RuntimeError("The repaired target modules still produce no trainable parameters")

        dataset = load_dataset("json", data_files=str(DATASET_PATH), split="train")
        if "text" not in dataset.column_names:
            raise RuntimeError(f"CPT dataset lacks text column: {dataset.column_names}")
        dataset = dataset.select(range(min(8, len(dataset))))
        first_text = dataset[0]["text"]
        result["dataset_info"] = {
            "rows_used": len(dataset),
            "columns": dataset.column_names,
            "first_text_chars": len(first_text),
            "has_echo_begin": "<|echo_begin|>" in first_text,
            "has_echo_end": "<|echo_end|>" in first_text,
        }

        OUTPUT_DIR.mkdir(parents=True, exist_ok=True)
        training_args = SFTConfig(
            output_dir=str(OUTPUT_DIR),
            per_device_train_batch_size=1,
            gradient_accumulation_steps=1,
            max_steps=1,
            warmup_steps=0,
            learning_rate=2e-4,
            logging_steps=1,
            save_strategy="no",
            report_to="none",
            fp16=True,
            bf16=False,
            optim="adamw_torch",
            dataset_text_field="text",
            max_length=128,
            packing=False,
            seed=3407,
        )
        trainer = SFTTrainer(
            model=model,
            processing_class=tokenizer,
            train_dataset=dataset,
            args=training_args,
        )
        train_output = trainer.train()
        metrics = dict(train_output.metrics)
        loss = metrics.get("train_loss")
        if loss is None:
            raise RuntimeError(f"Training completed without train_loss: {metrics}")

        free_after, _ = torch.cuda.mem_get_info(0)
        result.update(
            {
                "status": "passed",
                "metrics": metrics,
                "loss": float(loss),
                "vram_free_after_bytes": free_after,
                "elapsed_seconds": time.monotonic() - started,
                "completed_at": datetime.now(timezone.utc).isoformat(),
            }
        )
        write_result(result)
        print(json.dumps(result, indent=2, default=str))
        return 0
    except Exception as exc:
        result.update(
            {
                "status": "failed",
                "error_type": type(exc).__name__,
                "error": str(exc),
                "traceback": traceback.format_exc(),
                "elapsed_seconds": time.monotonic() - started,
                "completed_at": datetime.now(timezone.utc).isoformat(),
            }
        )
        write_result(result)
        print(json.dumps(result, indent=2, default=str), file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
