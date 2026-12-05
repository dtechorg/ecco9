-- WP-G1 Migration 0002: Deny-by-Default Tenant RLS, Least-Privilege Roles, and Immutability Guards
-- Hard invariants:
--   1. REVOKE ALL from PUBLIC on schema, tables, and functions.
--   2. ENABLE + FORCE ROW LEVEL SECURITY on all 10 ecco9_tools tables.
--   3. ZERO permissive USING (true) or WITH CHECK (true) policies.
--   4. Unset app.tenant_ref fails closed (returns 0 rows / denies writes).
--   5. Fixed search_path on every trigger and RPC function.

BEGIN;

-- 1. Least-privilege non-superuser, NOBYPASSRLS roles
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ecco9_runtime_tools_worker') THEN
    CREATE ROLE ecco9_runtime_tools_worker NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ecco9_artifact_store') THEN
    CREATE ROLE ecco9_artifact_store NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ecco9_redacted_verifier') THEN
    CREATE ROLE ecco9_redacted_verifier NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
  END IF;
END $$;

-- 2. Deny by default for PUBLIC
REVOKE ALL ON SCHEMA ecco9_tools FROM PUBLIC;
REVOKE ALL ON ALL TABLES IN SCHEMA ecco9_tools FROM PUBLIC;
REVOKE ALL ON ALL FUNCTIONS IN SCHEMA ecco9_tools FROM PUBLIC;

-- Scoped grants per separated role
GRANT USAGE ON SCHEMA ecco9_tools TO
  ecco9_runtime_tools_worker,
  ecco9_artifact_store,
  ecco9_redacted_verifier;

GRANT SELECT, INSERT, UPDATE ON
  ecco9_tools.consents,
  ecco9_tools.sessions,
  ecco9_tools.operations,
  ecco9_tools.inbox,
  ecco9_tools.outbox,
  ecco9_tools.invocation_fence,
  ecco9_tools.receipts,
  ecco9_tools.checkpoints
  TO ecco9_runtime_tools_worker;

-- Append-only: no UPDATE or DELETE on operation_events
GRANT SELECT, INSERT ON ecco9_tools.operation_events TO ecco9_runtime_tools_worker;
GRANT SELECT, INSERT ON ecco9_tools.artifacts TO ecco9_runtime_tools_worker;

-- Artifact store: encrypted blob metadata and checkpoint disposition only
GRANT SELECT, INSERT, UPDATE ON
  ecco9_tools.artifacts,
  ecco9_tools.checkpoints
  TO ecco9_artifact_store;

-- Independent verifier: read-only redacted surfaces only
GRANT SELECT ON
  ecco9_tools.sessions,
  ecco9_tools.operations,
  ecco9_tools.operation_events,
  ecco9_tools.receipts,
  ecco9_tools.checkpoints
  TO ecco9_redacted_verifier;

-- 3. Enable AND Force Row-Level Security on all 10 tables
ALTER TABLE ecco9_tools.consents         ENABLE ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.consents         FORCE  ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.sessions         ENABLE ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.sessions         FORCE  ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.operations       ENABLE ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.operations       FORCE  ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.operation_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.operation_events FORCE  ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.inbox            ENABLE ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.inbox            FORCE  ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.outbox           ENABLE ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.outbox           FORCE  ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.invocation_fence ENABLE ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.invocation_fence FORCE  ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.artifacts        ENABLE ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.artifacts        FORCE  ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.checkpoints      ENABLE ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.checkpoints      FORCE  ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.receipts         ENABLE ROW LEVEL SECURITY;
ALTER TABLE ecco9_tools.receipts         FORCE  ROW LEVEL SECURITY;

