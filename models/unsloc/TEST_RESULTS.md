# Unsloc API Lab Test Results

**Validation status:** Passed with one documented local configuration prerequisite.

## Automated release validation

| Test group | Result | Notes |
|---|---:|---|
| Python syntax compilation | Pass | `unsloc_demo`, `tools`, command-line scripts, and tests compiled without syntax errors. |
| API client test suite | **7/7 passed** | Completed in approximately 0.55 seconds. |
| GUI smoke test | Pass | Main window, Overview, Endpoint Explorer, Chat Demo, and Capability Brief constructed successfully. |
| Controlled command-line integration | Pass | Health, auth status, OpenAPI discovery, login, inference status, models, hardware, datasets, report output, and chat response extraction succeeded. |
| Live Unsloth public checks | Pass | `GET /api/health`, `GET /api/auth/status`, and `GET /openapi.json` were reachable on `127.0.0.1:8888`. |
| Live Unsloth login | Pass | The existing bootstrap credential produced a bearer access token; token values were not logged or retained. |
| Live protected feature checks | Expected gate | Returned HTTP 403 because the installation still requires the first password change. |

## Automated client coverage

The test suite verifies public health and authentication status, rejection of missing bearer credentials, successful login, model-list parsing, OpenAPI operation discovery, inference and dataset probes, chat-completion request and response handling, and JSON/error formatting. The controlled server is a test fixture only; the production desktop client always uses the URL entered by the user.

## Live API observations

| Observation | Value |
|---|---|
| Service title | Unsloth UI Backend |
| Service version | 2026.8.22 |
| OpenAPI version | 3.1.0 |
| Operations discovered | 424 |
| Local URL | `http://127.0.0.1:8888` |
| Authentication state | Initialized; initial password change outstanding |
| External API key state | No key was persisted or exposed during testing |

## Remaining prerequisite

Open Unsloth Studio and complete its first password change. Then load a model and create an `sk-unsloth-…` API key under **Settings → API**. This prerequisite was not modified automatically because changing a local administrator credential should remain an explicit user action.

## Evidence files

| File | Purpose |
|---|---|
| `artifacts/live-openapi-endpoints.csv` | Endpoint inventory extracted from the live local OpenAPI document. |
| `artifacts/live-auth-test-results.json` | Sanitized live read-only probe results. |
| `artifacts/mock-cli-test.json` | Successful controlled end-to-end command-line run. |
| `artifacts/release-cli-test.json` | Final cleaned-release command-line validation. |
