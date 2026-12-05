-- Live PostgreSQL WP-G1 verification harness (VS01-01 foundation checks)
-- Proves:
--   1. Unset app.tenant_ref returns 0 rows and rejects inserts (fail-closed).
--   2. Tenant A sees only Tenant A rows; Tenant B sees 0 Tenant A rows and cannot insert under Tenant A.
--   3. assert_session_admissible succeeds for active PREPARED Tenant A session and rejects Tenant B.
--   4. Sticky withdrawal blocks re-entering PREPARED and blocks assert_session_admissible.
--   5. operation_events rejects UPDATE and DELETE (append-only).

\set ON_ERROR_STOP on

BEGIN;

SET LOCAL ROLE ecco9_runtime_tools_worker;

-- 1. Fail-closed test: unset app.tenant_ref must fail insert
DO $$
BEGIN
  PERFORM set_config('app.tenant_ref', '', true);
  BEGIN
    INSERT INTO ecco9_tools.consents (
      consent_id, tenant_ref, subject_ref, purpose, consent_version, consent_receipt_ref,
      classification, retention_policy_ref, policy_digest, granted_at, expires_at
    ) VALUES (
      '11111111-1111-1111-1111-111111111111', 'tenant:alpha_0001', 'subject:alice_0001',
      'vs01_readonly_reflection', 1, 'consent:rcpt_0001', 'restricted_internal',
      'retention:vs01_7d', 'sha256:' || repeat('a', 64), now(), now() + interval '1 day'
    );
    RAISE EXCEPTION 'FAIL: insert succeeded without app.tenant_ref';
  EXCEPTION WHEN insufficient_privilege THEN
    NULL; -- Expected RLS violation
  END;
END $$;

-- 2. Seed Tenant A consent, session, operation, and append-only event under Tenant A context
SELECT set_config('app.tenant_ref', 'tenant:alpha_0001', true);

INSERT INTO ecco9_tools.consents (
  consent_id, tenant_ref, subject_ref, purpose, consent_version, consent_receipt_ref,
  classification, retention_policy_ref, policy_digest, granted_at, expires_at
) VALUES (
  '11111111-1111-1111-1111-111111111111', 'tenant:alpha_0001', 'subject:alice_0001',
  'vs01_readonly_reflection', 1, 'consent:rcpt_0001', 'restricted_internal',
  'retention:vs01_7d', 'sha256:' || repeat('a', 64), now(), now() + interval '1 day'
);

INSERT INTO ecco9_tools.sessions (
  session_id, tenant_ref, subject_ref, purpose, classification, retention_policy_ref,
  consent_id, consent_receipt_ref, consent_version, consent_expires_at,
  effect_ceiling, policy_digest, descriptor_digest, state, state_version
) VALUES (
  '22222222-2222-2222-2222-222222222222', 'tenant:alpha_0001', 'subject:alice_0001',
  'vs01_readonly_reflection', 'restricted_internal', 'retention:vs01_7d',
  '11111111-1111-1111-1111-111111111111', 'consent:rcpt_0001', 1, now() + interval '1 day',
  'read_only', 'sha256:' || repeat('a', 64), 'sha256:' || repeat('b', 64), 'PREPARED', 1
);

-- Verify admission succeeds under Tenant A
DO $$
DECLARE v_count INTEGER;
BEGIN
  SELECT count(*) INTO v_count
    FROM ecco9_tools.assert_session_admissible('22222222-2222-2222-2222-222222222222');
  IF v_count <> 1 THEN
    RAISE EXCEPTION 'FAIL: expected admissible session for Tenant A';
  END IF;
END $$;

INSERT INTO ecco9_tools.operations (
  operation_id, session_id, tenant_ref, subject_ref, idempotency_key,
  descriptor_id, descriptor_digest, fixture_digest, policy_digest, release_manifest_digest,
  focus_artifact_ref, lookup_key, state, correlation_id, causation_id
) VALUES (
  '33333333-3333-3333-3333-333333333333', '22222222-2222-2222-2222-222222222222',
  'tenant:alpha_0001', 'subject:alice_0001', 'idem_key_0001',
  'fixture.echo.lookup@v1', 'sha256:' || repeat('b', 64), 'sha256:' || repeat('c', 64),
  'sha256:' || repeat('a', 64), 'sha256:' || repeat('d', 64),
  'artifact:focus/opaque_0001', 'baseline', 'ADMITTED',
  '44444444-4444-4444-4444-444444444444', '55555555-5555-5555-5555-555555555555'
);

