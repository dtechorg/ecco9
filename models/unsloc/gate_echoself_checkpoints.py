from __future__ import annotations

import argparse
import json
import math
import shutil
import sys
from pathlib import Path
from typing import Any

import torch
from safetensors.torch import load_file
from transformers import AutoModelForCausalLM, AutoTokenizer


ALPACA_TEMPLATE = """Below is an instruction that describes a task, paired with an input that provides further context. Write a response that appropriately completes the request.

### Instruction:
{}

### Input:
{}

### Response:
{}"""

REQUIRED_MODEL_FILES = ("config.json", "model.safetensors")
TOKENIZER_FILES = ("tokenizer.json", "tokenizer_config.json")
EXPECTED_TOKEN_IDS = {"pad_token_id": 0, "unk_token_id": 1, "bos_token_id": 2, "eos_token_id": 3}


def load_rows(path: Path) -> list[dict[str, str]]:
    rows: list[dict[str, str]] = []
    with path.open("r", encoding="utf-8") as handle:
        for line_number, line in enumerate(handle, 1):
            if not line.strip():
                continue
            row = json.loads(line)
            for field in ("instruction", "input", "output"):
                if not isinstance(row.get(field), str):
                    raise ValueError(f"{path}:{line_number}: invalid {field}")
            rows.append(row)
    return rows


def format_row(row: dict[str, str], eos_token: str) -> str:
    return ALPACA_TEMPLATE.format(row["instruction"], row["input"], row["output"]) + eos_token


def evaluate_rows(model: Any, tokenizer: Any, rows: list[dict[str, str]], max_length: int, device: torch.device) -> dict[str, Any]:
    model.eval()
    first_nll = 0.0
    first_tokens = 0
    full_nll = 0.0
    full_tokens = 0
    unknown_tokens = 0
    roundtrip_failures = 0
    truncated_rows = 0
    sequence_lengths: list[int] = []
    eos = tokenizer.eos_token or ""
    unk_id = tokenizer.unk_token_id

    with torch.inference_mode():
        for row in rows:
            text = format_row(row, eos)
            ids = tokenizer.encode(text, add_special_tokens=False)
            sequence_lengths.append(len(ids))
            if len(ids) > max_length:
                truncated_rows += 1
            if unk_id is not None:
                unknown_tokens += sum(token_id == unk_id for token_id in ids)
            if tokenizer.decode(ids, skip_special_tokens=False) != text:
                roundtrip_failures += 1
            windows = [ids[start:start + max_length] for start in range(0, len(ids), max_length)]
            for window_index, window in enumerate(windows):
                if len(window) < 2:
                    continue
                input_ids = torch.tensor([window], dtype=torch.long, device=device)
                output = model(input_ids=input_ids, labels=input_ids)
                predicted = len(window) - 1
                nll = float(output.loss.detach().cpu()) * predicted
                full_nll += nll
                full_tokens += predicted
                if window_index == 0:
                    first_nll += nll
                    first_tokens += predicted

    first_loss = first_nll / first_tokens
    full_loss = full_nll / full_tokens
    return {
        "rows": len(rows),
        "tokens_first_window": first_tokens,
        "tokens_full_coverage": full_tokens,
        "truncated_rows": truncated_rows,
        "truncated_fraction": truncated_rows / len(rows) if rows else 0.0,
        "sequence_min": min(sequence_lengths) if sequence_lengths else 0,
        "sequence_max": max(sequence_lengths) if sequence_lengths else 0,
        "unknown_tokens": unknown_tokens,
        "roundtrip_failures": roundtrip_failures,
        "trainer_aligned_loss": first_loss,
        "trainer_aligned_perplexity": math.exp(min(first_loss, 50.0)),
        "full_coverage_chunked_loss": full_loss,
        "full_coverage_chunked_perplexity": math.exp(min(full_loss, 50.0)),
    }


def numeric_health(trainer_state_path: Path, grad_norm_limit: float) -> dict[str, Any]:
    state = json.loads(trainer_state_path.read_text(encoding="utf-8"))
    history = state.get("log_history", [])
    losses = [entry["loss"] for entry in history if isinstance(entry.get("loss"), (int, float))]
    eval_losses = [entry["eval_loss"] for entry in history if isinstance(entry.get("eval_loss"), (int, float))]
    grad_norms = [entry["grad_norm"] for entry in history if isinstance(entry.get("grad_norm"), (int, float))]
    values = losses + eval_losses + grad_norms
    finite = all(math.isfinite(float(value)) for value in values)
    max_grad = max(grad_norms) if grad_norms else None
    return {
        "global_step": state.get("global_step"),
        "epoch": state.get("epoch"),
        "train_losses": losses,
        "native_eval_losses": eval_losses,
        "gradient_norms": grad_norms,
        "maximum_gradient_norm": max_grad,
        "all_finite": finite,
        "gradient_norm_within_limit": max_grad is None or max_grad <= grad_norm_limit,
    }


