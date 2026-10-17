#!/usr/bin/env python3
from __future__ import annotations

import argparse
import getpass
import json
import os
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

from unsloc_demo import ApiResponse, UnslocClient


def print_result(method: str, path: str, response: ApiResponse) -> None:
    state = "OK" if response.ok else "BLOCKED/FAILED"
    print(f"{method:<6} {path:<36} HTTP {response.status:<3} {response.elapsed_ms:>6} ms  {state}")


def result_record(method: str, path: str, response: ApiResponse, *, sensitive: bool = False) -> dict[str, Any]:
    preview = "<sensitive response omitted>" if sensitive else UnslocClient.pretty(response.data if response.data is not None else response.raw or response.error)
    return {
        "method": method,
        "path": path,
        "status": response.status,
        "ok": response.ok,
        "elapsed_ms": response.elapsed_ms,
        "body_preview": preview[:500] + ("..." if len(preview) > 500 else ""),
    }


def main() -> int:
    parser = argparse.ArgumentParser(description="Test and demonstrate a local Unsloth Studio API.")
    parser.add_argument("--base-url", default=os.getenv("UNSLOTH_BASE_URL") or os.getenv("UNSLOC_BASE_URL") or "http://127.0.0.1:8888")
    parser.add_argument("--username", default=os.getenv("UNSLOTH_USERNAME", "unsloth"))
    parser.add_argument("--password", default=None, help="Avoid this on shared shells; prefer --prompt-password.")
    parser.add_argument("--prompt-password", action="store_true")
    parser.add_argument("--api-key", default=os.getenv("UNSLOTH_API_KEY"))
    parser.add_argument("--model")
    parser.add_argument("--prompt", default="Explain in three short points why local model inference can be useful.")
    parser.add_argument("--temperature", type=float, default=0.2)
    parser.add_argument("--max-tokens", type=int, default=256)
    parser.add_argument("--skip-chat", action="store_true")
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()

    password = args.password
    if args.prompt_password:
        password = getpass.getpass(f"Password for {args.username}: ")

    client = UnslocClient(args.base_url)
    if args.api_key:
        client.set_bearer_token(args.api_key)

    report: dict[str, Any] = {
        "started_at": datetime.now(timezone.utc).isoformat(),
        "base_url": client.base_url,
        "checks": [],
        "schema_operation_count": 0,
        "discovered_models": [],
        "chat": None,
    }

    print("Unsloc API Demo (Unsloth Studio)")
    print(f"Target: {client.base_url}")
    print("Secrets are kept in memory and omitted from the report.\n")

    health = client.health()
    print_result("GET", "/api/health", health)
    report["checks"].append(result_record("GET", "/api/health", health))
    if not health.ok:
        print("\nService unavailable. Start it with: unsloth studio -H 127.0.0.1 -p 8888")
        return 2

    auth = client.auth_status()
    print_result("GET", "/api/auth/status", auth)
    report["checks"].append(result_record("GET", "/api/auth/status", auth))

    schema_response, operations = client.openapi_operations()
    print_result("GET", "/openapi.json", schema_response)
    report["checks"].append(result_record("GET", "/openapi.json", schema_response))
    report["schema_operation_count"] = len(operations)
    print(f"OpenAPI operations discovered: {len(operations)}")

    if args.api_key:
        print("Using the supplied sk-unsloth API key.")
    elif password:
        login = client.login(args.username, password)
        print_result("POST", "/api/auth/login", login)
        report["checks"].append(result_record("POST", "/api/auth/login", login, sensitive=True))
        if login.ok and isinstance(login.data, dict) and login.data.get("must_change_password"):
            print("Login succeeded, but protected routes remain blocked until the first Studio password change is completed.")
    else:
        print("No credential supplied. Public discovery will run; protected probes should return 401/403.")

    print("\nRead-only feature probes")
    probes = [
        ("GET", "/api/inference/status", client.inference_status()),
        ("GET", "/v1/models", client.models()),
        ("GET", "/api/train/hardware", client.hardware()),
        ("GET", "/api/datasets/local", client.datasets()),
    ]
    models: list[str] = []
    for method, path, response in probes:
        print_result(method, path, response)
        report["checks"].append(result_record(method, path, response))
        if path == "/v1/models" and response.ok:
            models = client.extract_model_ids(response.data)

    report["discovered_models"] = models
    if models:
        print("Loaded models: " + ", ".join(models))
    else:
        print("No loaded models were reported.")

    model = args.model or (models[0] if models else None)
    if not args.skip_chat:
        if not client.bearer_token:
            print("Chat skipped because no usable bearer credential is available.")
        elif not model:
            print("Chat skipped because no model was discovered or supplied with --model.")
        else:
            print(f"\nChat completion using model: {model}")
            chat = client.chat(model, args.prompt, temperature=args.temperature, max_tokens=args.max_tokens)
            print_result("POST", "/v1/chat/completions", chat)
            report["checks"].append(result_record("POST", "/v1/chat/completions", chat))
            if chat.ok:
                answer = client.extract_chat_content(chat.data)
                report["chat"] = {"model": model, "prompt": args.prompt, "answer": answer}
                print(f"\nAssistant:\n{answer}")

    report["completed_at"] = datetime.now(timezone.utc).isoformat()
    if args.output:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(json.dumps(report, indent=2, ensure_ascii=False), encoding="utf-8")
        print(f"\nSanitized report saved to {args.output}")

    password = None
    args.api_key = None
    print("\nDemo complete.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
