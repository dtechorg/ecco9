#!/usr/bin/env python3
"""Static CI gate for Ecco9 WP-G1 (Postgres RLS migrations) and WP-G2 (ecco9.tools.v1 Protobufs).

Verifies:
1. WP-G1 SQL invariants:
   - Every CREATE TABLE ecco9_tools.<name> has BOTH ENABLE ROW LEVEL SECURITY and
     FORCE ROW LEVEL SECURITY in 0002_ecco9_tools_rls_and_guards.sql.
   - Zero permissive USING (true) or WITH CHECK (true) policies exist.
   - REVOKE ALL FROM PUBLIC is enforced.
   - Every PL/pgSQL function explicitly pins SET search_path = pg_catalog, ecco9_tools.
   - No forbidden raw-text columns (raw_payload, prompt_text, focus_text, stderr_text) exist.
2. WP-G2 Protobuf invariants:
   - All files under org/ecco9-proto/proto/ecco9/tools/v1/*.proto declare proto3,
     package ecco9.tools.v1, and go_package github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1;toolsv1.
   - Zero forbidden fields (raw_data, identity_id, executable, command, shell, url, prompt, stderr,
     tool_name) or forbidden RPCs (Invoke, InvokeTool, Execute, RestoreSession) exist.
   - Every enum defines an *_UNSPECIFIED = 0 sentinel.
3. --self-test proves synthetic USING (true) SQL and forbidden Protobuf RPC/field violations fail closed.
"""

from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[3]
MIG_DIR = ROOT / "org/ecco9-platform/db/migrations/vs01"
PROTO_DIR = ROOT / "org/ecco9-proto/proto/ecco9/tools/v1"

TABLE_RE = re.compile(r"CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?ecco9_tools\.([a-z_][a-z0-9_]*)", re.IGNORECASE)
PERMISSIVE_POLICY_RE = re.compile(r"\b(?:USING|WITH\s+CHECK)\s*\(\s*true\s*\)", re.IGNORECASE)
FORBIDDEN_SQL_COLS = ("raw_payload", "prompt_text", "focus_text", "stderr_text", "plaintext_body")

FORBIDDEN_PROTO_FIELDS = {
    "raw_data",
    "identity_id",
    "executable",
    "command",
    "shell",
    "url",
    "prompt",
    "stderr",
    "tool_name",
    "tool_id",
}
FORBIDDEN_PROTO_RPCS = {"Invoke", "InvokeTool", "Execute", "ExecuteTool", "RestoreSession"}
ENUM_BLOCK_RE = re.compile(r"enum\s+([A-Za-z0-9_]+)\s*\{([^}]*)\}", re.MULTILINE)
FIELD_NAME_RE = re.compile(r"(?:^|[\s{;])(?:repeated\s+|optional\s+)?(?:map<[^>]+>|[A-Za-z0-9_.]+)\s+([a-z][a-z0-9_]*)\s*=\s*\d+")
RPC_NAME_RE = re.compile(r"\brpc\s+([A-Za-z0-9_]+)\s*\(")


def strip_sql_comments(sql: str) -> str:
    return "\n".join(line.split("--", 1)[0] for line in sql.splitlines())


def validate_sql_migrations(schema_sql: str, rls_sql: str) -> list[str]:
    errors: list[str] = []
    schema_clean = strip_sql_comments(schema_sql)
    rls_clean = strip_sql_comments(rls_sql)
    combined = schema_clean + "\n" + rls_clean

    tables = sorted(set(TABLE_RE.findall(schema_clean)))
    if not tables:
        errors.append("no tables found in 0001_ecco9_tools_schema.sql")
        return errors

    if PERMISSIVE_POLICY_RE.search(combined):
        errors.append("forbidden permissive RLS policy USING (true) or WITH CHECK (true) detected")

    if not re.search(r"REVOKE\s+ALL\s+ON\s+SCHEMA\s+ecco9_tools\s+FROM\s+PUBLIC", rls_clean, re.IGNORECASE):
        errors.append("missing REVOKE ALL ON SCHEMA ecco9_tools FROM PUBLIC")

    for tbl in tables:
        if not re.search(rf"ALTER\s+TABLE\s+ecco9_tools\.{tbl}\s+ENABLE\s+ROW\s+LEVEL\s+SECURITY", rls_clean, re.IGNORECASE):
            errors.append(f"table ecco9_tools.{tbl} missing ENABLE ROW LEVEL SECURITY")
        if not re.search(rf"ALTER\s+TABLE\s+ecco9_tools\.{tbl}\s+FORCE\s+ROW\s+LEVEL\s+SECURITY", rls_clean, re.IGNORECASE):
            errors.append(f"table ecco9_tools.{tbl} missing FORCE ROW LEVEL SECURITY")
        if not re.search(rf"CREATE\s+POLICY\s+\S+\s+ON\s+ecco9_tools\.{tbl}\b", rls_clean, re.IGNORECASE):
            errors.append(f"table ecco9_tools.{tbl} has no RLS policy defined")

    # Verify every function in rls_sql pins search_path
    func_blocks = re.split(r"CREATE\s+(?:OR\s+REPLACE\s+)?FUNCTION\s+", rls_clean, flags=re.IGNORECASE)[1:]
    for idx, block in enumerate(func_blocks, start=1):
        header = block.split("AS $$", 1)[0]
        if "SET search_path = pg_catalog, ecco9_tools" not in header:
            errors.append(f"function #{idx} in RLS migration missing fixed SET search_path = pg_catalog, ecco9_tools")

    for col in FORBIDDEN_SQL_COLS:
        if re.search(rf"\b{col}\b", schema_clean, re.IGNORECASE):
            errors.append(f"forbidden raw-text column '{col}' found in schema migration")

    return errors


