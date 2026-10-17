#!/usr/bin/env python3
"""Deterministic mock of the Unsloth endpoints used by the demo tests.

This server is only a test fixture. The desktop app itself calls the real URL
entered by the user and contains no hard-coded model response.
"""

from __future__ import annotations

import argparse
import json
from http import HTTPStatus
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any


TOKEN = "demo-token"


def openapi_document(port: int) -> dict[str, Any]:
    def get(summary: str, tags: list[str]) -> dict[str, Any]:
        return {"get": {"summary": summary, "tags": tags, "responses": {"200": {"description": "OK"}}}}

    def post(summary: str, tags: list[str]) -> dict[str, Any]:
        return {"post": {"summary": summary, "tags": tags, "responses": {"200": {"description": "OK"}}}}

    return {
        "openapi": "3.1.0",
        "info": {"title": "Mock Unsloth Studio API", "version": "test-1.0"},
        "servers": [{"url": f"http://127.0.0.1:{port}"}],
        "paths": {
            "/api/health": get("Health check", ["system"]),
            "/api/auth/status": get("Authentication status", ["auth"]),
            "/api/auth/login": post("Login", ["auth"]),
            "/api/inference/status": get("Inference status", ["inference"]),
            "/api/models/list": get("Studio model list", ["models"]),
            "/api/train/hardware": get("Hardware summary", ["training"]),
            "/api/datasets/local": get("Local datasets", ["datasets"]),
            "/v1/models": get("OpenAI-compatible model list", ["openai-compat"]),
            "/v1/chat/completions": post("OpenAI-compatible chat completion", ["openai-compat"]),
            "/v1/messages": post("Anthropic-compatible messages", ["anthropic-compat"]),
        },
        "components": {
            "securitySchemes": {
                "HTTPBearer": {"type": "http", "scheme": "bearer"}
            }
        },
    }


class Handler(BaseHTTPRequestHandler):
    server_version = "MockUnsloth/1.0"

    @property
    def port(self) -> int:
        return self.server.server_address[1]

    def log_message(self, fmt: str, *args: Any) -> None:
        print(f"{self.address_string()} - {fmt % args}")

    def read_json(self) -> dict[str, Any]:
        length = int(self.headers.get("Content-Length", "0"))
        raw = self.rfile.read(length) if length else b"{}"
        try:
            value = json.loads(raw.decode("utf-8"))
            return value if isinstance(value, dict) else {}
        except json.JSONDecodeError:
            return {}

    def send_json(self, status: int, payload: Any) -> None:
        body = json.dumps(payload, separators=(",", ":")).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def authorized(self) -> bool:
        return self.headers.get("Authorization") == f"Bearer {TOKEN}"

    def require_auth(self) -> bool:
        if self.authorized():
            return True
        self.send_json(HTTPStatus.UNAUTHORIZED, {"detail": "Not authenticated"})
        return False

    def do_GET(self) -> None:  # noqa: N802
        path = self.path.split("?", 1)[0]
        if path == "/api/health":
            self.send_json(HTTPStatus.OK, {"status": "healthy", "mock": True, "platform": "windows"})
        elif path == "/api/auth/status":
            self.send_json(HTTPStatus.OK, {
                "initialized": True,
                "default_username": "demo",
                "requires_password_change": False,
            })
        elif path == "/openapi.json":
            self.send_json(HTTPStatus.OK, openapi_document(self.port))
        elif not self.require_auth():
            return
        elif path == "/api/inference/status":
            self.send_json(HTTPStatus.OK, {"loaded": True, "model": "demo-model", "backend": "mock"})
        elif path == "/api/models/list":
            self.send_json(HTTPStatus.OK, {"models": [{"id": "demo-model", "format": "gguf"}]})
        elif path == "/api/train/hardware":
            self.send_json(HTTPStatus.OK, {"device": "Mock GPU", "vram_gb": 8, "cuda": True})
        elif path == "/api/datasets/local":
            self.send_json(HTTPStatus.OK, {"datasets": [{"name": "demo-dataset", "rows": 3}]})
        elif path == "/v1/models":
            self.send_json(HTTPStatus.OK, {"object": "list", "data": [{"id": "demo-model", "object": "model"}]})
        else:
            self.send_json(HTTPStatus.NOT_FOUND, {"detail": "Not found"})

    def do_POST(self) -> None:  # noqa: N802
        path = self.path.split("?", 1)[0]
        payload = self.read_json()
        if path == "/api/auth/login":
            if payload.get("username") == "demo" and payload.get("password") == "demo":
                self.send_json(HTTPStatus.OK, {
                    "access_token": TOKEN,
                    "refresh_token": "demo-refresh-token",
                    "token_type": "bearer",
                    "must_change_password": False,
                })
            else:
                self.send_json(HTTPStatus.UNAUTHORIZED, {"detail": "Incorrect password"})
            return

        if not self.require_auth():
            return

        if path == "/v1/chat/completions":
            messages = payload.get("messages", [])
            prompt = ""
            if isinstance(messages, list) and messages:
                last = messages[-1]
                if isinstance(last, dict):
                    prompt = str(last.get("content", ""))
            model = str(payload.get("model", "demo-model"))
            self.send_json(HTTPStatus.OK, {
                "id": "chatcmpl-mock-001",
                "object": "chat.completion",
                "model": model,
                "choices": [{
                    "index": 0,
                    "message": {
                        "role": "assistant",
                        "content": f"This is a mock Unsloth response to: {prompt}",
                    },
                    "finish_reason": "stop",
                }],
                "usage": {"prompt_tokens": 8, "completion_tokens": 12, "total_tokens": 20},
            })
        elif path == "/v1/messages":
            self.send_json(HTTPStatus.OK, {
                "id": "msg_mock_001",
                "type": "message",
                "role": "assistant",
                "model": payload.get("model", "demo-model"),
                "content": [{"type": "text", "text": "Mock Anthropic-compatible response."}],
                "stop_reason": "end_turn",
            })
        else:
            self.send_json(HTTPStatus.NOT_FOUND, {"detail": "Not found"})


def main() -> None:
    parser = argparse.ArgumentParser(description="Run the deterministic Unsloth API test fixture.")
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=18088)
    args = parser.parse_args()
    server = ThreadingHTTPServer((args.host, args.port), Handler)
    print(f"Mock Unsloth API listening on http://{args.host}:{args.port}", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
