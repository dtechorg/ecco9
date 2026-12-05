#!/usr/bin/env python3
"""WP-G0 CI boundary gate for Ecco9 VS-01 governed runtime-tools.

Verifies:
1. ADR-001-governed-runtime-tools.md exists and matches its pinned SHA-256 digest
   in org/ecco9-platform/manifests/vs01-release-manifest.v1.json.
2. vs01-release-manifest.v1.json obeys closed WP-G0 invariants:
   - effect_ceiling == "read_only" and authority == "none"
   - pinned MCP profile revision == "2025-06-18"
   - immutable 40-hex commit SHAs and sha256:<64-hex> digests
   - zero mutable tags (:latest, :main, :dev, :edge, latest)
3. No Go source file inside governed VS-01 paths (org/ecco9-runtime-tools and
   manifest-declared governed modules) imports forbidden legacy root authority
   modules/packages (github.com/EchoCog/echollama or root github.com/dtechorg/ecco9).
"""

from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import re
import tempfile
from typing import Any

ROOT = Path(__file__).resolve().parents[3]
MANIFEST_REL = "org/ecco9-platform/manifests/vs01-release-manifest.v1.json"
ADR_REL = "org/ecco9-platform/docs/adr/ADR-001-governed-runtime-tools.md"
SELF_REL = "org/ecco9-platform/ci/check_vs01_g0_boundary.py"

SHA256_RE = re.compile(r"^sha256:[0-9a-f]{64}$")
GIT_SHA_RE = re.compile(r"^[0-9a-f]{40}$")
MUTABLE_TAG_RE = re.compile(r"(?:^|:)(?:latest|main|master|dev|edge)$", re.IGNORECASE)
IMPORT_LINE_RE = re.compile(r'"([^"]+)"')


def sha256_file(path: Path) -> str:
    return "sha256:" + hashlib.sha256(path.read_bytes()).hexdigest()


def extract_go_imports(source: str) -> list[str]:
    imports: list[str] = []
    in_block = False
    for raw_line in source.splitlines():
        line = raw_line.split("//", 1)[0].strip()
        if not line:
            continue
        if line.startswith("import ("):
            in_block = True
            continue
        if in_block:
            if line.startswith(")"):
                in_block = False
                continue
            for match in IMPORT_LINE_RE.findall(line):
                imports.append(match)
        elif line.startswith("import "):
            for match in IMPORT_LINE_RE.findall(line):
                imports.append(match)
    return imports


def find_forbidden_imports(
    scan_roots: list[Path],
    forbidden_prefixes: list[str],
) -> list[str]:
    violations: list[str] = []
    for base in scan_roots:
        if not base.exists():
            continue
        for go_file in sorted(base.rglob("*.go")):
            text = go_file.read_text(encoding="utf-8")
            for imp in extract_go_imports(text):
                for prefix in forbidden_prefixes:
                    if imp == prefix or imp.startswith(prefix + "/"):
                        violations.append(f"{go_file}: forbidden legacy authority import '{imp}'")
    return violations


def scan_mutable_tags(value: Any, path: str = "$") -> list[str]:
    issues: list[str] = []
    if isinstance(value, dict):
        for k, v in value.items():
            child_path = f"{path}.{k}"
            if k in {"image", "tag", "ref", "fixture_image", "fixture_ref"} and isinstance(v, str):
                if MUTABLE_TAG_RE.search(v) or "@sha256:" not in v and ":" in v and MUTABLE_TAG_RE.search(v.rsplit(":", 1)[-1]):
                    issues.append(f"{child_path}: mutable tag reference '{v}' is forbidden")
            issues.extend(scan_mutable_tags(v, child_path))
    elif isinstance(value, list):
        for idx, item in enumerate(value):
            issues.extend(scan_mutable_tags(item, f"{path}[{idx}]"))
    return issues


