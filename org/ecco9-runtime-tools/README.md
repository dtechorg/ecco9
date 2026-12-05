# ecco9-runtime-tools (`WP-G3` Scaffold)

Canonical `org/` service module for VS-01 governed runtime tools (`ADR-001-governed-runtime-tools.md`).

## Scope (`WP-G3`)

- **Durable operation ledger (`internal/ledger`):** Single-transaction admission, strict tenant/subject/consent/effect-ceiling verification, idempotent `(tenant_ref, session_id, idempotency_key, descriptor_digest, policy_digest)` deduplication, monotonic `state_version` transitions, and sticky terminal states.
- **Append-only redacted event lineage:** Strictly sequenced (`1..N`) SHA-256 hash-chained `ecco9.tools.v1.RedactedToolEvent` records with zero raw focus text, tool output, stderr, or raw identifiers.
- **Transactional inbox & outbox (`echo.tools.*`):** Unique `(tenant_ref, source, event_id)` ingress deduplication and transactional outbox relay constrained strictly to allowlisted `echo.tools.*` topics.
- **Invocation fence:** Logical `invocation_key` deduplication separating physical `host_attempts` from `logical_invocations` (`0` or `1`) across crash recovery.
- **PostgreSQL query templates (`internal/ledger/pg_queries.go`):** Parameterized SQL aligned with `org/ecco9-platform/db/migrations/vs01/{0001,0002}` enforcing `SET LOCAL app.tenant_ref` and `ecco9_tools.assert_session_admissible($1)`.

## Boundary Guarantees

- Zero imports from legacy root `github.com/EchoCog/echollama` (enforced by `org/ecco9-platform/ci/check_vs01_g0_boundary.py`).
- Fixed `read_only` effect ceiling and static `fixture.echo.lookup@v1` descriptor only.
- No subprocess spawn occurs during operation admission; MCP stdio host execution is deferred to `WP-G5`.
