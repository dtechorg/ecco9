from __future__ import annotations

import json
from pathlib import Path
from typing import Any

ROOT = Path("/home/ubuntu/dtechorg_workspace/exp001")
SOURCE_DIR = ROOT / "annotation_chunks"
RAW_DIR = ROOT / "classifications"
REPAIRED_DIR = ROOT / "classifications_repaired"
ASSEMBLED = ROOT / "episode_classifications.repaired.jsonl"
LOG_PATH = ROOT / "reports" / "classification_repair_log.json"

FAMILIES = {
    "anchor", "variation", "intensity", "balance", "negative_context",
    "conflict", "error_contrast", "mode_transition", "comparator_neutral", "exclude",
}
USES = {"mutation_train", "comparator_train", "validation_probe", "test_probe", "exclude"}
PLACEHOLDER_IDS = {"", "unknown"}


def load_jsonl(path: Path) -> list[dict[str, Any]]:
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines() if line.strip()]


def use_for(split: str, family: str, current: str) -> str:
    if split == "validation":
        return "validation_probe"
    if split == "test":
        return "test_probe"
    if family == "exclude":
        return "exclude"
    if current in {"mutation_train", "comparator_train"}:
        return current
    if family in {"balance", "comparator_neutral"}:
        return "comparator_train"
    return "mutation_train"


def main() -> int:
    REPAIRED_DIR.mkdir(parents=True, exist_ok=True)
    LOG_PATH.parent.mkdir(parents=True, exist_ok=True)
    all_rows: list[dict[str, Any]] = []
    changes: list[dict[str, Any]] = []
    failures: list[dict[str, Any]] = []

    for source_path in sorted(SOURCE_DIR.glob("chunk_*.txt")):
        base = source_path.stem
        normalized_path = RAW_DIR / f"{base}.normalized.jsonl"
        sources = load_jsonl(source_path)
        rows = load_jsonl(normalized_path)
        if len(rows) != len(sources):
            failures.append({"chunk": base, "reason": "row_count_mismatch"})
            continue

        source_by_id = {row["id"]: row for row in sources}
        assignments: dict[int, dict[str, Any]] = {}
        used_source_ids: set[str] = set()

        for index, row in enumerate(rows):
            candidate = row.get("episode_id")
            if candidate in source_by_id and candidate not in used_source_ids:
                assignments[index] = source_by_id[candidate]
                used_source_ids.add(candidate)

        remaining_sources = [row for row in sources if row["id"] not in used_source_ids]
        remaining_indices = [index for index in range(len(rows)) if index not in assignments]
        if len(remaining_sources) != len(remaining_indices):
            failures.append({"chunk": base, "reason": "unresolved_assignment_cardinality"})
            continue
        for index, source in zip(remaining_indices, remaining_sources):
            assignments[index] = source

        repaired_rows: list[dict[str, Any]] = []
        for index, row in enumerate(rows):
            source = assignments[index]
            repaired = dict(row)
            expected = {
                "episode_id": source["id"],
                "source_digest": source["source"]["artifact"],
                "split": source["split"],
            }
            for key, value in expected.items():
                if repaired.get(key) != value:
                    changes.append({
                        "chunk": base,
                        "row": index,
                        "episode": source["id"],
                        "field": key,
                        "before": repaired.get(key),
                        "after": value,
                        "reason": "restored_from_canonical_source",
                    })
                    repaired[key] = value

            family = repaired.get("primary_family")
            if family not in FAMILIES:
                failures.append({"chunk": base, "row": index, "reason": "invalid_family", "value": family})
                continue
            corrected_use = use_for(source["split"], family, repaired.get("recommended_use", ""))
            if repaired.get("recommended_use") != corrected_use:
                changes.append({
                    "chunk": base,
                    "row": index,
                    "episode": source["id"],
                    "field": "recommended_use",
                    "before": repaired.get("recommended_use"),
                    "after": corrected_use,
                    "reason": "enforced_split_lineage",
                })
                repaired["recommended_use"] = corrected_use

            for field in ("positive_evidence", "counterevidence"):
                if not isinstance(repaired.get(field), str) or not repaired[field].strip():
                    changes.append({
                        "chunk": base,
                        "row": index,
                        "episode": source["id"],
                        "field": field,
                        "before": repaired.get(field),
                        "after": "none observed",
                        "reason": "normalized_allowed_empty_evidence",
                    })
                    repaired[field] = "none observed"
            repaired_rows.append(repaired)

        output_path = REPAIRED_DIR / f"{base}.jsonl"
        output_path.write_text(
            "".join(json.dumps(row, ensure_ascii=False, sort_keys=True) + "\n" for row in repaired_rows),
            encoding="utf-8",
        )
        all_rows.extend(repaired_rows)

    ids = [row["episode_id"] for row in all_rows]
    if len(all_rows) != 278:
        failures.append({"reason": "assembled_count", "actual": len(all_rows), "expected": 278})
    if len(ids) != len(set(ids)):
        failures.append({"reason": "duplicate_ids", "duplicates": len(ids) - len(set(ids))})

    ASSEMBLED.write_text(
        "".join(json.dumps(row, ensure_ascii=False, sort_keys=True) + "\n" for row in all_rows),
        encoding="utf-8",
    )
    log = {
        "schema": "https://schemas.deep-tree-echo.org/dte.exp001-classification-repair/v1",
        "rows": len(all_rows),
        "unique_episode_ids": len(set(ids)),
        "changes": len(changes),
        "change_log": changes,
        "failures": failures,
        "valid": not failures,
        "policy": "Only classifier metadata/lineage and allowed empty-evidence placeholders were repaired; scores, families, contexts, rationale, and source dialogue were not rewritten.",
    }
    LOG_PATH.write_text(json.dumps(log, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({key: log[key] for key in ("rows", "unique_episode_ids", "changes", "failures", "valid")}, indent=2))
    return 0 if not failures else 1


if __name__ == "__main__":
    raise SystemExit(main())
