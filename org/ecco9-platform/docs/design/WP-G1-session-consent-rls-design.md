# WP-G1 Design: Consented Session Contract, Postgres Ledger Foundation, and Deny-by-Default Tenant RLS

- **Work Package:** `WP-G1` (`introspection-governance-engineer` / verified by `verification-rollback-reviewer`)
- **Depends On:** `WP-G0` (`dtechorg/ecco9@0b80d438ede0a486c6d0097bd74978498f160c59`, `ADR-001-governed-runtime-tools.md`)
- **Status:** `migrations_and_rls_initialized_runtime_not_implemented`
- **Effect Ceiling:** `read_only` (`authority: none` for design/migration artifacts)

---

## 1. Objective and Trust Boundaries

`WP-G1` establishes the PostgreSQL persistence and Row-Level Security (RLS) boundary for VS-01 governed runtime tools inside a dedicated `ecco9_tools` schema. All session, consent, operation, append-only event, inbox/outbox, invocation-fence, encrypted artifact metadata, redacted receipt, and encrypted checkpoint metadata tables live inside `ecco9_tools` and are isolated from any legacy root tables.

Server-generated fields (`session_id`, opaque `tenant_ref` and `subject_ref`, `policy_digest`, `descriptor_digest`, timestamps, `state_version`, and event sequences) are never accepted from caller payloads. Every caller-facing request must be authenticated at `org/ecco9-gateway` and resolved to server-side opaque references before a transaction begins.

---

## 2. Role Separation and Least-Privilege Access Model

No broad access is granted to `PUBLIC`, `anon`, or general `authenticated` database roles. `0002_ecco9_tools_rls_and_guards.sql` revokes all privileges from `PUBLIC` on the `ecco9_tools` schema, tables, sequences, and functions, and defines three non-superuser, `NOBYPASSRLS` application roles:

| Database Role | Intended Component | Allowed Operations | Explicit Restrictions |
| --- | --- | --- | --- |
| `ecco9_runtime_tools_worker` | `org/ecco9-runtime-tools` admission & worker | Tenant-scoped `SELECT`/`INSERT`/`UPDATE` on `consents`, `sessions`, `operations`, `inbox`, `outbox`, `invocation_fence`, `receipts`, `checkpoints`; append-only `SELECT`/`INSERT` on `operation_events`; metadata `SELECT`/`INSERT` on `artifacts`. | `NOBYPASSRLS`; cannot `UPDATE`/`DELETE` `operation_events`; cannot `DELETE` ledger rows; cannot bypass `effect_ceiling = 'read_only'`. |
| `ecco9_artifact_store` | Encrypted artifact & checkpoint blob service | Tenant-scoped `SELECT`/`INSERT`/`UPDATE` (disposition only) on `artifacts` and `checkpoints`. | `NOBYPASSRLS`; no write access to `consents`, `sessions`, `operations`, `operation_events`, or `receipts`. |
| `ecco9_redacted_verifier` | Independent `VS01` verifier & compliance reader | Tenant-scoped `SELECT` only on `sessions`, `operations`, `operation_events`, `receipts`, and `checkpoints`. | `NOBYPASSRLS`; strictly read-only; no access to raw encrypted payload storage or consent mutation functions. |

---

## 3. Fail-Closed RLS Policy Design

Every table in `ecco9_tools` enforces both `ENABLE ROW LEVEL SECURITY` and `FORCE ROW LEVEL SECURITY` so even table owners operating under application roles cannot silently bypass tenant predicates.

### 3.1 Server-Resolved Transaction GUC Context

Before executing any tenant-scoped query or RPC, the trusted server layer sets transaction-local PostgreSQL configuration parameters inside the transaction (`SET LOCAL`):

```sql
SET LOCAL app.tenant_ref = 'tenant:<opaque-ref>';
SET LOCAL app.subject_ref = 'subject:<opaque-ref>';
```

All RLS predicates evaluate:

```sql
tenant_ref = NULLIF(current_setting('app.tenant_ref', true), '')
```

When `app.tenant_ref` is unset or empty, `NULLIF(..., '')` returns `NULL`, and `tenant_ref = NULL` evaluates to `UNKNOWN` (falsy in RLS). Consequently, any query lacking an explicit server-resolved tenant context fails closed and returns zero rows on `SELECT` and rejects writes on `INSERT`/`UPDATE`.

### 3.2 Structural Tenant Binding and Forbidden Patterns

