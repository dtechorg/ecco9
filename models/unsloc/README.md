# Unsloc API Lab

**Unsloc API Lab** is a dependency-free Windows desktop client and demonstration toolkit for the local **Unsloth Studio** API. It was built directly in `C:\m\unsloc` on the attached computer and defaults to the installed service at `http://127.0.0.1:8888`.

The application provides a connection dashboard, read-only feature probes, live OpenAPI endpoint discovery, an endpoint request composer, loaded-model discovery, and an OpenAI-compatible chat demonstration. The accompanying Python and PowerShell scripts show the same API workflow in code.

## Quick start

Before the first authenticated request, complete Unsloth Studio’s initial password change. The live installation currently reports `requires_password_change: true`; login succeeds, but protected routes return HTTP 403 until that setup step is finished.[3]

| Step | Action |
|---:|---|
| 1 | Start Unsloth Studio. If necessary, run `unsloth studio -H 127.0.0.1 -p 8888`. |
| 2 | Open Studio and complete the first password change. |
| 3 | Load a model and send one message in Studio to confirm the model is ready. |
| 4 | In Studio, open **Unsloth avatar → Settings → API**, create a key, and copy the one-time `sk-unsloth-…` value.[1] |
| 5 | Double-click **`Launch Unsloc API Lab.cmd`**. Keep the default URL, paste the API key, and select **Run feature test**. |
| 6 | Open **Chat Demo**, select **Load models**, choose the discovered model, and send the sample prompt. |

> The application keeps passwords and bearer keys **only in memory**. It does not write credentials to logs, configuration files, or test reports.

## Desktop features

| Tab | Purpose |
|---|---|
| **Overview** | Tests `/api/health`, authentication status, schema access, inference status, loaded models, training hardware, and local datasets. It displays status codes, latency, and bounded response previews. |
| **Endpoint Explorer** | Reads `/openapi.json` from the currently installed service, filters operations by text or tag, and prepares requests by double-click. Non-GET calls require explicit confirmation. |
| **Chat Demo** | Uses `GET /v1/models` and `POST /v1/chat/completions` with model, system prompt, temperature, and maximum-token controls. |
| **Capability Brief** | Summarizes model, data, training, export, observability, API, and security capabilities with official references. |

The live backend exposed **424 OpenAPI operations** when inspected. Because the app discovers this schema at runtime, it adapts to changes in the installed version rather than shipping a fixed endpoint catalogue.[2]

## Command-line demo

The portable Python script uses only the standard library:

```powershell
cd C:\m\unsloc
python .\demo_unsloc_api.py --base-url http://127.0.0.1:8888 --skip-chat
```

To authenticate interactively with the Studio account:

```powershell
python .\demo_unsloc_api.py `
  --base-url http://127.0.0.1:8888 `
  --username unsloth `
  --prompt-password `
  --skip-chat `
  --output .\artifacts\live-script-test.json
```

To use an external API key without placing it in command history, set it only for the current PowerShell process:

```powershell
$env:UNSLOTH_API_KEY = Read-Host "Unsloth API key"
python .\demo_unsloc_api.py `
  --base-url http://127.0.0.1:8888 `
  --model "YOUR-MODEL-ID" `
  --prompt "Give a concise API readiness summary." `
  --output .\artifacts\chat-demo.json
Remove-Item Env:UNSLOTH_API_KEY
```

The equivalent PowerShell implementation is `demo-unsloc-api.ps1`:

```powershell
.\demo-unsloc-api.ps1 -BaseUrl http://127.0.0.1:8888 -SkipChat
```

The scripts test health, authentication state, the live schema, inference status, model discovery, hardware, and datasets. If a usable bearer credential and model are available, they also call `POST /v1/chat/completions`. Reports omit passwords, access tokens, refresh tokens, and API keys.

## Minimal raw HTTP examples

Unsloth’s current external API accepts both OpenAI-compatible and Anthropic-compatible requests on the same service port. The documented primary routes are `POST /v1/chat/completions`, `POST /v1/responses`, `POST /v1/messages`, and `GET /v1/models`.[1]

```powershell
$base = "http://127.0.0.1:8888"
$key = Read-Host "sk-unsloth key"
$headers = @{ Authorization = "Bearer $key" }

Invoke-RestMethod "$base/v1/models" -Headers $headers
```

```powershell
$body = @{
  model = "YOUR-MODEL-ID"
  messages = @(
    @{ role = "system"; content = "You are concise." },
    @{ role = "user"; content = "Explain local inference in three points." }
  )
  temperature = 0.2
  max_tokens = 256
  stream = $false
} | ConvertTo-Json -Depth 10