def validate_proto_file(name: str, content: str) -> list[str]:
    errors: list[str] = []
    if 'syntax = "proto3";' not in content:
        errors.append(f"{name}: missing syntax = \"proto3\";")
    if "package ecco9.tools.v1;" not in content:
        errors.append(f"{name}: missing package ecco9.tools.v1;")
    expected_go_pkg = 'option go_package = "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1;toolsv1";'
    if expected_go_pkg not in content:
        errors.append(f"{name}: missing expected go_package option")

    for match in ENUM_BLOCK_RE.finditer(content):
        enum_name, body = match.group(1), match.group(2)
        if not re.search(r"_UNSPECIFIED\s*=\s*0\s*;", body):
            errors.append(f"{name}: enum {enum_name} missing *_UNSPECIFIED = 0 value")

    for raw_line in content.splitlines():
        line = raw_line.split("//", 1)[0]
        for rpc_name in RPC_NAME_RE.findall(line):
            if rpc_name in FORBIDDEN_PROTO_RPCS:
                errors.append(f"{name}: forbidden RPC '{rpc_name}' violates VS-01 closed session surface")
        for field_name in FIELD_NAME_RE.findall(line):
            if field_name in FORBIDDEN_PROTO_FIELDS:
                errors.append(f"{name}: forbidden field '{field_name}' violates VS-01 redaction/selector boundary")

    return errors


def run_self_tests() -> None:
    bad_rls_errors = validate_sql_migrations(
        "CREATE TABLE ecco9_tools.demo (id uuid, tenant_ref text);",
        "REVOKE ALL ON SCHEMA ecco9_tools FROM PUBLIC;\n"
        "ALTER TABLE ecco9_tools.demo ENABLE ROW LEVEL SECURITY;\n"
        "ALTER TABLE ecco9_tools.demo FORCE ROW LEVEL SECURITY;\n"
        "CREATE POLICY bad ON ecco9_tools.demo USING (true);\n",
    )
    if not any("USING (true)" in e for e in bad_rls_errors):
        raise AssertionError("self-test failed: permissive USING (true) policy was not rejected")

    bad_proto_errors = validate_proto_file(
        "bad.proto",
        'syntax = "proto3";\npackage ecco9.tools.v1;\n'
        'option go_package = "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1;toolsv1";\n'
        'message BadReq { string executable = 1; }\n'
        'service BadService { rpc InvokeTool(BadReq) returns (BadReq); }\n',
    )
    if len(bad_proto_errors) < 2:
        raise AssertionError(f"self-test failed: expected forbidden field + RPC errors, got {bad_proto_errors}")


def sha256_file(path: Path) -> str:
    return "sha256:" + hashlib.sha256(path.read_bytes()).hexdigest()


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Validate Ecco9 WP-G1 SQL RLS and WP-G2 Protobuf contracts.")
    parser.add_argument("--self-test", action="store_true", help="Run negative self-tests for guard rules")
    args = parser.parse_args(argv)

    schema_path = MIG_DIR / "0001_ecco9_tools_schema.sql"
    rls_path = MIG_DIR / "0002_ecco9_tools_rls_and_guards.sql"
    errors = validate_sql_migrations(
        schema_path.read_text(encoding="utf-8"),
        rls_path.read_text(encoding="utf-8"),
    )

    proto_files = sorted(PROTO_DIR.glob("*.proto"))
    if not proto_files:
        errors.append("no .proto files found under org/ecco9-proto/proto/ecco9/tools/v1")
    for pf in proto_files:
        errors.extend(validate_proto_file(pf.name, pf.read_text(encoding="utf-8")))

    if args.self_test:
        run_self_tests()

    digests = {
        schema_path.relative_to(ROOT).as_posix(): sha256_file(schema_path),
        rls_path.relative_to(ROOT).as_posix(): sha256_file(rls_path),
    }
    for pf in proto_files:
        digests[pf.relative_to(ROOT).as_posix()] = sha256_file(pf)

    print(
        json.dumps(
            {
                "work_packages": ["WP-G1", "WP-G2"],
                "self_test_passed": bool(args.self_test),
                "passed": not errors,
                "errors": errors,
                "contract_digests": digests,
            },
            indent=2,
        )
    )
    return 0 if not errors else 1


if __name__ == "__main__":
    raise SystemExit(main())