1. **Zero permissive policies:** `USING (true)` and `WITH CHECK (true)` are forbidden across all migrations and statically rejected by `org/ecco9-platform/ci/check_vs01_g1_g2_contracts.py`.
2. **Composite cross-tenant foreign keys:** Every child table (`sessions`, `operations`, `operation_events`, `outbox`, `invocation_fence`, `artifacts`, `receipts`, `checkpoints`) includes `tenant_ref` in its composite foreign key referencing its parent table. Cross-tenant linking is structurally impossible even before RLS evaluates.
3. **Fixed `search_path`:** Every trigger and helper function explicitly declares `SET search_path = pg_catalog, ecco9_tools` to prevent search-path hijacking.

---

## 4. Session Lifecycle, Consent Verification, and Withdrawal-Wins-Race

Sessions follow a strict state machine enforced by PostgreSQL enums, check constraints, and the `enforce_session_invariants()` trigger:

```text
DRAFT -> AWAITING_CONSENT -> PREPARED -> EXPLORING -> VERIFYING -> CLOSING -> CLOSED
                                   |                |
                                   +-- withdrawal --+--> PAUSED_WITHDRAWN -> DISPOSED_WITHDRAWN
```

The database enforces five hard invariants on `ecco9_tools.sessions`:

1. **Immutable read-only ceiling:** `effect_ceiling` has type `ecco9_tools.effect_ceiling_enum` containing only `'read_only'`, backed by a `CHECK (effect_ceiling = 'read_only')` constraint and trigger guard.
2. **Exact purpose binding:** `purpose` is constrained to `'vs01_readonly_reflection'`, and the composite foreign key `(consent_id, tenant_ref, subject_ref, purpose)` guarantees the referenced consent belongs to the same tenant, same subject, and same purpose.
3. **Monotonic optimistic concurrency:** Every `UPDATE` on `sessions` must increment `state_version` by exactly `1` (`NEW.state_version = OLD.state_version + 1`), preventing silent lost updates during concurrent admission/withdrawal races.
4. **Sticky withdrawal and terminal closure:** Once a session enters `PAUSED_WITHDRAWN`, `DISPOSED_WITHDRAWN`, or `CLOSED`, the trigger rejects any transition back to `DRAFT`, `AWAITING_CONSENT`, `PREPARED`, `EXPLORING`, `VERIFYING`, or `CLOSING`.
5. **Pre-admission / pre-spawn helper:** `ecco9_tools.assert_session_admissible(p_session_id uuid)` verifies inside the caller's transaction that `app.tenant_ref` matches, the session is in `PREPARED` (or `EXPLORING` when rechecking before spawn), `withdrawn_at IS NULL`, the linked consent row is active (`withdrawn_at IS NULL` and `expires_at > now()`), and `effect_ceiling = 'read_only'`.

---

## 5. Append-Only Ledger and Data-Minimization Guarantees

`ecco9_tools.operation_events` has no columns for raw request text, narrative focus content, model prompts, tool stdout/stderr, or raw subject identifiers. An explicit `BEFORE UPDATE OR DELETE` trigger (`prevent_event_mutation()`) raises an exception on any attempted edit or deletion, guaranteeing append-only provenance alongside unique `(operation_id, sequence)` ordering and `prior_event_hash`/`event_hash` chaining. Encrypted artifact payloads reside outside the ledger; `ecco9_tools.artifacts` stores only opaque references, `key_ref_class` (never key material or KMS paths), ciphertext SHA-256 digests, byte sizes, and retention/disposition metadata.

---

## 6. Verification Matrix (Mapped to `VS01-01` and CI)

| Check | Enforcement Layer | Expected Outcome |
| --- | --- | --- |
| Every `ecco9_tools.*` table has `ENABLE` + `FORCE ROW LEVEL SECURITY` | Static linter (`check_vs01_g1_g2_contracts.py`) + PostgreSQL CI | Pass; missing RLS fails CI |
| Zero `USING (true)` / `WITH CHECK (true)` policies | Static linter + negative `--self-test` | Synthetic permissive policy rejected |
| Unset `app.tenant_ref` returns zero rows and rejects writes | Live PostgreSQL test (`verify_rls_isolation.sql`) | Fail-closed empty set / RLS violation |
| Tenant B cannot read or modify Tenant A sessions, consents, or receipts | Live PostgreSQL test (`verify_rls_isolation.sql`) | 0 rows visible; cross-tenant insert rejected |
| Withdrawn session cannot re-enter `PREPARED` or pass `assert_session_admissible` | Live PostgreSQL trigger + RPC test | Exception raised (`CONSENT_WITHDRAWN`) |
| `operation_events` rejects `UPDATE` and `DELETE` | Live PostgreSQL trigger test | Exception raised (`operation_events is append-only`) |