Invoke-RestMethod "$base/v1/chat/completions" `
  -Method Post `
  -Headers $headers `
  -ContentType "application/json" `
  -Body $body
```

For Unsloth’s built-in server-side tools, the API guide documents fields such as `enable_tools`, `enabled_tools`, and `session_id`. Tool exposure should remain disabled on non-loopback interfaces unless the host and network are deliberately secured.[1]

## Test suite

Run the complete local validation from Windows:

```powershell
cd C:\m\unsloc
.\Run Tests.cmd
```

The release validation completed successfully with **7 of 7 client tests**, a GUI-construction smoke test, and an end-to-end command-line run against the bundled controlled API fixture. The controlled fixture validates request and response handling without downloading a model or altering Studio state. The real-service probe separately confirmed health, authentication status, OpenAPI discovery, and the expected first-password-change gate.[3] [4]

| Validation area | Coverage |
|---|---|
| Syntax | Compiles the application, reusable client, scripts, test fixture, and tests. |
| Authentication | Missing-token rejection, login, bearer-token use, and first-run state handling. |
| Discovery | Live OpenAPI operation parsing and tag/path metadata. |
| Read-only routes | Health, inference status, model list, hardware, and datasets. |
| Inference | OpenAI-compatible chat request construction and assistant-content extraction. |
| Desktop | Main window and all four feature tabs construct successfully. |
| Reporting | Sanitized JSON artifacts are produced without secrets. |

## Environment variables

The desktop app and Python script recognize the following optional variables:

| Variable | Meaning |
|---|---|
| `UNSLOTH_BASE_URL` | Service base URL; defaults to `http://127.0.0.1:8888`. |
| `UNSLOC_BASE_URL` | Alternate spelling accepted for convenience. |
| `UNSLOTH_USERNAME` | Studio username; defaults to `unsloth`. |
| `UNSLOTH_API_KEY` | External `sk-unsloth-…` bearer key. Prefer a process-scoped value and remove it after use. |

## Project layout

| Path | Contents |
|---|---|
| `Launch Unsloc API Lab.cmd` | One-click Windows launcher. |
| `unsloc_desktop.pyw` | Desktop entry point. |
| `unsloc_demo/app.py` | Tkinter desktop UI. |
| `unsloc_demo/client.py` | Reusable standard-library API client. |
| `demo_unsloc_api.py` | Cross-platform command-line demonstration. |
| `demo-unsloc-api.ps1` | PowerShell demonstration. |
| `Run Tests.cmd` | Windows validation runner. |
| `tests/test_client.py` | Automated client and mock-integration tests. |
| `tools/mock_unsloc_server.py` | Controlled local test fixture; not used by the production desktop client. |
| `tools/gui_smoke_test.py` | Desktop widget-construction test. |
| `CAPABILITY_BRIEF.md` | Concise capability and validation brief. |
| `artifacts/` | Sanitized live and controlled-test evidence. |

## Troubleshooting

| Symptom | Explanation and action |
|---|---|
| **Connection refused** | Start Studio and verify the port. The installed service was detected on `127.0.0.1:8888`. |
| **HTTP 401** | The bearer header is missing or the `sk-unsloth-…` key is invalid or revoked. Create another key under **Settings → API**.[1] |
| **HTTP 403: Password change required** | Complete the first password change in Studio. This is the current state of the attached installation.[3] |
| **No models returned** | Load a model in Studio and test it there before calling the API.[1] |
| **Chat is slow or fails** | Use a smaller quantized model, lower context, and conservative maximum-token settings. The MX550 has limited dedicated VRAM, so CPU/system-memory offload may be necessary. |
| **Tool calls do not execute** | The selected model must support tool calling, and built-in tools require `enable_tools: true` plus the desired `enabled_tools` list.[1] |
| **Running over LAN** | Prefer loopback. Binding to `0.0.0.0` broadens access; Unsloth disables server-side tools by default on non-loopback bindings because of the host-execution risk.[1] |

## Implementation choice

| Approach | Tradeoffs | Cost | Setup complexity |
|---|---|---:|---:|
| **Python 3.12 + Tkinter** | Selected because Python 3.12 is installed and the entire solution runs without package restore or additional libraries. | Zero | Low |
| **.NET 8 desktop UI** | More Windows-specific packaging options, but unnecessary build and restore overhead for this deterministic local API client. | Zero | Moderate |

## References

[1]: https://unsloth.ai/docs/basics/api "How to use Unsloth as an API endpoint"
[2]: artifacts/live-openapi-endpoints.csv "Live OpenAPI endpoint inventory from the attached computer"
[3]: artifacts/live-auth-test-results.json "Live authentication and protected-route probe results"
[4]: artifacts/mock-cli-test.json "Successful controlled API integration report"
