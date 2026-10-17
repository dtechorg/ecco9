from __future__ import annotations

import hashlib
import json
import sys
from datetime import datetime, timezone
from pathlib import Path


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def main() -> int:
    if len(sys.argv) != 3:
        print("usage: prepare_echoself_cpt_dataset.py INPUT.jsonl OUTPUT.jsonl", file=sys.stderr)
        return 2

    source = Path(sys.argv[1]).resolve()
    target = Path(sys.argv[2]).resolve()
    if not source.is_file():
        raise FileNotFoundError(source)

    target.parent.mkdir(parents=True, exist_ok=True)
    count = 0
    empty = 0
    malformed = 0
    missing_boundaries = 0

    with source.open("r", encoding="utf-8-sig") as input_handle, target.open(
        "w", encoding="utf-8", newline="\n"
    ) as output_handle:
        for line_number, raw_line in enumerate(input_handle, start=1):
            if not raw_line.strip():
                empty += 1
                continue
            try:
                record = json.loads(raw_line)
            except json.JSONDecodeError as exc:
                malformed += 1
                raise ValueError(f"Malformed JSON at line {line_number}: {exc}") from exc

            text = record.get("serialization")
            if not isinstance(text, str) or not text.strip():
                raise ValueError(f"Missing non-empty serialization at line {line_number}")
            if "<|echo_begin|>" not in text or "<|echo_end|>" not in text:
                missing_boundaries += 1
                raise ValueError(f"Missing EchoSelf boundaries at line {line_number}")

            output_handle.write(json.dumps({"text": text}, ensure_ascii=False))
            output_handle.write("\n")
            count += 1

    if count == 0:
        raise ValueError("No training examples were written")

    manifest = {
        "schema": "echoself.cpt-dataset.v1",
        "created_at": datetime.now(timezone.utc).isoformat(),
        "source": str(source),
        "target": str(target),
        "source_sha256": sha256_file(source),
        "target_sha256": sha256_file(target),
        "examples": count,
        "empty_lines_skipped": empty,
        "malformed_records": malformed,
        "missing_boundaries": missing_boundaries,
        "text_field": "serialization",
        "output_columns": ["text"],
    }
    manifest_path = target.with_suffix(target.suffix + ".manifest.json")
    with manifest_path.open("w", encoding="utf-8", newline="\n") as handle:
        json.dump(manifest, handle, indent=2)
        handle.write("\n")

    print(json.dumps(manifest, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