def validate_manifest_and_boundary(repo_root: Path, manifest: dict[str, Any]) -> list[str]:
    errors: list[str] = []

    required_keys = {
        "schema",
        "work_package",
        "status",
        "authority",
        "effect_ceiling",
        "source_baseline",
        "canonical_plane",
        "mcp_profile",
        "fixed_descriptor",
        "org_modules",
        "pinned_artifacts",
        "work_package_order",
    }
    missing = required_keys - set(manifest.keys())
    if missing:
        errors.append(f"manifest missing required keys: {sorted(missing)}")
        return errors

    if manifest["schema"] != "https://schemas.deep-tree-echo.org/ecco9.vs01-release-manifest/v1":
        errors.append(f"unexpected schema: {manifest['schema']}")
    if manifest["work_package"] != "WP-G0":
        errors.append(f"unexpected work_package: {manifest['work_package']}")
    if manifest["authority"] != "none":
        errors.append(f"authority must remain 'none', got {manifest['authority']!r}")
    if manifest["effect_ceiling"] != "read_only":
        errors.append(f"effect_ceiling must remain 'read_only', got {manifest['effect_ceiling']!r}")

    # Baseline SHAs
    baseline = manifest["source_baseline"]
    for field in ("ecco9_base_sha", "dtechorg_app_governance_sha"):
        sha = baseline.get(field)
        if not isinstance(sha, str) or not GIT_SHA_RE.fullmatch(sha):
            errors.append(f"source_baseline.{field} must be a 40-char lowercase git SHA")

    # MCP profile pinned
    mcp = manifest["mcp_profile"]
    if mcp.get("pinned_revision") != "2025-06-18":
        errors.append(f"mcp_profile.pinned_revision must be '2025-06-18', got {mcp.get('pinned_revision')!r}")
    if mcp.get("mode") != "legacy_initialize_stdio":
        errors.append(f"mcp_profile.mode must be 'legacy_initialize_stdio', got {mcp.get('mode')!r}")

    # Fixed descriptor checks
    desc = manifest["fixed_descriptor"]
    if desc.get("id") != "fixture.echo.lookup@v1":
        errors.append("fixed_descriptor.id must be 'fixture.echo.lookup@v1'")
    if desc.get("effect_class") != "read_only":
        errors.append("fixed_descriptor.effect_class must be 'read_only'")
    if desc.get("caller_selected_executable") is not False or desc.get("model_selected_tool") is not False:
        errors.append("fixed_descriptor must forbid caller_selected_executable and model_selected_tool")
    fixture_digest = desc.get("fixture_digest")
    if fixture_digest is not None and (not isinstance(fixture_digest, str) or not SHA256_RE.fullmatch(fixture_digest)):
        errors.append("fixed_descriptor.fixture_digest must be null (pre-WP-G5) or sha256:<64-hex>")

    # Mutable tags
    errors.extend(scan_mutable_tags(manifest))

    # Pinned artifact digest checks
    pinned = manifest["pinned_artifacts"]
    if not isinstance(pinned, dict) or ADR_REL not in pinned:
        errors.append(f"pinned_artifacts must include '{ADR_REL}'")
    else:
        for rel_path, expected_digest in pinned.items():
            if not isinstance(expected_digest, str) or not SHA256_RE.fullmatch(expected_digest):
                errors.append(f"pinned_artifacts[{rel_path}] invalid sha256 format")
                continue
            target = repo_root / rel_path
            if not target.is_file():
                errors.append(f"pinned artifact missing on disk: {rel_path}")
                continue
            actual = sha256_file(target)
            if actual != expected_digest:
                errors.append(f"digest mismatch for {rel_path}: expected {expected_digest}, got {actual}")

    # Forbidden legacy authority imports across governed paths
    canonical = manifest["canonical_plane"]
    forbidden = list(canonical.get("forbidden_legacy_authority_modules", []))
    governed_dirs = [repo_root / p for p in canonical.get("governed_scan_paths", [])]
    errors.extend(find_forbidden_imports(governed_dirs, forbidden))

    return errors


def run_self_tests(manifest: dict[str, Any]) -> None:
    forbidden = list(manifest["canonical_plane"]["forbidden_legacy_authority_modules"])
    with tempfile.TemporaryDirectory() as tmp:
        tmp_path = Path(tmp)
        bad_dir = tmp_path / "org" / "ecco9-runtime-tools"
        bad_dir.mkdir(parents=True)
        (bad_dir / "bad.go").write_text(
            'package runtimetools\n\nimport (\n\t"fmt"\n\t"github.com/EchoCog/echollama/server"\n)\n',
            encoding="utf-8",
        )
        violations = find_forbidden_imports([bad_dir], forbidden)
        if not violations:
            raise AssertionError("self-test failed: forbidden legacy authority import was not rejected")

        clean_dir = tmp_path / "org" / "ecco9-clean"
        clean_dir.mkdir(parents=True)
        (clean_dir / "good.go").write_text(
            'package clean\n\nimport (\n\t"context"\n\t"github.com/dtechorg/ecco9-sdk-go/contracts"\n)\n',
            encoding="utf-8",
        )
        clean_violations = find_forbidden_imports([clean_dir], forbidden)
        if clean_violations:
            raise AssertionError(f"self-test failed: clean org/ import rejected: {clean_violations}")

        mutable_issues = scan_mutable_tags({"fixture_image": "ghcr.io/dtechorg/fixture:latest"})
        if not mutable_issues:
            raise AssertionError("self-test failed: mutable :latest tag was not rejected")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Validate Ecco9 WP-G0 canonical boundary and manifest.")
    parser.add_argument("--manifest", default=str(ROOT / MANIFEST_REL), help="Path to vs01-release-manifest.v1.json")
    parser.add_argument("--self-test", action="store_true", help="Also run negative self-tests for guard rules")
    args = parser.parse_args(argv)

    manifest_path = Path(args.manifest)
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    errors = validate_manifest_and_boundary(ROOT, manifest)

    if args.self_test:
        run_self_tests(manifest)

    result = {
        "work_package": manifest.get("work_package"),
        "status": manifest.get("status"),
        "effect_ceiling": manifest.get("effect_ceiling"),
        "authority": manifest.get("authority"),
        "manifest_digest": sha256_file(manifest_path),
        "self_test_passed": bool(args.self_test),
        "passed": not errors,
        "errors": errors,
    }
    print(json.dumps(result, indent=2))
    return 0 if not errors else 1


if __name__ == "__main__":
    raise SystemExit(main())