-- 4. Fail-closed tenant isolation policies (no USING (true) anywhere)
DROP POLICY IF EXISTS consents_tenant_isolation ON ecco9_tools.consents;
CREATE POLICY consents_tenant_isolation ON ecco9_tools.consents
  FOR ALL
  TO ecco9_runtime_tools_worker
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''))
  WITH CHECK (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS sessions_tenant_isolation ON ecco9_tools.sessions;
CREATE POLICY sessions_tenant_isolation ON ecco9_tools.sessions
  FOR ALL
  TO ecco9_runtime_tools_worker
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''))
  WITH CHECK (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS sessions_verifier_read ON ecco9_tools.sessions;
CREATE POLICY sessions_verifier_read ON ecco9_tools.sessions
  FOR SELECT
  TO ecco9_redacted_verifier
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS operations_tenant_isolation ON ecco9_tools.operations;
CREATE POLICY operations_tenant_isolation ON ecco9_tools.operations
  FOR ALL
  TO ecco9_runtime_tools_worker
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''))
  WITH CHECK (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS operations_verifier_read ON ecco9_tools.operations;
CREATE POLICY operations_verifier_read ON ecco9_tools.operations
  FOR SELECT
  TO ecco9_redacted_verifier
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS operation_events_tenant_read ON ecco9_tools.operation_events;
CREATE POLICY operation_events_tenant_read ON ecco9_tools.operation_events
  FOR SELECT
  TO ecco9_runtime_tools_worker, ecco9_redacted_verifier
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS operation_events_tenant_append ON ecco9_tools.operation_events;
CREATE POLICY operation_events_tenant_append ON ecco9_tools.operation_events
  FOR INSERT
  TO ecco9_runtime_tools_worker
  WITH CHECK (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS inbox_tenant_isolation ON ecco9_tools.inbox;
CREATE POLICY inbox_tenant_isolation ON ecco9_tools.inbox
  FOR ALL
  TO ecco9_runtime_tools_worker
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''))
  WITH CHECK (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS outbox_tenant_isolation ON ecco9_tools.outbox;
CREATE POLICY outbox_tenant_isolation ON ecco9_tools.outbox
  FOR ALL
  TO ecco9_runtime_tools_worker
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''))
  WITH CHECK (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS invocation_fence_tenant_isolation ON ecco9_tools.invocation_fence;
CREATE POLICY invocation_fence_tenant_isolation ON ecco9_tools.invocation_fence
  FOR ALL
  TO ecco9_runtime_tools_worker
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''))
  WITH CHECK (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS artifacts_tenant_isolation ON ecco9_tools.artifacts;
CREATE POLICY artifacts_tenant_isolation ON ecco9_tools.artifacts
  FOR ALL
  TO ecco9_runtime_tools_worker, ecco9_artifact_store
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''))
  WITH CHECK (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS checkpoints_tenant_isolation ON ecco9_tools.checkpoints;
CREATE POLICY checkpoints_tenant_isolation ON ecco9_tools.checkpoints
  FOR ALL
  TO ecco9_runtime_tools_worker, ecco9_artifact_store
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''))
  WITH CHECK (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS checkpoints_verifier_read ON ecco9_tools.checkpoints;
CREATE POLICY checkpoints_verifier_read ON ecco9_tools.checkpoints
  FOR SELECT
  TO ecco9_redacted_verifier
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS receipts_tenant_isolation ON ecco9_tools.receipts;
CREATE POLICY receipts_tenant_isolation ON ecco9_tools.receipts
  FOR ALL
  TO ecco9_runtime_tools_worker
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''))
  WITH CHECK (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

DROP POLICY IF EXISTS receipts_verifier_read ON ecco9_tools.receipts;
CREATE POLICY receipts_verifier_read ON ecco9_tools.receipts
  FOR SELECT
  TO ecco9_redacted_verifier
  USING (tenant_ref = NULLIF(current_setting('app.tenant_ref', true), ''));

-- 5. Append-only immutability trigger on operation_events (fixed search_path)
CREATE OR REPLACE FUNCTION ecco9_tools.prevent_event_mutation()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = pg_catalog, ecco9_tools
AS $$
BEGIN
  RAISE EXCEPTION 'ecco9_tools.operation_events is append-only; % is forbidden', TG_OP
    USING ERRCODE = '55000';
END;
$$;

DROP TRIGGER IF EXISTS trg_operation_events_append_only ON ecco9_tools.operation_events;
CREATE TRIGGER trg_operation_events_append_only
  BEFORE UPDATE OR DELETE ON ecco9_tools.operation_events
  FOR EACH ROW
  EXECUTE FUNCTION ecco9_tools.prevent_event_mutation();

-- 6. Session lifecycle, optimistic concurrency, and sticky withdrawal guard
CREATE OR REPLACE FUNCTION ecco9_tools.enforce_session_invariants()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = pg_catalog, ecco9_tools
AS $$
BEGIN
  IF NEW.effect_ceiling <> 'read_only' THEN
    RAISE EXCEPTION 'effect_ceiling must remain read_only'
      USING ERRCODE = '22023';
  END IF;

  IF NEW.tenant_ref <> OLD.tenant_ref OR NEW.subject_ref <> OLD.subject_ref OR NEW.purpose <> OLD.purpose THEN
    RAISE EXCEPTION 'session identity/purpose bindings are immutable'
      USING ERRCODE = '22023';
  END IF;

  IF NEW.state_version <> OLD.state_version + 1 THEN
    RAISE EXCEPTION 'optimistic concurrency violation: expected state_version %, got %',
      OLD.state_version + 1, NEW.state_version
      USING ERRCODE = '40001';
  END IF;

  IF OLD.state IN ('PAUSED_WITHDRAWN', 'DISPOSED_WITHDRAWN', 'CLOSED') THEN
    IF NOT (OLD.state = 'PAUSED_WITHDRAWN' AND NEW.state = 'DISPOSED_WITHDRAWN') THEN
      RAISE EXCEPTION 'terminal or withdrawn session (%) cannot transition to %',
        OLD.state, NEW.state
        USING ERRCODE = '22023';
    END IF;
  END IF;

  IF OLD.withdrawn_at IS NOT NULL AND NEW.withdrawn_at IS NULL THEN
    RAISE EXCEPTION 'consent withdrawal is sticky and cannot be cleared'
      USING ERRCODE = '22023';
  END IF;

  NEW.updated_at := now();
  RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_sessions_invariants ON ecco9_tools.sessions;
CREATE TRIGGER trg_sessions_invariants
  BEFORE UPDATE ON ecco9_tools.sessions
  FOR EACH ROW
  EXECUTE FUNCTION ecco9_tools.enforce_session_invariants();

-- 6b. Operation immutability, optimistic concurrency, and sticky terminal states
CREATE OR REPLACE FUNCTION ecco9_tools.enforce_operation_invariants()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = pg_catalog, ecco9_tools
AS $$
BEGIN
  IF NEW.session_id <> OLD.session_id
     OR NEW.tenant_ref <> OLD.tenant_ref
     OR NEW.subject_ref <> OLD.subject_ref
     OR NEW.idempotency_key <> OLD.idempotency_key
     OR NEW.descriptor_id <> OLD.descriptor_id
     OR NEW.descriptor_digest <> OLD.descriptor_digest
     OR NEW.fixture_digest <> OLD.fixture_digest
     OR NEW.policy_digest <> OLD.policy_digest
     OR NEW.release_manifest_digest <> OLD.release_manifest_digest
     OR NEW.focus_artifact_ref <> OLD.focus_artifact_ref
     OR NEW.lookup_key <> OLD.lookup_key THEN
    RAISE EXCEPTION 'operation identity, selector, and digest bindings are immutable'
      USING ERRCODE = '22023';
  END IF;

  IF NEW.state_version <> OLD.state_version + 1 THEN
    RAISE EXCEPTION 'operation optimistic concurrency violation: expected state_version %, got %',
      OLD.state_version + 1, NEW.state_version
      USING ERRCODE = '40001';
  END IF;

  IF OLD.state IN ('CLOSED', 'FAILED', 'CANCELLED', 'WITHHELD') THEN
    RAISE EXCEPTION 'terminal operation state (%) cannot transition to %',
      OLD.state, NEW.state
      USING ERRCODE = '22023';
  END IF;

  NEW.updated_at := now();
  RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_operations_invariants ON ecco9_tools.operations;
CREATE TRIGGER trg_operations_invariants
  BEFORE UPDATE ON ecco9_tools.operations
  FOR EACH ROW
  EXECUTE FUNCTION ecco9_tools.enforce_operation_invariants();

-- 7. Fixed-search_path session admission check (server-resolved tenant GUC only)
CREATE OR REPLACE FUNCTION ecco9_tools.assert_session_admissible(p_session_id UUID)
RETURNS TABLE (
  session_id UUID,
  state_version BIGINT,
  policy_digest TEXT,
  descriptor_digest TEXT
)
LANGUAGE plpgsql
SET search_path = pg_catalog, ecco9_tools
AS $$
DECLARE
  v_tenant TEXT := NULLIF(current_setting('app.tenant_ref', true), '');
  v_rec RECORD;
BEGIN
  IF v_tenant IS NULL THEN
    RAISE EXCEPTION 'TENANT_DENIED: missing server-resolved tenant context'
      USING ERRCODE = '42501';
  END IF;

  SELECT s.session_id, s.state, s.state_version, s.effect_ceiling, s.withdrawn_at,
         s.policy_digest, s.descriptor_digest,
         c.withdrawn_at AS consent_withdrawn_at, c.expires_at AS consent_expires_at
    INTO v_rec
    FROM ecco9_tools.sessions s
    JOIN ecco9_tools.consents c
      ON c.consent_id = s.consent_id
     AND c.tenant_ref = s.tenant_ref
     AND c.subject_ref = s.subject_ref
     AND c.purpose = s.purpose
   WHERE s.session_id = p_session_id
     AND s.tenant_ref = v_tenant;

  IF NOT FOUND THEN
    RAISE EXCEPTION 'TENANT_DENIED: session unavailable in tenant context'
      USING ERRCODE = '42501';
  END IF;

  IF v_rec.withdrawn_at IS NOT NULL OR v_rec.consent_withdrawn_at IS NOT NULL THEN
    RAISE EXCEPTION 'CONSENT_WITHDRAWN: session or consent has been withdrawn'
      USING ERRCODE = '42501';
  END IF;

  IF v_rec.consent_expires_at <= now() THEN
    RAISE EXCEPTION 'CONSENT_REQUIRED: consent has expired'
      USING ERRCODE = '42501';
  END IF;

  IF v_rec.effect_ceiling <> 'read_only' THEN
    RAISE EXCEPTION 'EFFECT_CEILING_VIOLATION: non-read_only ceiling forbidden'
      USING ERRCODE = '42501';
  END IF;

  IF v_rec.state NOT IN ('PREPARED', 'EXPLORING') THEN
    RAISE EXCEPTION 'SESSION_STATE_DENIED: state % is not admissible', v_rec.state
      USING ERRCODE = '22023';
  END IF;

  RETURN QUERY SELECT v_rec.session_id, v_rec.state_version, v_rec.policy_digest, v_rec.descriptor_digest;
END;
$$;

GRANT EXECUTE ON FUNCTION ecco9_tools.assert_session_admissible(UUID)
  TO ecco9_runtime_tools_worker;

COMMIT;
