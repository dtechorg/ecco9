from __future__ import annotations

import json
import os
import threading
import tkinter as tk
import webbrowser
from dataclasses import dataclass
from tkinter import messagebox, ttk
from typing import Any, Callable

from .client import ApiResponse, OpenApiOperation, UnslocClient


BG = "#0f1218"
SURFACE = "#191e27"
SURFACE_2 = "#222834"
TEXT = "#f1f4f8"
MUTED = "#a3aebf"
ACCENT = "#62d382"
BLUE = "#5fa4ff"
DANGER = "#ff6f6f"
BORDER = "#343c4a"


@dataclass(slots=True)
class ConnectionBundle:
    client: UnslocClient
    health: ApiResponse
    auth: ApiResponse
    login: ApiResponse | None
    schema: ApiResponse
    operations: list[OpenApiOperation]
    probes: list[tuple[str, str, ApiResponse]]


class UnslocApiLab(tk.Tk):
    def __init__(self) -> None:
        super().__init__()
        self.title("Unsloc API Lab — Unsloth Studio Demo")
        self.geometry("1450x900")
        self.minsize(1120, 720)
        self.configure(bg=BG)

        self.base_url = tk.StringVar(value=os.getenv("UNSLOTH_BASE_URL") or os.getenv("UNSLOC_BASE_URL") or "http://127.0.0.1:8888")
        self.username = tk.StringVar(value=os.getenv("UNSLOTH_USERNAME", "unsloth"))
        self.password = tk.StringVar()
        self.api_key = tk.StringVar(value=os.getenv("UNSLOTH_API_KEY", ""))
        self.connection_state = tk.StringVar(value="Not tested")
        self.schema_metric = tk.StringVar(value="—")
        self.model_metric = tk.StringVar(value="—")
        self.latency_metric = tk.StringVar(value="—")
        self.auth_metric = tk.StringVar(value="Unknown")
        self.endpoint_search = tk.StringVar()
        self.tag_filter = tk.StringVar(value="All tags")
        self.request_method = tk.StringVar(value="GET")
        self.request_path = tk.StringVar(value="/api/health")
        self.chat_model = tk.StringVar()
        self.temperature = tk.DoubleVar(value=0.2)
        self.max_tokens = tk.IntVar(value=256)
        self.chat_status = tk.StringVar(value="Load a model in Unsloth Studio, then select it here.")

        self.operations: list[OpenApiOperation] = []
        self.client: UnslocClient | None = None
        self.busy = False

        self._configure_styles()
        self._build_ui()
        self.after(250, lambda: self.test_connection(full=False))

    def _configure_styles(self) -> None:
        style = ttk.Style(self)
        if "clam" in style.theme_names():
            style.theme_use("clam")
        style.configure("TFrame", background=BG)
        style.configure("Surface.TFrame", background=SURFACE)
        style.configure("TLabel", background=BG, foreground=TEXT, font=("Segoe UI", 10))
        style.configure("Muted.TLabel", background=BG, foreground=MUTED, font=("Segoe UI", 9))
        style.configure("Surface.TLabel", background=SURFACE, foreground=TEXT, font=("Segoe UI", 10))
        style.configure("Field.TLabel", background=SURFACE, foreground=MUTED, font=("Segoe UI Semibold", 9))
        style.configure("MetricTitle.TLabel", background=SURFACE_2, foreground=MUTED, font=("Segoe UI Semibold", 8))
        style.configure("Metric.TLabel", background=SURFACE_2, foreground=TEXT, font=("Segoe UI Semibold", 20))
        style.configure("TEntry", fieldbackground=SURFACE_2, foreground=TEXT, insertcolor=TEXT, bordercolor=BORDER, lightcolor=BORDER, darkcolor=BORDER, padding=7)
        style.configure("TCombobox", fieldbackground=SURFACE_2, background=SURFACE_2, foreground=TEXT, arrowcolor=TEXT, padding=6)
        style.map("TCombobox", fieldbackground=[("readonly", SURFACE_2)], foreground=[("readonly", TEXT)])
        style.configure("Accent.TButton", background=ACCENT, foreground="#08110b", font=("Segoe UI Semibold", 9), borderwidth=0, padding=(12, 8))
        style.map("Accent.TButton", background=[("active", "#7ae098"), ("disabled", "#405348")])
        style.configure("Blue.TButton", background=BLUE, foreground="#08101a", font=("Segoe UI Semibold", 9), borderwidth=0, padding=(12, 8))
        style.map("Blue.TButton", background=[("active", "#7bb5ff"), ("disabled", "#3b4c62")])
        style.configure("Muted.TButton", background="#545b6a", foreground=TEXT, font=("Segoe UI Semibold", 9), borderwidth=0, padding=(12, 8))
        style.configure("Danger.TButton", background="#784e4e", foreground=TEXT, font=("Segoe UI Semibold", 9), borderwidth=0, padding=(12, 8))
        style.configure("TNotebook", background=BG, borderwidth=0)
        style.configure("TNotebook.Tab", background=SURFACE, foreground=MUTED, padding=(18, 9), font=("Segoe UI Semibold", 9))
        style.map("TNotebook.Tab", background=[("selected", SURFACE_2)], foreground=[("selected", TEXT)])
        style.configure("Treeview", background=SURFACE, fieldbackground=SURFACE, foreground=TEXT, rowheight=29, bordercolor=BORDER, font=("Segoe UI", 9))
        style.configure("Treeview.Heading", background=SURFACE_2, foreground=TEXT, font=("Segoe UI Semibold", 9), relief="flat")
        style.map("Treeview", background=[("selected", "#314a46")], foreground=[("selected", TEXT)])

    def _build_ui(self) -> None:
        root = ttk.Frame(self, padding=(18, 14))
        root.pack(fill="both", expand=True)

        header = ttk.Frame(root)
        header.pack(fill="x", pady=(0, 10))
        title_block = ttk.Frame(header)
        title_block.pack(side="left")
        ttk.Label(title_block, text="UNSLOC API LAB", font=("Segoe UI Semibold", 20), foreground=TEXT).pack(anchor="w")
        ttk.Label(title_block, text="Desktop tester for the local Unsloth Studio API", style="Muted.TLabel").pack(anchor="w")
        self.connection_badge = ttk.Label(header, textvariable=self.connection_state, font=("Segoe UI Semibold", 10), foreground=MUTED)
        self.connection_badge.pack(side="right", padx=8)

        self._build_connection_panel(root)

        self.notebook = ttk.Notebook(root)
        self.notebook.pack(fill="both", expand=True, pady=(12, 0))
        self._build_overview_tab()
        self._build_endpoints_tab()
        self._build_chat_tab()
        self._build_capabilities_tab()

    def _build_connection_panel(self, parent: ttk.Frame) -> None:
        panel = ttk.Frame(parent, style="Surface.TFrame", padding=14)
        panel.pack(fill="x")
        for column, weight in enumerate((0, 3, 0, 1, 0, 1, 0, 2, 0, 0)):
            panel.columnconfigure(column, weight=weight)

        self._field(panel, "Base URL", self.base_url, 0, 0, width=30)
        self._field(panel, "Username", self.username, 2, 0, width=13)
        self._field(panel, "Password", self.password, 4, 0, width=14, show="•")
        self._field(panel, "API key", self.api_key, 6, 0, width=24, show="•")

        self.test_button = ttk.Button(panel, text="Test connection", style="Accent.TButton", command=lambda: self.test_connection(full=False))
        self.test_button.grid(row=0, column=8, padx=5, sticky="ew")
        self.full_test_button = ttk.Button(panel, text="Run feature test", style="Blue.TButton", command=lambda: self.test_connection(full=True))
        self.full_test_button.grid(row=0, column=9, padx=(5, 0), sticky="ew")

        ttk.Label(
            panel,
            text="Studio login covers internal /api routes; a generated sk-unsloth key covers /v1 integrations. Secrets remain in memory and are never saved by this app.",
            style="Field.TLabel",
        ).grid(row=1, column=0, columnspan=8, sticky="w", pady=(10, 0))
        ttk.Button(panel, text="Clear secrets", style="Muted.TButton", command=self.clear_secrets).grid(row=1, column=8, padx=5, pady=(8, 0), sticky="ew")
        ttk.Button(panel, text="Close", style="Danger.TButton", command=self.destroy).grid(row=1, column=9, padx=(5, 0), pady=(8, 0), sticky="ew")

    def _field(self, parent: ttk.Frame, label: str, variable: tk.StringVar, label_column: int, row: int, *, width: int, show: str | None = None) -> None:
        ttk.Label(parent, text=label, style="Field.TLabel").grid(row=row, column=label_column, padx=(0, 7), sticky="w")
        ttk.Entry(parent, textvariable=variable, width=width, show=show or "").grid(row=row, column=label_column + 1, padx=(0, 12), sticky="ew")

    def _build_overview_tab(self) -> None:
        tab = ttk.Frame(self.notebook, padding=12)
        self.notebook.add(tab, text="Overview")

        metrics = ttk.Frame(tab)
        metrics.pack(fill="x", pady=(0, 10))
        for variable, title in (
            (self.schema_metric, "SCHEMA OPERATIONS"),
            (self.model_metric, "DISCOVERED MODELS"),
            (self.latency_metric, "LAST LATENCY"),
            (self.auth_metric, "AUTH STATE"),
        ):
            card = ttk.Frame(metrics, style="Surface.TFrame", padding=14)
            card.pack(side="left", fill="x", expand=True, padx=(0, 10))
            card.configure(style="Surface.TFrame")
            title_label = tk.Label(card, text=title, bg=SURFACE_2, fg=MUTED, font=("Segoe UI Semibold", 8), anchor="w")
            value_label = tk.Label(card, textvariable=variable, bg=SURFACE_2, fg=TEXT, font=("Segoe UI Semibold", 20), anchor="w")
            card.configure(style="Surface.TFrame")
            card["padding"] = 0
            title_label.pack(fill="x", padx=14, pady=(12, 0))
            value_label.pack(fill="both", padx=14, pady=(0, 12))

        split = ttk.Panedwindow(tab, orient="horizontal")
        split.pack(fill="both", expand=True)
        probes_frame = self._surface(split, "Feature probes")
        log_frame = self._surface(split, "Activity and response previews")
        split.add(probes_frame, weight=3)
        split.add(log_frame, weight=2)

        columns = ("method", "path", "status", "ok", "elapsed", "preview")
        self.probe_tree = ttk.Treeview(probes_frame, columns=columns, show="headings")
        headings = {"method": "Method", "path": "Path", "status": "HTTP", "ok": "OK", "elapsed": "ms", "preview": "Response preview"}
        widths = {"method": 62, "path": 220, "status": 58, "ok": 45, "elapsed": 65, "preview": 480}
        for column in columns:
            self.probe_tree.heading(column, text=headings[column])
            self.probe_tree.column(column, width=widths[column], stretch=column in {"path", "preview"})
        self.probe_tree.pack(fill="both", expand=True)

        self.activity_log = tk.Text(log_frame, bg="#14181f", fg=TEXT, insertbackground=TEXT, relief="flat", font=("Cascadia Mono", 9), wrap="word")
        self.activity_log.pack(fill="both", expand=True)
        self.activity_log.configure(state="disabled")

    def _build_endpoints_tab(self) -> None:
        tab = ttk.Frame(self.notebook, padding=12)
        self.notebook.add(tab, text="Endpoint Explorer")

        filters = ttk.Frame(tab)
        filters.pack(fill="x", pady=(0, 9))
        ttk.Label(filters, text="Search").pack(side="left")
        search_entry = ttk.Entry(filters, textvariable=self.endpoint_search, width=45)
        search_entry.pack(side="left", padx=(8, 18), fill="x", expand=True)
        ttk.Label(filters, text="Tag").pack(side="left")
        self.tag_combo = ttk.Combobox(filters, textvariable=self.tag_filter, values=["All tags"], state="readonly", width=25)
        self.tag_combo.pack(side="left", padx=(8, 18))
        ttk.Button(filters, text="Reload schema", style="Blue.TButton", command=self.reload_schema).pack(side="right")
        self.endpoint_search.trace_add("write", lambda *_: self.filter_endpoints())
        self.tag_combo.bind("<<ComboboxSelected>>", lambda *_: self.filter_endpoints())

        endpoint_frame = self._surface(tab, "Live OpenAPI operations")
        endpoint_frame.pack(fill="both", expand=True, pady=(0, 10))
        columns = ("method", "path", "summary", "tags", "auth")
        self.endpoint_tree = ttk.Treeview(endpoint_frame, columns=columns, show="headings", height=11)
        for column, heading, width in (
            ("method", "Method", 70),
            ("path", "Path", 360),
            ("summary", "Summary", 410),
            ("tags", "Tags", 190),
            ("auth", "Auth", 60),
        ):
            self.endpoint_tree.heading(column, text=heading)
            self.endpoint_tree.column(column, width=width, stretch=column in {"path", "summary", "tags"})
        self.endpoint_tree.pack(fill="both", expand=True)
        self.endpoint_tree.bind("<Double-1>", self.prepare_selected_endpoint)

        composer_split = ttk.Panedwindow(tab, orient="horizontal")
        composer_split.pack(fill="both", expand=True)
        request_frame = self._surface(composer_split, "Request composer")
        response_frame = self._surface(composer_split, "Response")
        composer_split.add(request_frame, weight=1)
        composer_split.add(response_frame, weight=1)

        request_top = ttk.Frame(request_frame, style="Surface.TFrame")
        request_top.pack(fill="x", pady=(0, 8))
        ttk.Combobox(request_top, textvariable=self.request_method, values=("GET", "POST", "PUT", "PATCH", "DELETE"), state="readonly", width=9).pack(side="left")
        ttk.Entry(request_top, textvariable=self.request_path).pack(side="left", fill="x", expand=True, padx=8)
        ttk.Button(request_top, text="Run request", style="Accent.TButton", command=self.run_custom_request).pack(side="right")
        self.request_body = tk.Text(request_frame, height=8, bg="#14181f", fg=TEXT, insertbackground=TEXT, relief="flat", font=("Cascadia Mono", 9), wrap="none")
        self.request_body.insert("1.0", "{}")
        self.request_body.pack(fill="both", expand=True)
        ttk.Label(request_frame, text="Double-click an operation above. Non-GET requests require confirmation.", style="Field.TLabel").pack(anchor="w", pady=(6, 0))

        self.response_text = tk.Text(response_frame, bg="#14181f", fg=TEXT, insertbackground=TEXT, relief="flat", font=("Cascadia Mono", 9), wrap="word")
        self.response_text.pack(fill="both", expand=True)

    def _build_chat_tab(self) -> None:
        tab = ttk.Frame(self.notebook, padding=12)
        self.notebook.add(tab, text="Chat Demo")
        split = ttk.Panedwindow(tab, orient="horizontal")
        split.pack(fill="both", expand=True)
        composer = self._surface(split, "OpenAI-compatible request")
        response = self._surface(split, "Assistant response")
        split.add(composer, weight=1)
        split.add(response, weight=1)

        model_row = ttk.Frame(composer, style="Surface.TFrame")
        model_row.pack(fill="x", pady=(0, 8))
        ttk.Label(model_row, text="Model", style="Field.TLabel").pack(side="left")
        self.model_combo = ttk.Combobox(model_row, textvariable=self.chat_model)
        self.model_combo.pack(side="left", fill="x", expand=True, padx=8)
        ttk.Button(model_row, text="Load models", style="Blue.TButton", command=self.load_models).pack(side="right")

        settings = ttk.Frame(composer, style="Surface.TFrame")
        settings.pack(fill="x", pady=(0, 8))
        ttk.Label(settings, text="Temperature", style="Field.TLabel").pack(side="left")
        ttk.Spinbox(settings, from_=0.0, to=2.0, increment=0.05, textvariable=self.temperature, width=8).pack(side="left", padx=(8, 20))
        ttk.Label(settings, text="Max tokens", style="Field.TLabel").pack(side="left")
        ttk.Spinbox(settings, from_=1, to=32768, increment=64, textvariable=self.max_tokens, width=10).pack(side="left", padx=8)

        ttk.Label(composer, text="System prompt", style="Field.TLabel").pack(anchor="w")
        self.system_prompt = tk.Text(composer, height=3, bg="#14181f", fg=TEXT, insertbackground=TEXT, relief="flat", font=("Segoe UI", 10), wrap="word")
        self.system_prompt.insert("1.0", "You are a concise assistant demonstrating a local Unsloth model.")
        self.system_prompt.pack(fill="x", pady=(4, 9))

        ttk.Label(composer, text="Prompt", style="Field.TLabel").pack(anchor="w")
        self.chat_prompt = tk.Text(composer, bg="#14181f", fg=TEXT, insertbackground=TEXT, relief="flat", font=("Segoe UI", 10), wrap="word")
        self.chat_prompt.insert("1.0", "Explain in three short points why local model inference can be useful.")
        self.chat_prompt.pack(fill="both", expand=True, pady=(4, 9))
        ttk.Button(composer, text="Send /v1/chat/completions", style="Accent.TButton", command=self.send_chat).pack(fill="x")
        ttk.Label(composer, textvariable=self.chat_status, style="Field.TLabel", wraplength=600).pack(anchor="w", pady=(8, 0))

        self.chat_response = tk.Text(response, bg="#14181f", fg=TEXT, insertbackground=TEXT, relief="flat", font=("Segoe UI", 10), wrap="word")
        self.chat_response.pack(fill="both", expand=True)

    def _build_capabilities_tab(self) -> None:
        tab = ttk.Frame(self.notebook, padding=12)
        self.notebook.add(tab, text="Capability Brief")
        brief = tk.Text(tab, bg=SURFACE, fg=TEXT, relief="flat", font=("Segoe UI", 10), wrap="word", padx=24, pady=20)
        brief.pack(fill="both", expand=True)
        brief.tag_configure("heading", font=("Segoe UI Semibold", 18), foreground=TEXT, spacing3=12)
        brief.tag_configure("section", font=("Segoe UI Semibold", 11), foreground=ACCENT, spacing1=14, spacing3=5)
        brief.tag_configure("muted", foreground=MUTED)
        brief.tag_configure("link", foreground=BLUE, underline=True)
        brief.insert("end", "UNSLOTH STUDIO CAPABILITIES\n", "heading")
        sections = [
            ("INFERENCE AND API", "Run local text, vision, audio/TTS, embedding, GGUF, MLX, and diffusion models. Current Studio releases expose OpenAI-compatible /v1/chat/completions and /v1/models plus Anthropic-compatible /v1/messages. Streaming, tool calling, vision inputs, code execution, web search, deep research, and automatic inference settings are supported."),
            ("MODEL AND DATA OPERATIONS", "Search, download, load, validate, unload, and inspect models and LoRA adapters. Data Recipes transform structured and unstructured files into datasets through a node workflow. The live schema includes cached-model, GGUF-variant, download-progress, folder-scan, provider, RAG, and MCP operations."),
            ("TRAINING AND EXPORT", "Fine-tuning, pretraining, reinforcement learning, quantized training, and multi-GPU workflows are available. Studio exposes training status, progress, metrics, history, hardware, and GPU telemetry. Export routes cover merged, base, LoRA, GGUF, and safetensors artifacts."),
            ("SECURITY MODEL", "Studio-internal routes use bearer tokens returned by /api/auth/login. External integrations use a generated sk-unsloth key in the Authorization header. The application keeps credentials only in memory and masks authentication responses in its log."),
            ("LIVE DISCOVERY", "The Endpoint Explorer reads /openapi.json from the installed service. This makes the application adapt to the exact API version on this computer instead of relying on a fixed endpoint list."),
        ]
        for heading, paragraph in sections:
            brief.insert("end", heading + "\n", "section")
            brief.insert("end", paragraph + "\n\n")
        brief.insert("end", "Official API guide\n", "link")
        brief.tag_bind("link", "<Button-1>", lambda _event: webbrowser.open("https://unsloth.ai/docs/basics/api"))
        brief.insert("end", "https://unsloth.ai/docs/basics/api\n", "muted")
        brief.insert("end", "Studio overview\n", "link2")
        brief.tag_configure("link2", foreground=BLUE, underline=True)
        brief.tag_bind("link2", "<Button-1>", lambda _event: webbrowser.open("https://unsloth.ai/docs/new/studio"))
        brief.insert("end", "https://unsloth.ai/docs/new/studio\n", "muted")
        brief.configure(state="disabled")

    def _surface(self, parent: Any, title: str) -> ttk.Frame:
        outer = ttk.Frame(parent, style="Surface.TFrame", padding=12)
        ttk.Label(outer, text=title, style="Surface.TLabel", font=("Segoe UI Semibold", 11)).pack(anchor="w", pady=(0, 8))
        return outer

    def clear_secrets(self) -> None:
        self.password.set("")
        self.api_key.set("")
        if self.client:
            self.client.set_bearer_token(None)
            self.client.refresh_token = None
        self.log("Secrets cleared from the application session.")

    def test_connection(self, *, full: bool) -> None:
        if self.busy:
            return
        settings = self._settings()
        self._set_connection("Testing…", BLUE)
        self._clear_probes()
        self._clear_log()

        def work() -> ConnectionBundle:
            client = UnslocClient(settings["base_url"])
            if settings["api_key"]:
                client.set_bearer_token(settings["api_key"])
            health = client.health()
            auth = client.auth_status() if health.ok else ApiResponse(0, False, None, "", 0, "Service unavailable")
            login: ApiResponse | None = None
            if health.ok and not settings["api_key"] and settings["password"]:
                login = client.login(settings["username"], settings["password"])
            schema, operations = client.openapi_operations() if health.ok else (ApiResponse(0, False, None, "", 0, "Service unavailable"), [])
            probes: list[tuple[str, str, ApiResponse]] = []
            if full and health.ok:
                probes = [
                    ("GET", "/api/inference/status", client.inference_status()),
                    ("GET", "/v1/models", client.models()),
                    ("GET", "/api/train/hardware", client.hardware()),
                    ("GET", "/api/datasets/local", client.datasets()),
                ]
            return ConnectionBundle(client, health, auth, login, schema, operations, probes)

        self.run_background(work, self._show_connection_bundle)

    def _show_connection_bundle(self, bundle: ConnectionBundle) -> None:
        self.client = bundle.client
        self.add_probe("GET", "/api/health", bundle.health)
        self.add_probe("GET", "/api/auth/status", bundle.auth)
        if bundle.login:
            self.add_probe("POST", "/api/auth/login", bundle.login, sensitive=True)
        self.add_probe("GET", "/openapi.json", bundle.schema)
        for method, path, response in bundle.probes:
            self.add_probe(method, path, response)
            if path == "/v1/models" and response.ok:
                self._update_models(UnslocClient.extract_model_ids(response.data))

        if bundle.health.ok:
            self._set_connection("Online", ACCENT)
        else:
            self._set_connection("Offline", DANGER)
            self.auth_metric.set("Unavailable")
            self.log(f"Service is not reachable: {bundle.health.error}", warning=True)
            self.log("Start it with: unsloth studio -H 127.0.0.1 -p 8888", warning=True)
            return

        if isinstance(bundle.auth.data, dict):
            needs_change = bool(bundle.auth.data.get("requires_password_change"))
            self.auth_metric.set("Setup required" if needs_change else "Ready")
            if needs_change:
                self.log("The Studio account is in first-run state. Protected routes return HTTP 403 until the first password change is completed in Unsloth Studio.", warning=True)
        if bundle.login and bundle.login.ok and isinstance(bundle.login.data, dict):
            must_change = bool(bundle.login.data.get("must_change_password"))
            self.auth_metric.set("Change required" if must_change else "Authenticated")
            self.log("Studio login succeeded." if not must_change else "Login succeeded, but a first password change is still required.", warning=must_change)
        elif self.api_key.get().strip():
            self.auth_metric.set("API key supplied")
        elif not self.password.get():
            self.log("No credential supplied; public discovery ran successfully and protected probes may return 401/403.")

        self.operations = bundle.operations
        self.schema_metric.set(f"{len(self.operations):,}")
        self._update_tag_filter()
        self.filter_endpoints()
        self.log(f"Loaded {len(self.operations):,} operations from the live OpenAPI schema.")

    def reload_schema(self) -> None:
        settings = self._settings()

        def work() -> tuple[ApiResponse, list[OpenApiOperation]]:
            client = UnslocClient(settings["base_url"])
            if settings["api_key"]:
                client.set_bearer_token(settings["api_key"])
            return client.openapi_operations()

        def done(result: tuple[ApiResponse, list[OpenApiOperation]]) -> None:
            response, operations = result
            self.add_probe("GET", "/openapi.json", response)
            if response.ok:
                self.operations = operations
                self.schema_metric.set(f"{len(operations):,}")
                self._update_tag_filter()
                self.filter_endpoints()

        self.run_background(work, done)

    def load_models(self) -> None:
        settings = self._settings()

        def work() -> ApiResponse:
            client = self._authenticated_client(settings)
            return client.models()

        def done(response: ApiResponse) -> None:
            self.add_probe("GET", "/v1/models", response)
            if response.ok:
                self._update_models(UnslocClient.extract_model_ids(response.data))
            else:
                self.chat_status.set(response.error or "Model list failed.")

        self.run_background(work, done)

    def send_chat(self) -> None:
        model = self.chat_model.get().strip()
        prompt = self.chat_prompt.get("1.0", "end").strip()
        if not model:
            messagebox.showinfo("Model required", "Load or enter a model identifier first.", parent=self)
            return
        if not prompt:
            messagebox.showinfo("Prompt required", "Enter a prompt first.", parent=self)
            return
        settings = self._settings()
        system_prompt = self.system_prompt.get("1.0", "end").strip()
        temperature = self.temperature.get()
        max_tokens = self.max_tokens.get()
        self.chat_status.set("Generating…")
        self._set_text(self.chat_response, "")

        def work() -> ApiResponse:
            client = self._authenticated_client(settings, require_ready=True)
            return client.chat(model, prompt, system_prompt=system_prompt, temperature=temperature, max_tokens=max_tokens)

        def done(response: ApiResponse) -> None:
            self.latency_metric.set(f"{response.elapsed_ms:,} ms")
            if response.ok:
                content = UnslocClient.extract_chat_content(response.data)
                self._set_text(self.chat_response, content or UnslocClient.pretty(response.data))
                self.chat_status.set(f"Completed in {response.elapsed_ms / 1000:.1f}s using {model}.")
                self.log("Chat completion succeeded.")
            else:
                self._set_text(self.chat_response, UnslocClient.pretty(response.data or response.raw or response.error))
                self.chat_status.set(response.error or "Chat request failed.")
                self.log(f"Chat request failed: {response.error}", warning=True)

        self.run_background(work, done)

    def run_custom_request(self) -> None:
        method = self.request_method.get().upper()
        path = self.request_path.get().strip()
        if not path.startswith("/") and not path.startswith(("http://", "https://")):
            path = "/" + path
        if "{" in path:
            messagebox.showwarning("Path parameters required", "Replace all {path_parameters} before running the request.", parent=self)
            return
        payload: Any | None = None
        if method != "GET":
            if not messagebox.askyesno("Confirm API operation", f"Run {method} {path}?\n\nNon-GET requests may change local Studio state. Review the payload first.", icon="warning", parent=self):
                return
            raw_body = self.request_body.get("1.0", "end").strip()
            if raw_body:
                try:
                    payload = json.loads(raw_body)
                except json.JSONDecodeError as exc:
                    messagebox.showerror("Invalid JSON", str(exc), parent=self)
                    return
        settings = self._settings()

        def work() -> ApiResponse:
            client = self._authenticated_client(settings)
            return client.request(method, path, payload)

        def done(response: ApiResponse) -> None:
            self.add_probe(method, path, response)
            self._set_text(self.response_text, UnslocClient.pretty(response.data if response.data is not None else response.raw or response.error))

        self.run_background(work, done)

    def prepare_selected_endpoint(self, _event: tk.Event[Any]) -> None:
        selected = self.endpoint_tree.selection()
        if not selected:
            return
        values = self.endpoint_tree.item(selected[0], "values")
        if len(values) >= 2:
            self.request_method.set(str(values[0]))
            self.request_path.set(str(values[1]))
            self._set_text(self.request_body, "" if values[0] == "GET" else "{}")

    def filter_endpoints(self) -> None:
        if not hasattr(self, "endpoint_tree"):
            return
        query = self.endpoint_search.get().strip().lower()
        tag = self.tag_filter.get()
        for item in self.endpoint_tree.get_children():
            self.endpoint_tree.delete(item)
        for operation in self.operations:
            haystack = f"{operation.method} {operation.path} {operation.summary} {operation.tags}".lower()
            tags = [part.strip() for part in operation.tags.split(",") if part.strip()]
            if query and query not in haystack:
                continue
            if tag != "All tags" and tag not in tags:
                continue
            self.endpoint_tree.insert("", "end", values=(operation.method, operation.path, operation.summary, operation.tags, "Yes" if operation.requires_authentication else "No"))

    def add_probe(self, method: str, path: str, response: ApiResponse, *, sensitive: bool = False) -> None:
        preview = "<sensitive response omitted>" if sensitive else UnslocClient.pretty(response.data if response.data is not None else response.raw or response.error)
        preview = " ".join(preview.split())
        if len(preview) > 700:
            preview = preview[:700] + "…"
        self.probe_tree.insert("", 0, values=(method, path, response.status, "Yes" if response.ok else "No", response.elapsed_ms, preview))
        self.latency_metric.set(f"{response.elapsed_ms:,} ms")
        suffix = f" — {response.error}" if response.error else ""
        self.log(f"{method} {path} → HTTP {response.status} ({response.elapsed_ms:,} ms){suffix}", warning=not response.ok)

    def run_background(self, work: Callable[[], Any], done: Callable[[Any], None]) -> None:
        if self.busy:
            return
        self.busy = True
        self._set_buttons_enabled(False)

        def target() -> None:
            try:
                result = work()
            except Exception as exc:  # noqa: BLE001
                self.after(0, lambda error=exc: self._background_failed(error))
            else:
                self.after(0, lambda value=result: self._background_done(done, value))

        threading.Thread(target=target, daemon=True).start()

    def _background_done(self, done: Callable[[Any], None], result: Any) -> None:
        self.busy = False
        self._set_buttons_enabled(True)
        done(result)

    def _background_failed(self, error: Exception) -> None:
        self.busy = False
        self._set_buttons_enabled(True)
        self.log(str(error), warning=True)
        messagebox.showerror("Request error", str(error), parent=self)

    def _set_buttons_enabled(self, enabled: bool) -> None:
        state = "normal" if enabled else "disabled"
        self.test_button.configure(state=state)
        self.full_test_button.configure(state=state)

    def _authenticated_client(self, settings: dict[str, str], *, require_ready: bool = False) -> UnslocClient:
        client = UnslocClient(settings["base_url"])
        if settings["api_key"]:
            client.set_bearer_token(settings["api_key"])
            return client
        if settings["password"]:
            login = client.login(settings["username"], settings["password"])
            if not login.ok:
                raise RuntimeError(login.error or "Studio login failed.")
            if require_ready and isinstance(login.data, dict) and login.data.get("must_change_password"):
                raise RuntimeError("Unsloth requires the first Studio password change before protected endpoints can be used.")
        return client

    def _settings(self) -> dict[str, str]:
        return {
            "base_url": self.base_url.get().strip() or "http://127.0.0.1:8888",
            "username": self.username.get().strip() or "unsloth",
            "password": self.password.get(),
            "api_key": self.api_key.get().strip(),
        }

    def _update_models(self, models: list[str]) -> None:
        self.model_metric.set(f"{len(models):,}")
        self.model_combo.configure(values=models)
        if models:
            self.chat_model.set(models[0])
            self.chat_status.set(f"Discovered {len(models)} loaded model(s).")
        else:
            self.chat_status.set("No loaded models were reported.")
        self.log(f"Discovered {len(models)} loaded model(s).")

    def _update_tag_filter(self) -> None:
        tags = sorted({part.strip() for operation in self.operations for part in operation.tags.split(",") if part.strip()}, key=str.lower)
        self.tag_combo.configure(values=["All tags", *tags])
        if self.tag_filter.get() not in {"All tags", *tags}:
            self.tag_filter.set("All tags")

    def _set_connection(self, text: str, color: str) -> None:
        self.connection_state.set(text)
        self.connection_badge.configure(foreground=color)

    def _clear_probes(self) -> None:
        for item in self.probe_tree.get_children():
            self.probe_tree.delete(item)

    def _clear_log(self) -> None:
        self.activity_log.configure(state="normal")
        self.activity_log.delete("1.0", "end")
        self.activity_log.configure(state="disabled")

    def log(self, text: str, *, warning: bool = False) -> None:
        self.activity_log.configure(state="normal")
        tag = "warning" if warning else "normal"
        self.activity_log.tag_configure("warning", foreground=DANGER)
        self.activity_log.tag_configure("normal", foreground=TEXT)
        from datetime import datetime

        self.activity_log.insert("end", f"[{datetime.now():%H:%M:%S}] {text}\n", tag)
        self.activity_log.see("end")
        self.activity_log.configure(state="disabled")

    @staticmethod
    def _set_text(widget: tk.Text, text: str) -> None:
        widget.configure(state="normal")
        widget.delete("1.0", "end")
        widget.insert("1.0", text)


def main() -> None:
    app = UnslocApiLab()
    app.mainloop()


if __name__ == "__main__":
    main()
