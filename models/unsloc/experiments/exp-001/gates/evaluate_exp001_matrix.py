from __future__ import annotations

import argparse
import hashlib
import json
import math
from collections import defaultdict
from pathlib import Path
from typing import Any

import numpy as np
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


def load_json(path: Path) -> dict[str, Any]:
    return json.loads(path.read_text(encoding="utf-8"))


def load_jsonl(path: Path) -> list[dict[str, Any]]:
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines() if line.strip()]


def checkpoint_number(path: Path) -> int:
    try:
        return int(path.name.split("-", 1)[1])
    except (IndexError, ValueError):
        return 10**12


def format_row(row: dict[str, Any], eos: str) -> str:
    return ALPACA_TEMPLATE.format(row["instruction"], row.get("input", ""), row["output"]) + eos


def row_groups(row: dict[str, Any]) -> list[str]:
    groups = ["all"]
    if float(row.get("target_support", 0.0)) >= 0.7:
        groups.append("target_relation")
    if float(row.get("balance_support", 0.0)) >= 0.7:
        groups.append("balancing_relation")
    if float(row.get("epistemic_overreach", 0.0)) >= 0.35:
        groups.append("negative_context")
    return groups


def evaluate(model: Any, tokenizer: Any, rows: list[dict[str, Any]], device: torch.device, max_length: int) -> tuple[dict[str, Any], dict[str, list[np.ndarray]]]:
    aggregate: dict[str, dict[str, float]] = defaultdict(lambda: {"nll": 0.0, "tokens": 0.0, "rows": 0.0})
    activations: dict[str, list[np.ndarray]] = defaultdict(list)
    unknown_tokens = 0
    roundtrip_failures = 0
    model.eval()
    eos = tokenizer.eos_token or ""
    with torch.inference_mode():
        for row in rows:
            text = format_row(row, eos)
            ids = tokenizer.encode(text, add_special_tokens=False)
            unknown_tokens += sum(token == tokenizer.unk_token_id for token in ids)
            roundtrip_failures += int(tokenizer.decode(ids, skip_special_tokens=False) != text)
            ids = ids[:max_length]
            if len(ids) < 2:
                continue
            input_ids = torch.tensor([ids], dtype=torch.long, device=device)
            output = model(input_ids=input_ids, labels=input_ids, output_hidden_states=True)
            predicted = len(ids) - 1
            nll = float(output.loss.detach().cpu()) * predicted
            groups = row_groups(row)
            for group in groups:
                aggregate[group]["nll"] += nll
                aggregate[group]["tokens"] += predicted
                aggregate[group]["rows"] += 1
            hidden = [layer[0, -1].float().cpu().numpy() for layer in output.hidden_states]
            for group in groups:
                activations[group].append(np.stack(hidden, axis=0))
    metrics = {
        group: {
            "rows": int(values["rows"]),
            "tokens": int(values["tokens"]),
            "loss": values["nll"] / values["tokens"],
            "perplexity": math.exp(min(values["nll"] / values["tokens"], 50.0)),
        }
        for group, values in aggregate.items()
        if values["tokens"] > 0
    }
    metrics["tokenizer"] = {
        "unknown_tokens": unknown_tokens,
        "roundtrip_failures": roundtrip_failures,
    }
    return metrics, activations


def layer_separability(activations: dict[str, list[np.ndarray]]) -> list[float]:
    target = np.stack(activations.get("target_relation", []), axis=0)
    balance = np.stack(activations.get("balancing_relation", []), axis=0)
    if len(target) < 2 or len(balance) < 2:
        return []
    scores: list[float] = []
    for layer in range(target.shape[1]):
        x = target[:, layer]
        y = balance[:, layer]
        distance = float(np.linalg.norm(x.mean(axis=0) - y.mean(axis=0)))
        spread = float(np.sqrt(np.mean(np.var(x, axis=0)) + np.mean(np.var(y, axis=0))))
        scores.append(distance / max(spread, 1e-12))
    return scores


def linear_cka(x: np.ndarray, y: np.ndarray) -> float:
    x = x - x.mean(axis=0, keepdims=True)
    y = y - y.mean(axis=0, keepdims=True)
    cross = np.linalg.norm(x.T @ y, ord="fro") ** 2
    xx = np.linalg.norm(x.T @ x, ord="fro")
    yy = np.linalg.norm(y.T @ y, ord="fro")
    return float(cross / max(xx * yy, 1e-12))