def compare_weights(baseline_path: Path, candidate_path: Path) -> dict[str, Any]:
    baseline = load_file(str(baseline_path), device="cpu")
    candidate = load_file(str(candidate_path), device="cpu")
    common = sorted(set(baseline) & set(candidate))
    if not common or set(baseline) != set(candidate):
        return {
            "compatible": False,
            "baseline_only_keys": sorted(set(baseline) - set(candidate))[:20],
            "candidate_only_keys": sorted(set(candidate) - set(baseline))[:20],
        }
    delta_sq = 0.0
    baseline_sq = 0.0
    max_abs = 0.0
    changed = 0
    parameters = 0
    for name in common:
        base_tensor = baseline[name].float()
        candidate_tensor = candidate[name].float()
        delta = candidate_tensor - base_tensor
        delta_sq += float(torch.sum(delta * delta))
        baseline_sq += float(torch.sum(base_tensor * base_tensor))
        max_abs = max(max_abs, float(torch.max(torch.abs(delta))))
        changed += int(torch.count_nonzero(delta))
        parameters += delta.numel()
    return {
        "compatible": True,
        "parameters": parameters,
        "changed_parameters": changed,
        "changed_fraction": changed / parameters,
        "delta_l2": math.sqrt(delta_sq),
        "baseline_l2": math.sqrt(baseline_sq),
        "relative_l2": math.sqrt(delta_sq / baseline_sq),
        "max_abs_delta": max_abs,
    }


def load_model(model_dir: Path, device: torch.device) -> Any:
    model = AutoModelForCausalLM.from_pretrained(
        model_dir,
        local_files_only=True,
        torch_dtype=torch.float32,
    )
    return model.to(device)


def checkpoint_number(path: Path) -> int:
    try:
        return int(path.name.split("-", 1)[1])
    except (IndexError, ValueError):
        return 10**12


def copy_promotion(candidate: Path, run_dir: Path, destination: Path, report: dict[str, Any]) -> None:
    if destination.exists():
        shutil.rmtree(destination)
    destination.mkdir(parents=True)
    for filename in ("config.json", "generation_config.json", "model.safetensors", "training_args.bin"):
        source = candidate / filename
        if source.is_file():
            shutil.copy2(source, destination / filename)
    for filename in TOKENIZER_FILES + ("special_tokens_map.json",):
        source = candidate / filename
        if not source.is_file():
            source = run_dir / filename
        if source.is_file():
            shutil.copy2(source, destination / filename)
    state = candidate / "trainer_state.json"
    if state.is_file():
        shutil.copy2(state, destination / state.name)
    (destination / "promotion_manifest.json").write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")


