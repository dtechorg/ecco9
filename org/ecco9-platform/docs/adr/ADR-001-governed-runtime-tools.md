# ADR-001: Canonical `org/` Service Plane and Governed Runtime-Tools Boundary (VS-01 / WP-G0)

- **Status:** Accepted (Design Boundary Frozen; VS-01 Implementation `not_verified`)
- **Date:** 2026-12-05
- **Work Package:** `WP-G0` (`integration-director` / verified by `governance-reviewer`)
- **Governance Baseline:** `dtechorg/dtechorg-app@51b2a9e81269b69b9d5c2edd4bff7b96619cb6bc` (`VS01-A2A-REVIEW-2026-09-26`)
- **Repository Baseline:** `dtechorg/ecco9@04c5062b692bdd088b529844119b18b4da63d0a1`
- **Effect Ceiling:** `read_only` (`authority: none` for coordination/manifest artifacts)

---

## 1. Context

`dtechorg/ecco9` currently contains two distinct codebases:

1. **Legacy root runtime (`module github.com/EchoCog/echollama`):** Root packages (`server/`, `orchestration/`, `orchestrator/`, `tools/`, `core/`, `llm/`) include model-emitted tool-call parsing and compatibility inference servers. Because untrusted model outputs directly reach tool-parsing code in the root server, the root plane cannot act as a governed security authority for tenant-scoped, consented runtime tools.
2. **Canonical service plane (`org/ecco9-*`):** Twenty modular Go services and shared contracts under `org/` (`org/ecco9-proto`, `org/ecco9-sdk-go`, `org/ecco9-gateway`, `org/ecco9-eventmesh`, `org/ecco9-platform`, etc.) using the `github.com/dtechorg/ecco9-*` module namespace.

Before any VS-01 runtime-tools, session, ledger, or MCP host code (`WP-G1` through `WP-VS01`) is written, `WP-G0` must freeze the canonical product boundary, establish a reproducible release manifest, and enforce CI rejection of legacy authority imports and mutable artifact tags.

---

## 2. Decision

1. **`org/ecco9-*` is the sole canonical implementation plane** for governed runtime tools, sessions, durable operation/event provenance, and introspection controls:
   - Runtime-tools service & confined MCP host: **`org/ecco9-runtime-tools`** (new module introduced in `WP-G3` / `WP-G5`).
   - Versioned contracts: **`org/ecco9-proto/proto/ecco9/tools/v1/`** generated into **`org/ecco9-sdk-go/gen/`** (`WP-G2`).
   - Closed session gateway routes: **`org/ecco9-gateway`** (`WP-G4`).
   - Redacted event stream: dedicated `echo.tools.*` channel in **`org/ecco9-eventmesh`** (`WP-G3`) — raw `EventEnvelope.data`, `identity_id`, and free-form `subject` fields must not be reused unchanged for VS-01.
   - Governance manifests, ADRs, observability redaction, and boundary CI gates: **`org/ecco9-platform`**.
2. **Legacy root runtime (`github.com/EchoCog/echollama`) is compatibility/inference-only.** No governed service under `org/ecco9-runtime-tools` or VS-01 packages may import `github.com/EchoCog/echollama` (especially `/server`, `/orchestration`, `/orchestrator`, `/tools`, `/core`) as a registry, policy, session, operation, or effect authority.
3. **VS-01 scope and effect ceiling are strictly bounded to `read_only`:**
   - Exactly one static server-fixed descriptor: `fixture.echo.lookup@v1` over local `mcp_stdio` (`origin: server_fixed_test_fixture`, no network, no credentials, no caller- or model-selected executable).
   - Pinned MCP compatibility profile: **`2025-06-18` (`legacy_initialize_stdio`)** (`initialize -> notifications/initialized -> tools/list -> tools/call`). Modern MCP `2026-07-28` is stateless (requiring per-request `_meta` and `server/discover`); no generic or current-MCP compatibility claim is permitted until dual-era test vectors pass.
   - Honest idempotency: guarantee one accounted **logical** lookup/receipt lineage via fixture-side `invocation_key` deduplication rather than an unqualified exactly-once subprocess spawn claim.
   - Isolated restore: restore only from a `CLOSED`, hash-valid encrypted checkpoint into a newly created, inactive, same-tenant/same-subject/same-purpose session with active restore consent.
4. **Immutable release manifest (`org/ecco9-platform/manifests/vs01-release-manifest.v1.json`) and CI boundary gate (`org/ecco9-platform/ci/check_vs01_g0_boundary.py`):**
   - All contract, ADR, migration, policy, fixture, and test-suite references must use immutable 40-character Git SHAs or `sha256:<64-hex>` digests. Mutable tags (`:latest`, `:main`, `:dev`, `:edge`) are rejected by CI.
   - Design and manifest artifacts carry `authority: none`; they never authorize deployment, promotion, remote MCP, write effects, or GitHub dispatch.

---

## 3. Security Stop Conditions

Halt implementation or reject any candidate immediately if:

- Untrusted input (caller body, model output, MCP response, or A2A/KSM status) can choose a tool, executable, image, ref, repository, workflow, URL, shell, permission, secret, target, or environment.
- Raw narrative, `focus_ref` content, tool output, secrets, tokens, or raw subject/tenant identifiers enter logs, traces, metrics, event metadata, receipts, or A2A coordination messages.
- Any cross-tenant read, write, or checkpoint restore succeeds, or any RLS policy uses `USING (true)`.
- A subprocess spawns on invalid input (`spawn_count` must remain `0`) or runs with ambient credentials or network egress.
- Simulated or research-only cognitive proxies (`/ec9o`, `/echo-introspect`, membranes, geometry, endocrine) are presented as validated biological, clinical, moral, conscious, or autonomous authority.

---

## 4. Consequences

- **Positive:** Establishes a clean, auditable, CI-enforced boundary before `WP-G1`–`WP-VS01` code lands; prevents accidental coupling to the legacy root model-tool parser; pins immutable provenance from day one.
- **Constraints:** Adds mandatory CI checks (`vs01-g0-boundary-gate.yml`) that fail closed on legacy authority imports, digest drift, or mutable tags. Does **not** satisfy `WP-G1`–`WP-VS01` runtime requirements or control-plane promotion gates (`WP-CP0-OWNER` through `WP-CP3`).
