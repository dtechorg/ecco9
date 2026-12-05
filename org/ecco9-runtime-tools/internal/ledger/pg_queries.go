package ledger

// Parameterized PostgreSQL SQL templates aligned with
// org/ecco9-platform/db/migrations/vs01/{0001,0002}.
//
// Every transaction MUST begin with SQLSetLocalTenantContext using a server-resolved
// tenant_ref (never a caller-supplied body field) and call SQLAssertSessionAdmissible
// before admitting or reserving any operation.
const (
	SQLSetLocalTenantContext = `SELECT set_config('app.tenant_ref', $1, true);`

	SQLAssertSessionAdmissible = `
SELECT session_id, state_version, policy_digest, descriptor_digest
  FROM ecco9_tools.assert_session_admissible($1);`

	SQLInsertOperationIdempotent = `
INSERT INTO ecco9_tools.operations (
  operation_id, session_id, tenant_ref, subject_ref, idempotency_key,
  descriptor_id, descriptor_digest, fixture_digest, policy_digest,
  release_manifest_digest, focus_artifact_ref, lookup_key, state,
  correlation_id, causation_id
) VALUES (
  $1, $2, $3, $4, $5,
  'fixture.echo.lookup@v1', $6, $7, $8,
  $9, $10, $11, 'QUEUED',
  $12, $13
)
ON CONFLICT (tenant_ref, session_id, idempotency_key, descriptor_digest, policy_digest)
DO NOTHING
RETURNING operation_id, state, state_version;`

	SQLSelectOperationByIdempotency = `
SELECT operation_id, session_id, tenant_ref, subject_ref, idempotency_key,
       descriptor_id, descriptor_digest, fixture_digest, policy_digest,
       release_manifest_digest, focus_artifact_ref, lookup_key, state,
       COALESCE(terminal_outcome::text, ''), reason_code, correlation_id,
       causation_id, state_version, created_at, updated_at
  FROM ecco9_tools.operations
 WHERE tenant_ref = $1
   AND session_id = $2
   AND idempotency_key = $3
   AND descriptor_digest = $4
   AND policy_digest = $5;`

	SQLAppendOperationEvent = `
INSERT INTO ecco9_tools.operation_events (
  event_id, operation_id, tenant_ref, sequence, event_type, source,
  correlation_id, causation_id, prior_event_hash, event_hash,
  data_ref, data_hash, classification, retention_policy_ref, provenance
) VALUES (
  $1, $2, $3, $4, $5, $6,
  $7, $8, $9, $10,
  $11, $12, $13, $14, $15
);`

	SQLInsertOutbox = `
INSERT INTO ecco9_tools.outbox (
  outbox_id, tenant_ref, operation_id, event_id, topic, payload_digest
) VALUES ($1, $2, $3, $4, $5, $6);`

	SQLClaimUnpublishedOutbox = `
SELECT outbox_id, tenant_ref, operation_id, event_id, topic, payload_digest, created_at, attempt_count
  FROM ecco9_tools.outbox
 WHERE published_at IS NULL
 ORDER BY created_at ASC
 LIMIT $1
 FOR UPDATE SKIP LOCKED;`

	SQLMarkOutboxPublished = `
UPDATE ecco9_tools.outbox
   SET published_at = now(), attempt_count = attempt_count + 1
 WHERE outbox_id = $1 AND published_at IS NULL;`

	SQLInsertInboxIdempotent = `
INSERT INTO ecco9_tools.inbox (inbox_id, tenant_ref, source, event_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (tenant_ref, source, event_id) DO NOTHING
RETURNING inbox_id;`

	SQLReserveInvocationFence = `
INSERT INTO ecco9_tools.invocation_fence (
  invocation_key, tenant_ref, operation_id, state, host_attempt_count, fixture_logical_count
) VALUES ($1, $2, $3, 'reserved', 0, 0)
ON CONFLICT (tenant_ref, invocation_key) DO NOTHING
RETURNING invocation_key, state, host_attempt_count, fixture_logical_count;`
)
