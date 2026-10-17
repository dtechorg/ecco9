from __future__ import annotations

import argparse
import getpass
import json
import os
import sys
import time
from pathlib import Path
from typing import Any

from unsloc_demo.client import ApiResponse, UnslocClient


REQUIRED_MODEL_FILES = (
    "config.json",
    "model.safetensors",
    "tokenizer.json",
    "tokenizer_config.json",
    "special_tokens_map.json",
)


def read_json(path: Path) -> Any:
    with path.open("r", encoding="utf-8") as handle:
        return json.load(handle)


def fail(message: str) -> None:
    raise RuntimeError(message)


def validate_payload(payload: dict[str, Any]) -> dict[str, Any]:
    model_dir = Path(payload["model_name"])
    studio_datasets_root = Path.home() / ".unsloth" / "studio" / "assets" / "datasets"

    def resolve_dataset_values(values: list[Any]) -> list[Path]:
        resolved: list[Path] = []
        for raw_value in values:
            path = Path(str(raw_value))
            if path.is_absolute():
                resolved.append(path)
                continue
            parts = path.parts
            if parts and parts[0] in {"uploads", "recipes"}:
                resolved.append(studio_datasets_root / path)
                continue
            candidates = (
                studio_datasets_root / "uploads" / path,
                studio_datasets_root / "recipes" / path,
                studio_datasets_root / path,
            )
            resolved.append(next((candidate for candidate in candidates if candidate.exists()), candidates[0]))
        return resolved

    dataset_paths = resolve_dataset_values(list(payload.get("local_datasets", [])))
    eval_dataset_paths = resolve_dataset_values(list(payload.get("local_eval_datasets", [])))
    missing_model_files = [name for name in REQUIRED_MODEL_FILES if not (model_dir / name).is_file()]
    if missing_model_files:
        fail(f"Model folder is incomplete: missing {', '.join(missing_model_files)}")
    if not dataset_paths:
        fail("At least one local training dataset is required.")
    all_dataset_paths = dataset_paths + eval_dataset_paths
    missing_datasets = [str(path) for path in all_dataset_paths if not path.is_file()]
    if missing_datasets:
        fail(f"Dataset files not found: {', '.join(missing_datasets)}")
    if set(path.resolve() for path in dataset_paths) & set(path.resolve() for path in eval_dataset_paths):
        fail("Training and evaluation datasets must be disjoint files.")

    model_config = read_json(model_dir / "config.json")
    tokenizer_config = read_json(model_dir / "tokenizer_config.json")
    special_map = read_json(model_dir / "special_tokens_map.json")
    tokenizer_data = read_json(model_dir / "tokenizer.json")

    model_type = str(model_config.get("model_type", ""))
    if model_type != "gpt2":
        fail(f"Expected GPT-2 architecture, found model_type={model_type!r}.")
    context_limit = int(model_config.get("n_positions", model_config.get("n_ctx", 0)))
    max_seq_length = int(payload.get("max_seq_length") or 0)
    if context_limit <= 0 or max_seq_length <= 0 or max_seq_length > context_limit:
        fail(f"Invalid sequence length {max_seq_length}; model context limit is {context_limit}.")

    vocab_size = int(model_config.get("vocab_size", 0))
    tokenizer_vocab = tokenizer_data.get("model", {}).get("vocab", {})
    tokenizer_vocab_size = len(tokenizer_vocab) if isinstance(tokenizer_vocab, dict) else 0
    if vocab_size != tokenizer_vocab_size:
        fail(
            f"Vocabulary mismatch: model config has {vocab_size}, tokenizer has {tokenizer_vocab_size}."
        )

    token_ids = {
        "pad_token_id": model_config.get("pad_token_id"),
        "bos_token_id": model_config.get("bos_token_id"),
        "eos_token_id": model_config.get("eos_token_id"),
    }
    for name, token_id in token_ids.items():
        if not isinstance(token_id, int) or token_id < 0 or token_id >= vocab_size:
            fail(f"Invalid {name}: {token_id!r} for vocabulary size {vocab_size}.")

    if not tokenizer_config.get("pad_token") and not special_map.get("pad_token"):
        fail("Tokenizer has no explicit pad token.")

    training_type = payload.get("training_type")
    if training_type == "Full Finetuning":
        if payload.get("load_in_4bit"):
            fail("Full finetuning payload must use load_in_4bit=false for this GPT-2 model.")
        if payload.get("target_modules"):
            fail("Full finetuning payload must not specify LoRA target modules.")
    elif training_type == "LoRA/QLoRA":
        expected = {"c_attn", "c_proj", "c_fc"}
        configured = set(payload.get("target_modules") or [])
        if not expected.issubset(configured):
            fail(f"GPT-2 LoRA requires at least {sorted(expected)}; found {sorted(configured)}.")
    else:
        fail(f"Unsupported training_type: {training_type!r}.")

    if payload.get("format_type") != "alpaca":
        fail("The finalized stable corpus requires format_type='alpaca'.")

    eval_steps = float(payload.get("eval_steps") or 0.0)
    save_steps = int(payload.get("save_steps") or 0)
    max_steps = int(payload.get("max_steps") or 0)
    if eval_dataset_paths and eval_steps <= 0:
        fail("Evaluation datasets are configured but eval_steps is disabled.")
    if eval_steps > 0 and not eval_dataset_paths:
        fail("eval_steps is enabled but no held-out evaluation dataset is configured.")
    if max_steps <= 0 or save_steps <= 0 or save_steps > max_steps:
        fail("Longer-run gating requires positive max_steps and save_steps no greater than max_steps.")
    eval_interval = max(1, round(max_steps * eval_steps)) if 0 < eval_steps < 1 else int(eval_steps)
    if eval_dataset_paths and abs(eval_interval - save_steps) > 1:
        fail(f"Evaluation interval ({eval_interval}) must align with checkpoint interval ({save_steps}).")

    def count_and_validate_rows(paths: list[Path]) -> int:
        row_count = 0
        for dataset_path in paths:
            with dataset_path.open("r", encoding="utf-8") as handle:
                for line_number, line in enumerate(handle, 1):
                    if not line.strip():
                        continue
                    row = json.loads(line)
                    for field in ("instruction", "input", "output"):
                        if field not in row or not isinstance(row[field], str):
                            fail(f"{dataset_path}:{line_number} has invalid {field!r} field.")
                    row_count += 1
        return row_count

    sampled_rows = count_and_validate_rows(dataset_paths)
    eval_rows = count_and_validate_rows(eval_dataset_paths)

    start = payload.get("dataset_slice_start")
    end = payload.get("dataset_slice_end")
    selected_rows = sampled_rows
    if isinstance(start, int) and isinstance(end, int):
        selected_rows = max(0, min(sampled_rows - 1, end) - max(0, start) + 1)
    if selected_rows == 0:
        fail("The configured dataset slice selects no rows.")

    return {
        "model_dir": str(model_dir),
        "model_type": model_type,
        "vocab_size": vocab_size,
        "pad_token_id": token_ids["pad_token_id"],
        "training_type": training_type,
        "dataset_rows": sampled_rows,
        "dataset_paths": [str(path) for path in dataset_paths],
        "eval_dataset_rows": eval_rows,
        "eval_dataset_paths": [str(path) for path in eval_dataset_paths],
        "selected_rows": selected_rows,
        "max_steps": max_steps,
        "max_seq_length": max_seq_length,
        "model_context_limit": context_limit,
        "eval_steps": eval_steps,
        "eval_interval_steps": eval_interval,
        "save_steps": save_steps,
        "optimizer": payload.get("optim"),
        "target_modules": payload.get("target_modules"),
    }


