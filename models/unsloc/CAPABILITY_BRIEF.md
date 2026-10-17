# Unsloc API Lab: Capability Brief

**Author:** Manus AI  
**Target:** Local Unsloth Studio installation on the attached Windows computer

## Executive summary

The installed service is **Unsloth Studio**, a local environment for running, training, evaluating, and exporting open models. Its external inference surface supports OpenAI-compatible and Anthropic-compatible requests on the same port, while its larger internal API manages models, training, datasets, Data Recipes, providers, retrieval, settings, exports, and observability.[1] [2] The live installation on this computer reports **Unsloth UI Backend 2026.8.22**, publishes an OpenAPI 3.1 schema with **424 operations**, and listens on `http://127.0.0.1:8888`.[3]

The new **Unsloc API Lab** desktop application connects to that live service, tests public and authenticated routes, discovers the current OpenAPI schema, filters and runs endpoints, lists loaded models, and submits non-streaming requests to `POST /v1/chat/completions`. The application deliberately keeps passwords and bearer keys in memory and masks authentication responses in its activity log.

> **Current local precondition:** the live Studio administrator account is still in first-run state. Login with the generated bootstrap credential succeeds, but protected feature routes return HTTP 403 with `Password change required` until the initial password change is completed.[4]

## Confirmed local environment

| Component | Detected state | Consequence |
|---|---|---|
| Operating system | Windows 11, 64-bit | The application uses a native desktop window and a one-click `.cmd` launcher. |
| Python | Python 3.12.10 | The selected implementation uses only Python’s standard library and requires no package installation. |
| Unsloth | Installed under `%USERPROFILE%\.unsloth\studio` | The application defaults to `http://127.0.0.1:8888`. |
| Live API | Reachable on `127.0.0.1:8888` | Public health, authentication status, and OpenAPI discovery were tested successfully.[3] [4] |
| GPU | NVIDIA GeForce MX550 with Intel Iris Xe graphics | Small quantized models are the realistic local inference target; model fit remains dependent on quantization, context, offloading, and available system memory. |

## What the API can do

| Capability area | Practical features | Representative API surface |
|---|---|---|
| **External inference** | OpenAI Chat Completions, OpenAI Responses, Anthropic Messages, streaming, tool calling, vision inputs, and loaded-model discovery.[1] | `POST /v1/chat/completions`, `POST /v1/responses`, `POST /v1/messages`, `GET /v1/models` |
| **Agent tools** | Self-healing tool calls, Python and Bash execution, web search, deep research, and configurable server-side tool policy.[1] | Fields such as `enable_tools`, `enabled_tools`, `tools`, `tool_choice`, and `session_id` on inference requests |
| **Model operations** | Search, download, inspect, load, validate, unload, scan local folders, manage LoRA adapters, inspect GGUF variants, and monitor download progress.[2] [3] | `/api/models/*`, `/api/inference/load`, `/api/inference/validate`, `/api/inference/unload` |
| **Training** | Fine-tuning, pretraining, reinforcement learning, quantized workflows, multi-GPU support, training status, progress, metrics, and history.[2] | `/api/train/start`, `/api/train/stop`, `/api/train/status`, `/api/train/metrics`, `/api/train/runs` |
| **Datasets and Data Recipes** | Upload or inspect structured and unstructured files, validate formats, build synthetic datasets, and use node-based data workflows.[2] | `/api/datasets/*`, `/api/data-recipe/*` |
| **Observability** | Training loss, gradient norms, GPU utilization, request monitoring, token counts, latency, throughput, and errors.[1] [2] | Training metrics routes and the Studio API Monitor |
| **Export** | Export fine-tuned or base models to GGUF, safetensors, merged, base, or LoRA artifacts for other runtimes.[2] | `/api/export/export/gguf`, `/api/export/export/merged`, `/api/export/export/base`, `/api/export/export/lora` |

Unsloth’s official guide states that external clients authenticate using `Authorization: Bearer sk-unsloth-…`. A key is created in **Unsloth avatar → Settings → API**, is displayed only once, and can later be revoked.[1] Studio-internal routes use the username/password login flow and JWT access and refresh tokens.

## Desktop application features

The **Overview** tab runs public connection checks and read-only feature probes, showing HTTP status, latency, and a bounded response preview. The **Endpoint Explorer** reads `/openapi.json`, displays the exact operations exposed by the installed version, filters by path, summary, or tag, and prepares requests by double-click. Non-GET operations always require confirmation before execution. The **Chat Demo** lists models from `/v1/models` and submits an OpenAI-compatible request with model, system prompt, temperature, and maximum-token controls. The **Capability Brief** tab embeds a concise local reference and links to the official documentation.

No credential is written to a configuration file, report, or log. The application may read optional environment variables—`UNSLOTH_BASE_URL`, `UNSLOTH_USERNAME`, and `UNSLOTH_API_KEY`—but it does not create or modify them.

## Architecture choice

| Approach | Tradeoffs | Cost | Setup complexity |
|---|---|---:|---:|
| **Python 3.12 + Tkinter, selected** | Already installed; no third-party runtime or package restore; easiest to inspect and adapt; native-enough Windows interface rather than deep WinUI integration. | Zero | Low |
| **.NET 8 desktop client** | Strong Windows-native tooling and packaging, but the attached shell’s NuGet restore path was unreliable during this build and added unnecessary build overhead for a standard HTTP client. | Zero | Moderate |

Because the requested tool is a local, deterministic API client rather than a persistent background service, the dependency-free Python implementation is the lowest-risk route. It can be launched directly from `C:\m\unsloc\Launch Unsloc API Lab.cmd`.

## Validation performed

| Test | Result |
|---|---|
| Python syntax compilation | Passed for the application, client, tools, scripts, and tests. |
| Automated API client suite | **7 of 7 tests passed**, covering public health, auth status, rejected unauthenticated access, login, model discovery, schema parsing, read-only feature probes, chat extraction, and error formatting. |
| GUI construction smoke test | Passed; the main window and all four feature tabs constructed successfully under a virtual display. |
| End-to-end demo against controlled API | Passed; health, auth, schema, login, four read-only probes, model discovery, sanitized report output, and chat were exercised.[5] |
| Live local service probe | Passed for health, auth status, schema discovery, and login; protected routes correctly reported the outstanding first-password-change requirement.[4] |

## Recommended first live run

Open Unsloth Studio and complete its initial password change. Load a small GGUF model that fits the MX550/system-memory configuration, send one message in Studio to confirm it is ready, then create an `sk-unsloth-…` key under **Settings → API**.[1] Launch **Unsloc API Lab**, keep the default base URL, paste the API key, select **Run feature test**, load the model list, and send the included chat prompt.

The application defaults to loopback-only access. This is safer than binding to `0.0.0.0`, especially when server-side code or terminal tools are enabled. Unsloth’s current documentation explicitly changes the default tool policy for non-loopback binding because a leaked key on a network-exposed server could permit arbitrary code execution on the host.[1]

## References

[1]: https://unsloth.ai/docs/basics/api "How to use Unsloth as an API endpoint"
[2]: https://unsloth.ai/docs/new/studio "Introducing Unsloth Studio"
[3]: artifacts/live-openapi-endpoints.csv "Live OpenAPI endpoint inventory from the attached computer"
[4]: artifacts/live-auth-test-results.json "Live authentication and protected-route probe results"
[5]: artifacts/mock-cli-test.json "Successful end-to-end mock integration report"
