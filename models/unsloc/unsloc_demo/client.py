from __future__ import annotations

import json
import time
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass
from typing import Any


PUBLIC_PATHS = {
    "/",
    "/api/health",
    "/api/auth/status",
    "/api/auth/login",
    "/api/auth/refresh",
    "/openapi.json",
    "/docs",
    "/redoc",
}


@dataclass(slots=True)
class ApiResponse:
    status: int
    ok: bool
    data: Any
    raw: str
    elapsed_ms: int
    error: str | None = None


@dataclass(slots=True, frozen=True)
class OpenApiOperation:
    method: str
    path: str
    summary: str
    tags: str
    requires_authentication: bool


class UnslocClient:
    """Small standard-library client for Unsloth Studio's local HTTP API."""

    def __init__(self, base_url: str = "http://127.0.0.1:8888", timeout: float = 300.0) -> None:
        self.base_url = self._normalize_base_url(base_url)
        self.timeout = timeout
        self.bearer_token: str | None = None
        self.refresh_token: str | None = None

    def set_bearer_token(self, token: str | None) -> None:
        self.bearer_token = token.strip() if token and token.strip() else None

    def request(self, method: str, path: str, payload: Any | None = None) -> ApiResponse:
        url = path if path.startswith(("http://", "https://")) else f"{self.base_url}/{path.lstrip('/')}"
        headers = {
            "Accept": "application/json",
            "User-Agent": "UnslocApiLab/1.0",
        }
        if self.bearer_token:
            headers["Authorization"] = f"Bearer {self.bearer_token}"

        body: bytes | None = None
        if payload is not None:
            body = json.dumps(payload, separators=(",", ":")).encode("utf-8")
            headers["Content-Type"] = "application/json"

        request = urllib.request.Request(url, data=body, headers=headers, method=method.upper())
        started = time.perf_counter()
        try:
            with urllib.request.urlopen(request, timeout=self.timeout) as response:
                raw = response.read().decode("utf-8", errors="replace")
                status = int(response.status)
                data = self._parse_json(raw)
                return ApiResponse(status, 200 <= status < 300, data, raw, self._elapsed_ms(started))
        except urllib.error.HTTPError as exc:
            raw = exc.read().decode("utf-8", errors="replace")
            data = self._parse_json(raw)
            return ApiResponse(
                int(exc.code),
                False,
                data,
                raw,
                self._elapsed_ms(started),
                self._extract_error(data, raw) or str(exc.reason),
            )
        except (urllib.error.URLError, TimeoutError, OSError) as exc:
            return ApiResponse(0, False, None, "", self._elapsed_ms(started), str(exc))

    def health(self) -> ApiResponse:
        return self.request("GET", "/api/health")

    def auth_status(self) -> ApiResponse:
        return self.request("GET", "/api/auth/status")

    def login(self, username: str, password: str) -> ApiResponse:
        response = self.request("POST", "/api/auth/login", {"username": username, "password": password})
        if response.ok and isinstance(response.data, dict):
            self.set_bearer_token(response.data.get("access_token"))
            refresh = response.data.get("refresh_token")
            self.refresh_token = str(refresh) if refresh else None
        return response

    def refresh(self) -> ApiResponse:
        if not self.refresh_token:
            return ApiResponse(0, False, None, "", 0, "No refresh token is available.")
        response = self.request("POST", "/api/auth/refresh", {"refresh_token": self.refresh_token})
        if response.ok and isinstance(response.data, dict):
            self.set_bearer_token(response.data.get("access_token"))
        return response

    def inference_status(self) -> ApiResponse:
        return self.request("GET", "/api/inference/status")

    def models(self) -> ApiResponse:
        return self.request("GET", "/v1/models")

    def studio_models(self) -> ApiResponse:
        return self.request("GET", "/api/models/list")

    def hardware(self) -> ApiResponse:
        return self.request("GET", "/api/train/hardware")

    def datasets(self) -> ApiResponse:
        return self.request("GET", "/api/datasets/local")

    def training_status(self) -> ApiResponse:
        return self.request("GET", "/api/train/status")

    def training_metrics(self) -> ApiResponse:
        return self.request("GET", "/api/train/metrics")

    def start_training(self, config: dict[str, Any]) -> ApiResponse:
        return self.request("POST", "/api/train/start", config)

    def stop_training(self, *, save: bool = False) -> ApiResponse:
        return self.request("POST", "/api/train/stop", {"save": save})

    def reset_training(self) -> ApiResponse:
        return self.request("POST", "/api/train/reset", {})

    def openapi_operations(self) -> tuple[ApiResponse, list[OpenApiOperation]]:
        response = self.request("GET", "/openapi.json")
        operations: list[OpenApiOperation] = []
        if response.ok and isinstance(response.data, dict):
            paths = response.data.get("paths", {})
            if isinstance(paths, dict):
                for path, methods in paths.items():
                    if not isinstance(methods, dict):
                        continue
                    for method, operation in methods.items():
                        normalized_method = method.upper()
                        if normalized_method not in {"GET", "POST", "PUT", "PATCH", "DELETE"}:
                            continue
                        operation = operation if isinstance(operation, dict) else {}
                        tags_value = operation.get("tags", [])
                        tags = ", ".join(str(tag) for tag in tags_value) if isinstance(tags_value, list) else ""
                        schema_security = bool(operation.get("security"))
                        inferred_security = path not in PUBLIC_PATHS and not path.startswith("/api/auth/")
                        operations.append(
                            OpenApiOperation(
                                normalized_method,
                                str(path),
                                str(operation.get("summary", "")),
                                tags,
                                schema_security or inferred_security,
                            )
                        )
        operations.sort(key=lambda item: (item.path.lower(), item.method))
        return response, operations

    def chat(
        self,
        model: str,
        prompt: str,
        *,
        system_prompt: str = "You are a concise assistant demonstrating a local Unsloth model.",
        temperature: float = 0.2,
        max_tokens: int = 256,
    ) -> ApiResponse:
        messages: list[dict[str, str]] = []
        if system_prompt.strip():
            messages.append({"role": "system", "content": system_prompt})
        messages.append({"role": "user", "content": prompt})
        return self.request(
            "POST",
            "/v1/chat/completions",
            {
                "model": model,
                "messages": messages,
                "temperature": temperature,
                "max_tokens": max_tokens,
                "stream": False,
            },
        )

    @staticmethod
    def extract_model_ids(data: Any) -> list[str]:
        ids: list[str] = []
        if not isinstance(data, dict):
            return ids
        candidates = data.get("data")
        if isinstance(candidates, list):
            for item in candidates:
                if isinstance(item, dict) and item.get("id"):
                    ids.append(str(item["id"]))
        candidates = data.get("models")
        if isinstance(candidates, list):
            for item in candidates:
                if isinstance(item, str):
                    ids.append(item)
                elif isinstance(item, dict):
                    for key in ("id", "name", "model_name", "model"):
                        if item.get(key):
                            ids.append(str(item[key]))
                            break
        return sorted(set(ids), key=str.lower)

    @staticmethod
    def extract_chat_content(data: Any) -> str:
        if not isinstance(data, dict):
            return ""
        choices = data.get("choices")
        if not isinstance(choices, list) or not choices:
            return ""
        first = choices[0]
        if not isinstance(first, dict):
            return ""
        message = first.get("message")
        if isinstance(message, dict):
            content = message.get("content")
            if isinstance(content, str):
                return content
            if content is not None:
                return json.dumps(content, indent=2, ensure_ascii=False)
        text = first.get("text")
        return str(text) if text is not None else ""

    @staticmethod
    def pretty(value: Any) -> str:
        if isinstance(value, str):
            try:
                value = json.loads(value)
            except json.JSONDecodeError:
                return value
        try:
            return json.dumps(value, indent=2, ensure_ascii=False)
        except TypeError:
            return str(value)

    @staticmethod
    def _parse_json(raw: str) -> Any:
        if not raw.strip():
            return None
        try:
            return json.loads(raw)
        except json.JSONDecodeError:
            return raw

    @staticmethod
    def _extract_error(data: Any, raw: str) -> str | None:
        if isinstance(data, dict):
            detail = data.get("detail")
            if detail:
                return str(detail)
            error = data.get("error")
            if isinstance(error, dict) and error.get("message"):
                return str(error["message"])
            if error:
                return str(error)
            if data.get("message"):
                return str(data["message"])
        return raw[:500] if raw else None

    @staticmethod
    def _elapsed_ms(started: float) -> int:
        return round((time.perf_counter() - started) * 1000)

    @staticmethod
    def _normalize_base_url(base_url: str) -> str:
        value = (base_url or "http://127.0.0.1:8888").strip().rstrip("/")
        parsed = urllib.parse.urlparse(value)
        if parsed.scheme not in {"http", "https"} or not parsed.netloc:
            raise ValueError("Base URL must be an absolute HTTP or HTTPS URL.")
        return value