def response_view(response: ApiResponse) -> dict[str, Any]:
    return {
        "status": response.status,
        "ok": response.ok,
        "elapsed_ms": response.elapsed_ms,
        "data": response.data,
        "error": response.error,
    }


def authenticate(client: UnslocClient, args: argparse.Namespace) -> bool:
    token = args.api_key or os.getenv("UNSLOTH_API_KEY") or os.getenv("UNSLOTH_API")
    if token:
        client.set_bearer_token(token)
        return True
    if args.username:
        password = args.password or os.getenv("UNSLOTH_PASSWORD")
        if not password:
            password = getpass.getpass("Unsloth password: ")
        result = client.login(args.username, password)
        if not result.ok:
            fail(f"Login failed: {result.error or result.raw}")
        return True
    return False


def main() -> int:
    parser = argparse.ArgumentParser(
        description="Validate and safely apply an EchoSelf Unsloth training payload."
    )
    parser.add_argument(
        "--config",
        default=str(Path(__file__).with_name("training_configs") / "echoself_full_smoke.json"),
    )
    parser.add_argument("--base-url", default="http://127.0.0.1:8888")
    parser.add_argument("--api-key")
    parser.add_argument("--username")
    parser.add_argument("--password")
    parser.add_argument("--status", action="store_true")
    parser.add_argument("--reset-failed", action="store_true")
    parser.add_argument("--confirm-reset", action="store_true")
    parser.add_argument("--start", action="store_true")
    parser.add_argument("--confirm-start", action="store_true")
    parser.add_argument("--wait-for-step", type=int, default=1)
    parser.add_argument("--timeout-seconds", type=int, default=600)
    args = parser.parse_args()

    config_path = Path(args.config)
    payload = read_json(config_path)
    summary = validate_payload(payload)
    print(json.dumps({"validation": "pass", "config": str(config_path), **summary}, indent=2))

    wants_api = args.status or args.reset_failed or args.start
    if not wants_api:
        print("Validation only. No API mutation was requested.")
        return 0

    client = UnslocClient(args.base_url, timeout=30.0)
    if not authenticate(client, args):
        fail("API authentication is required. Supply --api-key, set UNSLOTH_API_KEY, or use --username.")

    status = client.training_status()
    print(json.dumps({"training_status": response_view(status)}, indent=2))
    if not status.ok:
        fail(f"Could not read training status: {status.error or status.raw}")

    status_data = status.data if isinstance(status.data, dict) else {}
    phase = status_data.get("phase")
    active = bool(status_data.get("is_training_running"))

    if args.reset_failed:
        if not args.confirm_reset:
            fail("Reset requested without --confirm-reset.")
        if active:
            fail("Training is active. Stop it explicitly before resetting; this helper will not force-stop it.")
        if phase not in {"error", "stopped", "completed", "idle"}:
            fail(f"Refusing reset from unexpected phase {phase!r}.")
        reset = client.reset_training()
        print(json.dumps({"reset": response_view(reset)}, indent=2))
        if not reset.ok:
            fail(f"Reset failed: {reset.error or reset.raw}")
        phase = "idle"
        active = False

    if args.start:
        if not args.confirm_start:
            fail("Start requested without --confirm-start.")
        if active:
            fail("Training is already active.")
        if phase == "error" and not args.reset_failed:
            fail("The current job is in error state. Re-run with --reset-failed --confirm-reset.")
        started = client.start_training(payload)
        print(json.dumps({"start": response_view(started)}, indent=2))
        if not started.ok or not isinstance(started.data, dict) or started.data.get("status") == "error":
            fail(f"Training start failed: {started.error or started.raw}")

        deadline = time.monotonic() + max(1, args.timeout_seconds)
        while time.monotonic() < deadline:
            current = client.training_status()
            if not current.ok:
                fail(f"Status polling failed: {current.error or current.raw}")
            data = current.data if isinstance(current.data, dict) else {}
            details = data.get("details") if isinstance(data.get("details"), dict) else {}
            step = int(details.get("step") or 0)
            print(json.dumps({"phase": data.get("phase"), "step": step, "message": data.get("message"), "error": data.get("error")}, ensure_ascii=False))
            if data.get("phase") == "error":
                fail(str(data.get("error") or data.get("message") or "Training failed."))
            if step >= args.wait_for_step or data.get("phase") == "completed":
                print(f"Training verification passed at step {step}.")
                return 0
            time.sleep(3)
        fail(f"Timed out after {args.timeout_seconds} seconds before step {args.wait_for_step}.")

    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except (OSError, ValueError, KeyError, json.JSONDecodeError, RuntimeError) as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        raise SystemExit(1)
