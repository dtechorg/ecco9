from __future__ import annotations

import json
import urllib.request
from pathlib import Path
from typing import Any

ROOT = Path("/home/ubuntu/dtechorg_workspace/exp001")
MANIFEST = Path("/home/ubuntu/classify_exp001_episode_chunks.json")
SOURCE_DIR = ROOT / "annotation_chunks"
OUTPUT_DIR = ROOT / "classifications"
ASSEMBLED = ROOT / "episode_classifications.jsonl"
REPORT = ROOT / "reports" / "classification_audit.json"

FAMILIES = {
    "anchor", "variation", "intensity", "balance", "negative_context",
    "conflict", "error_contrast", "mode_transition", "comparator_neutral", "exclude",
}
USES = {"mutation_train", "comparator_train", "validation_probe", "test_probe", "exclude"}
REQUIRED = {
    "episode_id", "source_digest", "split", "target_support", "balance_support",
    "epistemic_overreach", "primary_family", "target_context", "positive_evidence",
    "counterevidence", "recommended_use", "confidence", "rationale",
}


def parse_objects(text: str) -> list[dict[str, Any]]:
    stripped = text.strip()
    if not stripped:
        return []
    if stripped.startswith("["):
        value = json.loads(stripped)
        if not isinstance(value, list):
            raise ValueError("JSON envelope is not a list")
        return value
    normalized = stripped.replace("}\\n{", "}\n{")
    if normalized.endswith("}\\n"):
        normalized = normalized[:-2]
    decoder = json.JSONDecoder()
    rows: list[dict[str, Any]] = []
    cursor = 0
    while cursor < len(normalized):
        while cursor < len(normalized) and normalized[cursor].isspace():
            cursor += 1
        if cursor >= len(normalized):
            break
        value, cursor = decoder.raw_decode(normalized, cursor)
        if not isinstance(value, dict):
            raise ValueError("Classification stream contains a non-object value")
        rows.append(value)
    return rows


def source_rows(path: Path) -> list[dict[str, Any]]:
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines() if line.strip()]


def validate_row(row: dict[str, Any], source: dict[str, Any]) -> list[str]:
    errors: list[str] = []
    if set(row) != REQUIRED:
        errors.append(f"fields={sorted(row)}")
    expected_id = source.get("id")
    expected_digest = source.get("source", {}).get("artifact")
    expected_split = source.get("split")
    if row.get("episode_id") != expected_id:
        errors.append(f"episode_id expected={expected_id!r} actual={row.get('episode_id')!r}")
    if row.get("source_digest") != expected_digest:
        errors.append("source_digest mismatch")
    if row.get("split") != expected_split:
        errors.append(f"split expected={expected_split!r} actual={row.get('split')!r}")
    if row.get("primary_family") not in FAMILIES:
        errors.append(f"invalid family={row.get('primary_family')!r}")
    if row.get("recommended_use") not in USES:
        errors.append(f"invalid use={row.get('recommended_use')!r}")
    for key in ("target_support", "balance_support", "epistemic_overreach", "confidence"):
        value = row.get(key)
        if not isinstance(value, (int, float)) or isinstance(value, bool) or not 0 <= float(value) <= 1:
            errors.append(f"invalid {key}={value!r}")
    for key in ("target_context", "positive_evidence", "counterevidence", "rationale"):
        if not isinstance(row.get(key), str) or not row[key].strip():
            errors.append(f"invalid {key}")
    if expected_split == "train" and row.get("recommended_use") not in {
        "mutation_train", "comparator_train", "exclude"
    }:
        errors.append("train lineage use violation")
    if expected_split == "validation" and row.get("recommended_use") != "validation_probe":
        errors.append("validation lineage use violation")
    if expected_split == "test" and row.get("recommended_use") != "test_probe":
        errors.append("test lineage use violation")
    return errors


def main() -> int:
    manifest = json.loads(MANIFEST.read_text(encoding="utf-8"))
    OUTPUT_DIR.mkdir(parents=True, exist_ok=True)
    REPORT.parent.mkdir(parents=True, exist_ok=True)
    assembled: list[dict[str, Any]] = []
    failures: list[dict[str, Any]] = []
    chunk_reports: list[dict[str, Any]] = []

    for result in manifest["results"]:
        input_path = Path(result["input"])
        output = result["output"]
        base = input_path.stem
        local_path = OUTPUT_DIR / f"{base}.jsonl"
        url = output["annotations_file"]
        if not local_path.is_file() or local_path.stat().st_size == 0:
            urllib.request.urlretrieve(url, local_path)
        text = local_path.read_text(encoding="utf-8")
        rows = parse_objects(text)
        sources = source_rows(input_path)
        normalized_path = OUTPUT_DIR / f"{base}.normalized.jsonl"
        normalized_path.write_text(
            "".join(json.dumps(row, ensure_ascii=False, sort_keys=True) + "\n" for row in rows),
            encoding="utf-8",
        )
        if len(rows) != len(sources):
            failures.append({
                "chunk": base,
                "error": "row_count_mismatch",
                "expected": len(sources),
                "actual": len(rows),
            })
        for index, (row, source) in enumerate(zip(rows, sources)):
            errors = validate_row(row, source)
            if errors:
                failures.append({"chunk": base, "index": index, "episode": source.get("id"), "errors": errors})
            assembled.append(row)
        chunk_reports.append({
            "chunk": base,
            "input_rows": len(sources),
            "output_rows": len(rows),
            "reported_valid": output.get("all_rows_valid"),
        })

    ids = [row.get("episode_id") for row in assembled]
    if len(ids) != len(set(ids)):
        failures.append({"error": "duplicate_episode_ids"})
    if len(assembled) != 278:
        failures.append({"error": "assembled_row_count", "actual": len(assembled), "expected": 278})

    ASSEMBLED.write_text(
        "".join(json.dumps(row, ensure_ascii=False, sort_keys=True) + "\n" for row in assembled),
        encoding="utf-8",
    )
    family_counts: dict[str, int] = {}
    split_counts: dict[str, int] = {}
    use_counts: dict[str, int] = {}
    for row in assembled:
        family_counts[row["primary_family"]] = family_counts.get(row["primary_family"], 0) + 1
        split_counts[row["split"]] = split_counts.get(row["split"], 0) + 1
        use_counts[row["recommended_use"]] = use_counts.get(row["recommended_use"], 0) + 1
    report = {
        "schema": "https://schemas.deep-tree-echo.org/dte.exp001-classification-audit/v1",
        "rows": len(assembled),
        "unique_episode_ids": len(set(ids)),
        "split_counts": split_counts,
        "family_counts": dict(sorted(family_counts.items())),
        "recommended_use_counts": dict(sorted(use_counts.items())),
        "chunks": chunk_reports,
        "failure_count": len(failures),
        "failures": failures,
        "valid": not failures,
    }
    REPORT.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(report, indent=2))
    return 0 if not failures else 1


if __name__ == "__main__":
    raise SystemExit(main())