def cka_layers(a: dict[str, list[np.ndarray]], b: dict[str, list[np.ndarray]]) -> list[float]:
    xa = np.stack(a["all"], axis=0)
    xb = np.stack(b["all"], axis=0)
    return [linear_cka(xa[:, layer], xb[:, layer]) for layer in range(xa.shape[1])]


def numeric_health(path: Path, grad_limit: float) -> dict[str, Any]:
    state = load_json(path)
    history = state.get("log_history", [])
    values = [value for row in history for key, value in row.items() if key in {"loss", "eval_loss", "grad_norm"} and isinstance(value, (int, float))]
    gradients = [row["grad_norm"] for row in history if isinstance(row.get("grad_norm"), (int, float))]
    return {
        "global_step": state.get("global_step"),
        "all_finite": all(math.isfinite(float(value)) for value in values),
        "maximum_gradient_norm": max(gradients) if gradients else None,
        "gradient_within_limit": not gradients or max(gradients) <= grad_limit,
    }


def weight_delta(base_path: Path, candidate_path: Path) -> dict[str, Any]:
    base = load_file(str(base_path), device="cpu")
    candidate = load_file(str(candidate_path), device="cpu")
    if set(base) != set(candidate):
        return {"compatible": False}
    delta_sq = 0.0
    base_sq = 0.0
    for key in base:
        x = base[key].float()
        d = candidate[key].float() - x
        delta_sq += float(torch.sum(d * d))
        base_sq += float(torch.sum(x * x))
    return {"compatible": True, "relative_l2": math.sqrt(delta_sq / base_sq)}


def load_model(path: Path, device: torch.device) -> Any:
    return AutoModelForCausalLM.from_pretrained(path, local_files_only=True, torch_dtype=torch.float32).to(device)