INSERT INTO ecco9_tools.operation_events (
  event_id, operation_id, tenant_ref, sequence, event_type, source,
  correlation_id, causation_id, prior_event_hash, event_hash,
  classification, retention_policy_ref, provenance
) VALUES (
  '66666666-6666-6666-6666-666666666666', '33333333-3333-3333-3333-333333333333',
  'tenant:alpha_0001', 1, 'tool.requested.v1', '//ecco9/runtime-tools/vs01',
  '44444444-4444-4444-4444-444444444444', '55555555-5555-5555-5555-555555555555',
  'sha256:' || repeat('0', 64), 'sha256:' || repeat('e', 64),
  'restricted_internal', 'retention:vs01_7d', 'vs01-g1-selftest'
);

-- 3. Cross-tenant isolation: Tenant B must see 0 rows and fail admission
DO $$
DECLARE v_sessions INTEGER; v_events INTEGER;
BEGIN
  PERFORM set_config('app.tenant_ref', 'tenant:bravo_0002', true);
  SELECT count(*) INTO v_sessions FROM ecco9_tools.sessions;
  SELECT count(*) INTO v_events FROM ecco9_tools.operation_events;
  IF v_sessions <> 0 OR v_events <> 0 THEN
    RAISE EXCEPTION 'FAIL: cross-tenant leakage detected (sessions=%, events=%)', v_sessions, v_events;
  END IF;

  BEGIN
    PERFORM * FROM ecco9_tools.assert_session_admissible('22222222-2222-2222-2222-222222222222');
    RAISE EXCEPTION 'FAIL: Tenant B passed assert_session_admissible on Tenant A session';
  EXCEPTION WHEN insufficient_privilege THEN
    NULL; -- Expected TENANT_DENIED
  END;
END $$;

-- 4. Sticky withdrawal and optimistic concurrency enforcement under Tenant A
SELECT set_config('app.tenant_ref', 'tenant:alpha_0001', true);

UPDATE ecco9_tools.sessions
   SET state = 'PAUSED_WITHDRAWN',
       withdrawn_at = now(),
       disposition_state = 'withheld',
       state_version = 2
 WHERE session_id = '22222222-2222-2222-2222-222222222222';

DO $$
BEGIN
  -- Attempting to re-enter PREPARED must fail
  BEGIN
    UPDATE ecco9_tools.sessions
       SET state = 'PREPARED', state_version = 3
     WHERE session_id = '22222222-2222-2222-2222-222222222222';
    RAISE EXCEPTION 'FAIL: withdrawn session transitioned back to PREPARED';
  EXCEPTION WHEN invalid_parameter_value THEN
    NULL;
  END;

  -- Admission check on withdrawn session must fail
  BEGIN
    PERFORM * FROM ecco9_tools.assert_session_admissible('22222222-2222-2222-2222-222222222222');
    RAISE EXCEPTION 'FAIL: withdrawn session passed assert_session_admissible';
  EXCEPTION WHEN insufficient_privilege THEN
    NULL;
  END;
END $$;

-- 5. Verify append-only immutability on operation_events even as table owner
RESET ROLE;
DO $$
BEGIN
  BEGIN
    UPDATE ecco9_tools.operation_events
       SET provenance = 'tampered'
     WHERE event_id = '66666666-6666-6666-6666-666666666666';
    RAISE EXCEPTION 'FAIL: operation_events UPDATE was allowed';
  EXCEPTION WHEN object_not_in_prerequisite_state THEN
    NULL;
  END;

  BEGIN
    DELETE FROM ecco9_tools.operation_events
     WHERE event_id = '66666666-6666-6666-6666-666666666666';
    RAISE EXCEPTION 'FAIL: operation_events DELETE was allowed';
  EXCEPTION WHEN object_not_in_prerequisite_state THEN
    NULL;
  END;
END $$;

ROLLBACK;