def write_markdown(report: dict[str, Any], path: Path) -> None:
    baseline = report["baseline_validation"]
    lines = [
        "# EchoSelf Checkpoint Gate Report",
        "",
        f"**Run directory:** `{report['run_dir']}`  ",
        f"**Baseline model:** `{report['baseline_model']}`  ",
        f"**Selected checkpoint:** `{report.get('selected_checkpoint') or 'None'}`  ",
        f"**Promotion result:** **{'PASS' if report.get('selected_checkpoint') else 'BLOCKED'}**",
        "",
        "## Baseline",
        "",
        "| Metric | Value |",
        "|---|---:|",
        f"| Trainer-aligned validation loss | {baseline['trainer_aligned_loss']:.6f} |",
        f"| Full-coverage validation loss | {baseline['full_coverage_chunked_loss']:.6f} |",
        f"| Validation rows truncated at context limit | {baseline['truncated_rows']} / {baseline['rows']} |",
        "",
        "## Candidate checkpoints",
        "",
        "| Checkpoint | Step | Validation loss | Full-coverage loss | Max grad norm | Relative weight delta | Eligible |",
        "|---|---:|---:|---:|---:|---:|---|",
    ]
    for candidate in report["candidates"]:
        validation = candidate.get("validation", {})
        numeric = candidate.get("numeric_health", {})
        weights = candidate.get("weight_delta", {})
        lines.append(
            f"| {candidate['name']} | {numeric.get('global_step', '—')} | "
            f"{validation.get('trainer_aligned_loss', float('nan')):.6f} | "
            f"{validation.get('full_coverage_chunked_loss', float('nan')):.6f} | "
            f"{numeric.get('maximum_gradient_norm') if numeric.get('maximum_gradient_norm') is not None else '—'} | "
            f"{weights.get('relative_l2', float('nan')):.6f} | "
            f"{'Yes' if candidate.get('eligible') else 'No'} |"
        )
    lines += [
        "",
        "## Gate policy",
        "",
        f"The gate requires finite metrics, gradient norm at or below {report['thresholds']['maximum_gradient_norm']}, tokenizer integrity, both validation losses below the starting baseline, and relative weight movement at or below {report['thresholds']['maximum_relative_weight_delta']}. Test loss is measured only for the selected validation winner and is not used for selection.",
        "",
    ]
    if report.get("selected_test"):
        test = report["selected_test"]
        lines += [
            "## Selected-checkpoint test evaluation",
            "",
            "| Metric | Value |",
            "|---|---:|",
            f"| Trainer-aligned test loss | {test['trainer_aligned_loss']:.6f} |",
            f"| Full-coverage test loss | {test['full_coverage_chunked_loss']:.6f} |",
            f"| Unknown tokens | {test['unknown_tokens']} |",
            f"| Round-trip failures | {test['roundtrip_failures']} |",
            "",
        ]
    path.write_text("\n".join(lines), encoding="utf-8")