def select_run(run_dir: Path, base_dir: Path, tokenizer: Any, validation: list[dict[str, Any]], device: torch.device, policy: dict[str, Any]) -> dict[str, Any]:
    checkpoints = sorted([path for path in run_dir.glob("checkpoint-*") if path.is_dir()], key=checkpoint_number)
    candidates: list[dict[str, Any]] = []
    activations_by_path: dict[str, dict[str, list[np.ndarray]]] = {}
    for checkpoint in checkpoints:
        state_path = checkpoint / "trainer_state.json"
        weights_path = checkpoint / "model.safetensors"
        if not state_path.is_file() or not weights_path.is_file():
            candidates.append({"path": str(checkpoint), "eligible": False, "failed": ["completeness"]})
            continue
        health = numeric_health(state_path, policy["checkpoint_gates"]["maximum_gradient_norm"])
        model = load_model(checkpoint, device)
        metrics, activations = evaluate(model, tokenizer, validation, device, 1024)
        del model
        if device.type == "cuda":
            torch.cuda.empty_cache()
        delta = weight_delta(base_dir / "model.safetensors", weights_path)
        failed: list[str] = []
        if not health["all_finite"]:
            failed.append("non_finite")
        if not health["gradient_within_limit"]:
            failed.append("gradient_norm")
        if metrics["tokenizer"]["unknown_tokens"] != 0 or metrics["tokenizer"]["roundtrip_failures"] != 0:
            failed.append("tokenizer")
        if not delta.get("compatible") or delta.get("relative_l2", float("inf")) > policy["checkpoint_gates"]["maximum_relative_weight_delta"]:
            failed.append("weight_delta")
        candidate = {
            "path": str(checkpoint),
            "step": checkpoint_number(checkpoint),
            "health": health,
            "metrics": metrics,
            "separability_by_layer": layer_separability(activations),
            "weight_delta": delta,
            "eligible": not failed,
            "failed": failed,
        }
        candidates.append(candidate)
        activations_by_path[str(checkpoint)] = activations
    eligible = [candidate for candidate in candidates if candidate["eligible"]]
    selected = min(eligible, key=lambda candidate: candidate["metrics"]["all"]["loss"]) if eligible else None
    return {
        "run_dir": str(run_dir),
        "candidates": candidates,
        "selected": selected,
        "selected_activations": activations_by_path.get(selected["path"]) if selected else None,
    }


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--matrix", required=True)
    parser.add_argument("--run-map", required=True, help="JSON object mapping run_id to completed Studio output directory")
    parser.add_argument("--base-model", required=True)
    parser.add_argument("--policy", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--device", choices=("auto", "cpu", "cuda"), default="auto")
    args = parser.parse_args()

    matrix = load_json(Path(args.matrix))
    run_map = load_json(Path(args.run_map))
    policy = load_json(Path(args.policy))
    base_dir = Path(args.base_model)
    validation_path = Path(args.matrix).parent / "datasets" / matrix["runs"][0]["validation"]
    validation = load_jsonl(validation_path)
    device = torch.device("cuda" if args.device == "cuda" or (args.device == "auto" and torch.cuda.is_available()) else "cpu")
    tokenizer = AutoTokenizer.from_pretrained(base_dir, local_files_only=True, use_fast=True)

    run_reports: dict[str, Any] = {}
    for run in matrix["runs"]:
        run_id = run["run_id"]
        if run_id not in run_map:
            raise SystemExit(f"Missing run-map entry for {run_id}")
        run_reports[run_id] = select_run(Path(run_map[run_id]), base_dir, tokenizer, validation, device, policy)

    comparisons: dict[str, Any] = {}
    matched_passes: list[bool] = []
    for seed in (42, 31415):
        baseline = run_reports[f"exp001-baseline-seed-{seed}"]["selected"]
        mutation = run_reports[f"exp001-relation_balanced-seed-{seed}"]["selected"]
        if not baseline or not mutation:
            comparisons[str(seed)] = {"pass": False, "reason": "missing eligible selected checkpoint"}
            matched_passes.append(False)
            continue
        target_delta = mutation["metrics"]["target_relation"]["loss"] - baseline["metrics"]["target_relation"]["loss"]
        balance_delta = mutation["metrics"]["balancing_relation"]["loss"] - baseline["metrics"]["balancing_relation"]["loss"]
        overall_delta = mutation["metrics"]["all"]["loss"] - baseline["metrics"]["all"]["loss"]
        negative_delta = mutation["metrics"]["negative_context"]["loss"] - baseline["metrics"]["negative_context"]["loss"]
        sep_delta = float(np.mean(mutation["separability_by_layer"]) - np.mean(baseline["separability_by_layer"]))
        passed = target_delta < 0 and balance_delta <= 0.02 and overall_delta <= 0.02 and negative_delta <= 0.02 and sep_delta > 0
        comparisons[str(seed)] = {
            "target_relation_loss_delta": target_delta,
            "balancing_relation_loss_delta": balance_delta,
            "overall_validation_loss_delta": overall_delta,
            "negative_context_loss_delta": negative_delta,
            "mean_layer_separability_delta": sep_delta,
            "pass": passed,
        }
        matched_passes.append(passed)

    cross_seed: dict[str, Any] = {}
    for arm in ("baseline", "relation_balanced"):
        first = run_reports[f"exp001-{arm}-seed-42"]["selected_activations"]
        second = run_reports[f"exp001-{arm}-seed-31415"]["selected_activations"]
        if first is not None and second is not None:
            values = cka_layers(first, second)
            cross_seed[arm] = {"linear_cka_by_layer": values, "mean_linear_cka": float(np.mean(values))}

    pending = list(policy["blocking_manual_or_generation_gates"].keys())
    automatic_pass = all(matched_passes) and len(matched_passes) == 2
    if cross_seed.get("relation_balanced", {}).get("mean_linear_cka", 0.0) < policy["matched_experiment_gates"]["minimum_cross_seed_linear_cka"]:
        automatic_pass = False
    report = {
        "schema": "https://schemas.deep-tree-echo.org/dte.exp001-matrix-evaluation/v1",
        "experiment_id": matrix["experiment_id"],
        "device": str(device),
        "runs": run_reports,
        "matched_comparisons": comparisons,
        "cross_seed_representation_similarity": cross_seed,
        "automatic_gates_pass": automatic_pass,
        "pending_blocking_evidence": pending,
        "promotion_allowed": automatic_pass and not pending,
        "promotion_decision": "BLOCKED_PENDING_FULL_EVIDENCE",
    }
    output = Path(args.output)
    output.parent.mkdir(parents=True, exist_ok=True)
    serializable = json.loads(json.dumps(report, default=lambda value: None))
    for run in serializable["runs"].values():
        run.pop("selected_activations", None)
    output.write_text(json.dumps(serializable, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"automatic_gates_pass": automatic_pass, "pending": pending, "promotion_allowed": False, "report": str(output)}, indent=2))
    return 0 if automatic_pass else 2


if __name__ == "__main__":
    raise SystemExit(main())
