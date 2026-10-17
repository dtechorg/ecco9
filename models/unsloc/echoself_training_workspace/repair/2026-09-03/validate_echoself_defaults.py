from __future__ import annotations

import json
import sys
from pathlib import Path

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
MODEL_NAME = "echoself-stable-8192"
MODEL_PATH = r"C:\m\unsloc\echoself_training_workspace\models\echoself-stable-8192"
EXPECTED_TARGETS = ["c_attn", "c_proj", "c_fc"]
RESULT_PATH = Path(r"C:\ddd\deltecho-chat\echoself_defaults_result.json")

sys.path.insert(0, str(BACKEND_PATH))
from utils.models import load_model_defaults

by_name = load_model_defaults(MODEL_NAME)
by_path = load_model_defaults(MODEL_PATH)
result = {
    "schema": "echoself.unsloth-defaults-validation.v1",
    "model_name": MODEL_NAME,
    "model_path": MODEL_PATH,
    "targets_by_name": by_name.get("lora", {}).get("target_modules"),
    "targets_by_path": by_path.get("lora", {}).get("target_modules"),
    "modules_to_save_by_name": by_name.get("lora", {}).get("modules_to_save"),
    "max_seq_length_by_name": by_name.get("model", {}).get("max_seq_length"),
    "batch_size_by_name": by_name.get("training", {}).get("batch_size"),
    "gradient_accumulation_steps_by_name": by_name.get("training", {}).get(
        "gradient_accumulation_steps"
    ),
}
result["status"] = (
    "passed"
    if result["targets_by_name"] == EXPECTED_TARGETS
    and result["targets_by_path"] == EXPECTED_TARGETS
    else "failed"
)
with RESULT_PATH.open("w", encoding="utf-8", newline="\n") as handle:
    json.dump(result, handle, indent=2)
    handle.write("\n")
print(json.dumps(result, indent=2))
raise SystemExit(0 if result["status"] == "passed" else 1)