def main() -> int:
    parser = argparse.ArgumentParser(description="Evaluate and gate EchoSelf checkpoints.")
    parser.add_argument("--run-dir", required=True)
    parser.add_argument("--baseline-model", required=True)
    parser.add_argument("--validation", required=True)
    parser.add_argument("--test")
    parser.add_argument("--output-dir", required=True)
    parser.add_argument("--max-length", type=int, default=1024)
    parser.add_argument("--maximum-gradient-norm", type=float, default=10.0)
    parser.add_argument("--maximum-relative-weight-delta", type=float, default=0.02)
    parser.add_argument("--maximum-regression-from-best", type=float, default=0.02)
    parser.add_argument("--device", choices=("auto", "cpu", "cuda"), default="auto")
    parser.add_argument("--promote-dir")
    args = parser.parse_args()

    run_dir = Path(args.run_dir)
    baseline_dir = Path(args.baseline_model)
    validation_path = Path(args.validation)
    test_path = Path(args.test) if args.test else None
    output_dir = Path(args.output_dir)
    output_dir.mkdir(parents=True, exist_ok=True)

    if args.device == "cuda" or (args.device == "auto" and torch.cuda.is_available()):
        device = torch.device("cuda")
    else:
        device = torch.device("cpu")

    for directory, label in ((run_dir, "run"), (baseline_dir, "baseline")):
        if not directory.is_dir():
            raise FileNotFoundError(f"{label} directory does not exist: {directory}")
    for filename in REQUIRED_MODEL_FILES + TOKENIZER_FILES:
        if not (baseline_dir / filename).is_file():
            raise FileNotFoundError(f"Baseline is missing {filename}: {baseline_dir}")

    tokenizer = AutoTokenizer.from_pretrained(baseline_dir, local_files_only=True, use_fast=True)
    actual_ids = {
        "pad_token_id": tokenizer.pad_token_id,
        "unk_token_id": tokenizer.unk_token_id,
        "bos_token_id": tokenizer.bos_token_id,
        "eos_token_id": tokenizer.eos_token_id,
    }
    tokenizer_integrity = {
        "vocab_size": len(tokenizer),
        "token_ids": actual_ids,
        "vocab_size_valid": len(tokenizer) == 8192,
        "token_ids_valid": actual_ids == EXPECTED_TOKEN_IDS,
    }

    validation_rows = load_rows(validation_path)
    baseline_model = load_model(baseline_dir, device)
    baseline_validation = evaluate_rows(baseline_model, tokenizer, validation_rows, args.max_length, device)
    del baseline_model
    if device.type == "cuda":
        torch.cuda.empty_cache()

    checkpoints = sorted(
        [path for path in run_dir.glob("checkpoint-*") if path.is_dir()],
        key=checkpoint_number,
    )
    if not checkpoints and (run_dir / "model.safetensors").is_file():
        checkpoints = [run_dir]

    candidates: list[dict[str, Any]] = []
    running_best = float("inf")
    for checkpoint in checkpoints:
        missing = [filename for filename in REQUIRED_MODEL_FILES if not (checkpoint / filename).is_file()]
        state_path = checkpoint / "trainer_state.json"
        if not state_path.is_file():
            missing.append("trainer_state.json")
        candidate: dict[str, Any] = {"name": checkpoint.name, "path": str(checkpoint), "missing_files": missing}
        if missing:
            candidate["eligible"] = False
            candidate["failed_gates"] = ["checkpoint_completeness"]
            candidates.append(candidate)
            continue

        numeric = numeric_health(state_path, args.maximum_gradient_norm)
        model = load_model(checkpoint, device)
        validation = evaluate_rows(model, tokenizer, validation_rows, args.max_length, device)
        del model
        if device.type == "cuda":
            torch.cuda.empty_cache()
        weights = compare_weights(baseline_dir / "model.safetensors", checkpoint / "model.safetensors")

        failed: list[str] = []
        if not numeric["all_finite"]:
            failed.append("non_finite_metric")
        if not numeric["gradient_norm_within_limit"]:
            failed.append("gradient_norm")
        if not tokenizer_integrity["vocab_size_valid"] or not tokenizer_integrity["token_ids_valid"]:
            failed.append("tokenizer_identity")
        if validation["unknown_tokens"] != 0 or validation["roundtrip_failures"] != 0:
            failed.append("tokenizer_validation")
        if validation["trainer_aligned_loss"] >= baseline_validation["trainer_aligned_loss"]:
            failed.append("trainer_aligned_validation_not_improved")
        if validation["full_coverage_chunked_loss"] >= baseline_validation["full_coverage_chunked_loss"]:
            failed.append("full_coverage_validation_not_improved")
        if not weights.get("compatible") or weights.get("relative_l2", float("inf")) > args.maximum_relative_weight_delta:
            failed.append("weight_delta")
        if running_best < float("inf") and validation["full_coverage_chunked_loss"] > running_best + args.maximum_regression_from_best:
            failed.append("regression_from_best")
        running_best = min(running_best, validation["full_coverage_chunked_loss"])

        candidate.update({
            "numeric_health": numeric,
            "validation": validation,
            "weight_delta": weights,
            "eligible": not failed,
            "failed_gates": failed,
        })
        candidates.append(candidate)

    eligible = [candidate for candidate in candidates if candidate.get("eligible")]
    selected = min(eligible, key=lambda item: item["validation"]["full_coverage_chunked_loss"]) if eligible else None

    report: dict[str, Any] = {
        "schema": "dte.checkpoint-gate/1.0.0",
        "run_dir": str(run_dir),
        "baseline_model": str(baseline_dir),
        "device": str(device),
        "validation_dataset": str(validation_path),
        "test_dataset": str(test_path) if test_path else None,
        "tokenizer_integrity": tokenizer_integrity,
        "baseline_validation": baseline_validation,
        "thresholds": {
            "maximum_gradient_norm": args.maximum_gradient_norm,
            "maximum_relative_weight_delta": args.maximum_relative_weight_delta,
            "maximum_regression_from_best": args.maximum_regression_from_best,
        },
        "candidates": candidates,
        "selected_checkpoint": selected["path"] if selected else None,
    }

    if selected and test_path:
        selected_model = load_model(Path(selected["path"]), device)
        report["selected_test"] = evaluate_rows(selected_model, tokenizer, load_rows(test_path), args.max_length, device)
        del selected_model
        if device.type == "cuda":
            torch.cuda.empty_cache()

    (output_dir / "checkpoint_gate_report.json").write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    write_markdown(report, output_dir / "CHECKPOINT_GATE_REPORT.md")

    if selected and args.promote_dir:
        promotion_report = dict(report)
        promotion_report["promotion_destination"] = args.promote_dir
        copy_promotion(Path(selected["path"]), run_dir, Path(args.promote_dir), promotion_report)

    print(json.dumps({
        "device": str(device),
        "checkpoint_count": len(candidates),
        "eligible_count": len(eligible),
        "selected_checkpoint": report["selected_checkpoint"],
        "report": str(output_dir / "checkpoint_gate_report.json"),
    }, indent=2))
    return 0 if selected else 2


if __name__ == "__main__":
    sys.exit(main())
