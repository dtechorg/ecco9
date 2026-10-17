from __future__ import annotations

import json
import shutil
from datetime import datetime, timezone
from pathlib import Path

import yaml

MODEL_NAME = "echoself-stable-8192"
GPT2_TARGET_MODULES = ["c_attn", "c_proj", "c_fc"]

home = Path.home()
defaults_dir = (
    home
    / ".unsloth"
    / "studio"
    / "unsloth_studio"
    / "Lib"
    / "site-packages"
    / "studio"
    / "backend"
    / "assets"
    / "configs"
    / "model_defaults"
)
default_path = defaults_dir / "default.yaml"
custom_path = defaults_dir / f"{MODEL_NAME}.yaml"
backup_path = custom_path.with_suffix(".yaml.bak")
manifest_path = Path(r"C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192\unsloth_training_repair.json")

if not default_path.is_file():
    raise FileNotFoundError(f"Unsloth Studio default configuration not found: {default_path}")

if custom_path.exists() and not backup_path.exists():
    shutil.copy2(custom_path, backup_path)

with default_path.open("r", encoding="utf-8") as handle:
    config = yaml.safe_load(handle) or {}

lora = config.setdefault("lora", {})
model = config.setdefault("model", {})
training = config.setdefault("training", {})

before = {
    "target_modules": lora.get("target_modules"),
    "modules_to_save": lora.get("modules_to_save"),
    "max_seq_length": model.get("max_seq_length"),
    "batch_size": training.get("batch_size"),
    "gradient_accumulation_steps": training.get("gradient_accumulation_steps"),
}

# GPT-2 uses Conv1D blocks named c_attn/c_proj/c_fc rather than
# Llama-family q_proj/k_proj/v_proj/o_proj/gate_proj/up_proj/down_proj.
lora["target_modules"] = GPT2_TARGET_MODULES
# The tokenizer vocabulary is already stable and no embedding resize is needed.
# Avoid invalid Llama embedding names such as embed_tokens.
lora["modules_to_save"] = []

# Conservative defaults for the 2 GB MX550. Users may raise sequence length
# after a successful smoke test, but these settings prevent immediate OOM.
model["max_seq_length"] = 512
options = model.get("max_seq_length_options")
if not isinstance(options, list):
    options = []
model["max_seq_length_options"] = sorted(set(options + [128, 256, 512, 1024]))
training["batch_size"] = 1
training["gradient_accumulation_steps"] = max(
    4, int(training.get("gradient_accumulation_steps") or 1)
)

with custom_path.open("w", encoding="utf-8", newline="\n") as handle:
    yaml.safe_dump(config, handle, sort_keys=False, allow_unicode=True)

manifest = {
    "schema": "echoself.unsloth-training-repair.v1",
    "applied_at": datetime.now(timezone.utc).isoformat(),
    "model_name": MODEL_NAME,
    "model_type": "gpt2",
    "source_defaults": str(default_path),
    "model_defaults": str(custom_path),
    "backup": str(backup_path) if backup_path.exists() else None,
    "target_modules": GPT2_TARGET_MODULES,
    "modules_to_save": [],
    "max_seq_length": 512,
    "batch_size": 1,
    "gradient_accumulation_steps": training["gradient_accumulation_steps"],
    "before": before,
}
manifest_path.parent.mkdir(parents=True, exist_ok=True)
with manifest_path.open("w", encoding="utf-8", newline="\n") as handle:
    json.dump(manifest, handle, indent=2)
    handle.write("\n")

print(json.dumps(manifest, indent=2))
