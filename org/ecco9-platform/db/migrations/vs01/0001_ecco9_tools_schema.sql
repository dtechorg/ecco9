-- WP-G1 Migration 0001: Ecco9 Governed Runtime-Tools Schema Foundation (VS-01)
-- Governance baseline: ADR-001-governed-runtime-tools.md / VS01-A2A-REVIEW-2026-09-26
-- Scope: read_only governed introspection sessions, consents, durable operation ledger,
-- append-only redacted events, inbox/outbox, invocation fence, encrypted artifact metadata,
-- redacted receipts, and encrypted checkpoint manifests.

BEGIN;

CREATE SCHEMA IF NOT EXISTS ecco9_tools;

-- Closed enums for VS-01 (no permissive open text selectors)
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
                 WHERE n.nspname = 'ecco9_tools' AND t.typname = 'purpose_enum') THEN
    CREATE TYPE ecco9_tools.purpose_enum AS ENUM ('vs01_readonly_reflection');
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
                 WHERE n.nspname = 'ecco9_tools' AND t.typname = 'effect_ceiling_enum') THEN
    CREATE TYPE ecco9_tools.effect_ceiling_enum AS ENUM ('read_only');
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
                 WHERE n.nspname = 'ecco9_tools' AND t.typname = 'session_state_enum') THEN
    CREATE TYPE ecco9_tools.session_state_enum AS ENUM (
      'DRAFT',
      'AWAITING_CONSENT',
      'PREPARED',
      'EXPLORING',
      'VERIFYING',
      'CLOSING',
      'CLOSED',
      'PAUSED_WITHDRAWN',
      'DISPOSED_WITHDRAWN'
    );
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
                 WHERE n.nspname = 'ecco9_tools' AND t.typname = 'disposition_state_enum') THEN
    CREATE TYPE ecco9_tools.disposition_state_enum AS ENUM (
      'none',
      'pending_redaction_check',
      'withheld',
      'deleted_per_retention'
    );
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
                 WHERE n.nspname = 'ecco9_tools' AND t.typname = 'operation_state_enum') THEN
    CREATE TYPE ecco9_tools.operation_state_enum AS ENUM (
      'NEW',
      'ADMITTED',
      'QUEUED',
      'VALIDATED',
      'RESERVED',
      'RUNNING',
      'ARTIFACT_STAGED',
      'RECEIPTED',
      'CLOSED',
      'FAILED',
      'CANCELLED',
      'WITHHELD'
    );
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
                 WHERE n.nspname = 'ecco9_tools' AND t.typname = 'receipt_outcome_enum') THEN
    CREATE TYPE ecco9_tools.receipt_outcome_enum AS ENUM (
      'completed',
      'denied',
      'failed',
      'cancelled',
      'withheld'
    );
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
                 WHERE n.nspname = 'ecco9_tools' AND t.typname = 'invocation_fence_state_enum') THEN
    CREATE TYPE ecco9_tools.invocation_fence_state_enum AS ENUM (
      'reserved',
      'running',
      'terminal',
      'ambiguous'
    );
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
                 WHERE n.nspname = 'ecco9_tools' AND t.typname = 'checkpoint_kind_enum') THEN
    CREATE TYPE ecco9_tools.checkpoint_kind_enum AS ENUM (
      'baseline',
      'pre_invocation',
      'post_invocation',
      'closed'
    );
  END IF;
END $$;

-- 1. Consents (explicit, purpose-bound, versioned, revocable)
CREATE TABLE IF NOT EXISTS ecco9_tools.consents (
  consent_id            UUID PRIMARY KEY,
  tenant_ref            TEXT NOT NULL CHECK (tenant_ref ~ '^tenant:[a-zA-Z0-9_-]{8,128}$'),
  subject_ref           TEXT NOT NULL CHECK (subject_ref ~ '^subject:[a-zA-Z0-9_-]{8,128}$'),
  purpose               ecco9_tools.purpose_enum NOT NULL DEFAULT 'vs01_readonly_reflection',
  consent_version       INTEGER NOT NULL CHECK (consent_version >= 1),
  consent_receipt_ref   TEXT NOT NULL CHECK (consent_receipt_ref ~ '^consent:[a-zA-Z0-9_.:-]{8,128}$'),
  classification        TEXT NOT NULL CHECK (classification IN ('restricted_internal', 'confidential_session')),
  retention_policy_ref  TEXT NOT NULL CHECK (retention_policy_ref ~ '^retention:[a-zA-Z0-9_.-]{3,64}$'),
  policy_digest         TEXT NOT NULL CHECK (policy_digest ~ '^sha256:[0-9a-f]{64}$'),
  granted_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at            TIMESTAMPTZ NOT NULL,
  withdrawn_at          TIMESTAMPTZ,
  disposition_state     ecco9_tools.disposition_state_enum NOT NULL DEFAULT 'none',
  CHECK (expires_at > granted_at),
  UNIQUE (consent_id, tenant_ref, subject_ref, purpose)
);

-- 2. Governed Sessions (G1)
CREATE TABLE IF NOT EXISTS ecco9_tools.sessions (
  session_id                    UUID PRIMARY KEY,
  tenant_ref                    TEXT NOT NULL CHECK (tenant_ref ~ '^tenant:[a-zA-Z0-9_-]{8,128}$'),
  subject_ref                   TEXT NOT NULL CHECK (subject_ref ~ '^subject:[a-zA-Z0-9_-]{8,128}$'),
  purpose                       ecco9_tools.purpose_enum NOT NULL DEFAULT 'vs01_readonly_reflection',
  classification                TEXT NOT NULL CHECK (classification IN ('restricted_internal', 'confidential_session')),
  retention_policy_ref          TEXT NOT NULL CHECK (retention_policy_ref ~ '^retention:[a-zA-Z0-9_.-]{3,64}$'),
  consent_id                    UUID NOT NULL,
  consent_receipt_ref           TEXT NOT NULL CHECK (consent_receipt_ref ~ '^consent:[a-zA-Z0-9_.:-]{8,128}$'),
  consent_version               INTEGER NOT NULL CHECK (consent_version >= 1),
  consent_expires_at            TIMESTAMPTZ NOT NULL,
  withdrawn_at                  TIMESTAMPTZ,
  disposition_state             ecco9_tools.disposition_state_enum NOT NULL DEFAULT 'none',
  effect_ceiling                ecco9_tools.effect_ceiling_enum NOT NULL DEFAULT 'read_only'
                                  CHECK (effect_ceiling = 'read_only'),
  policy_digest                 TEXT NOT NULL CHECK (policy_digest ~ '^sha256:[0-9a-f]{64}$'),
  descriptor_digest             TEXT NOT NULL CHECK (descriptor_digest ~ '^sha256:[0-9a-f]{64}$'),
  state                         ecco9_tools.session_state_enum NOT NULL DEFAULT 'DRAFT',
  state_version                 BIGINT NOT NULL DEFAULT 1 CHECK (state_version >= 1),
  restored_from_checkpoint_ref  TEXT CHECK (
                                  restored_from_checkpoint_ref IS NULL
                                  OR restored_from_checkpoint_ref ~ '^checkpoint:[a-zA-Z0-9_.:-]{8,128}$'
                                ),
  created_at                    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at                    TIMESTAMPTZ NOT NULL DEFAULT now(),
  closed_at                     TIMESTAMPTZ,
  UNIQUE (session_id, tenant_ref, subject_ref),
  FOREIGN KEY (consent_id, tenant_ref, subject_ref, purpose)
    REFERENCES ecco9_tools.consents (consent_id, tenant_ref, subject_ref, purpose)
    ON DELETE RESTRICT
);

-- 3. Durable Operations Ledger (G3 foundation)
CREATE TABLE IF NOT EXISTS ecco9_tools.operations (
  operation_id             UUID PRIMARY KEY,
  session_id               UUID NOT NULL,
  tenant_ref               TEXT NOT NULL CHECK (tenant_ref ~ '^tenant:[a-zA-Z0-9_-]{8,128}$'),
  subject_ref              TEXT NOT NULL CHECK (subject_ref ~ '^subject:[a-zA-Z0-9_-]{8,128}$'),
  idempotency_key          TEXT NOT NULL CHECK (char_length(idempotency_key) BETWEEN 8 AND 128),
  descriptor_id            TEXT NOT NULL DEFAULT 'fixture.echo.lookup@v1'
                             CHECK (descriptor_id = 'fixture.echo.lookup@v1'),
  descriptor_digest        TEXT NOT NULL CHECK (descriptor_digest ~ '^sha256:[0-9a-f]{64}$'),
  fixture_digest           TEXT NOT NULL CHECK (fixture_digest ~ '^sha256:[0-9a-f]{64}$'),
  policy_digest            TEXT NOT NULL CHECK (policy_digest ~ '^sha256:[0-9a-f]{64}$'),
  release_manifest_digest  TEXT NOT NULL CHECK (release_manifest_digest ~ '^sha256:[0-9a-f]{64}$'),
  focus_artifact_ref       TEXT NOT NULL CHECK (focus_artifact_ref ~ '^artifact:[a-zA-Z0-9_./:-]{8,128}$'),
  lookup_key               TEXT NOT NULL CHECK (lookup_key IN ('baseline', 'counterevidence', 'limitations')),
  state                    ecco9_tools.operation_state_enum NOT NULL DEFAULT 'NEW',
  terminal_outcome         ecco9_tools.receipt_outcome_enum,
  reason_code              TEXT NOT NULL DEFAULT 'OK' CHECK (reason_code ~ '^[A-Z0-9_]{2,64}$'),
  correlation_id           UUID NOT NULL,
  causation_id             UUID NOT NULL,
  lease_owner              TEXT CHECK (lease_owner IS NULL OR char_length(lease_owner) <= 128),
  lease_expires_at         TIMESTAMPTZ,
  state_version            BIGINT NOT NULL DEFAULT 1 CHECK (state_version >= 1),
  created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (operation_id, tenant_ref),
  UNIQUE (tenant_ref, session_id, idempotency_key, descriptor_digest, policy_digest),
  FOREIGN KEY (session_id, tenant_ref, subject_ref)
    REFERENCES ecco9_tools.sessions (session_id, tenant_ref, subject_ref)
    ON DELETE RESTRICT
);

-- 4. Append-Only Redacted Operation Events (no raw payload / no raw subject ID)
CREATE TABLE IF NOT EXISTS ecco9_tools.operation_events (
  event_id              UUID PRIMARY KEY,
  operation_id          UUID NOT NULL,
  tenant_ref            TEXT NOT NULL CHECK (tenant_ref ~ '^tenant:[a-zA-Z0-9_-]{8,128}$'),
  sequence              BIGINT NOT NULL CHECK (sequence >= 1),
  event_type            TEXT NOT NULL CHECK (event_type IN (
                          'session.prepared.v1',
                          'tool.requested.v1',
                          'tool.reserved.v1',
                          'tool.started.v1',
                          'tool.completed.v1',
                          'tool.failed.v1',
                          'tool.cancelled.v1',
                          'receipt.created.v1',
                          'checkpoint.created.v1',
                          'checkpoint.restored.v1',
                          'session.closed.v1'
                        )),
  source                TEXT NOT NULL CHECK (source ~ '^//ecco9/[a-z0-9_./-]{3,120}$'),
  correlation_id        UUID NOT NULL,
  causation_id          UUID NOT NULL,
  prior_event_hash      TEXT NOT NULL CHECK (prior_event_hash ~ '^sha256:[0-9a-f]{64}$'),
  event_hash            TEXT NOT NULL CHECK (event_hash ~ '^sha256:[0-9a-f]{64}$'),
  data_ref              TEXT CHECK (data_ref IS NULL OR data_ref ~ '^(artifact|receipt|checkpoint):[a-zA-Z0-9_./:-]{8,128}$'),
  data_hash             TEXT CHECK (data_hash IS NULL OR data_hash ~ '^sha256:[0-9a-f]{64}$'),
  classification        TEXT NOT NULL CHECK (classification IN ('restricted_internal', 'confidential_session')),
  retention_policy_ref  TEXT NOT NULL CHECK (retention_policy_ref ~ '^retention:[a-zA-Z0-9_.-]{3,64}$'),
  provenance            TEXT NOT NULL CHECK (char_length(provenance) BETWEEN 3 AND 128),
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (operation_id, sequence),
  UNIQUE (event_id, tenant_ref),
  FOREIGN KEY (operation_id, tenant_ref)
    REFERENCES ecco9_tools.operations (operation_id, tenant_ref)
    ON DELETE RESTRICT
);

-- 5. Transactional Inbox (idempotent ingress deduplication)
CREATE TABLE IF NOT EXISTS ecco9_tools.inbox (
  inbox_id      UUID PRIMARY KEY,
  tenant_ref    TEXT NOT NULL CHECK (tenant_ref ~ '^tenant:[a-zA-Z0-9_-]{8,128}$'),
  source        TEXT NOT NULL CHECK (char_length(source) BETWEEN 3 AND 128),
  event_id      TEXT NOT NULL CHECK (char_length(event_id) BETWEEN 8 AND 128),
  received_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (tenant_ref, source, event_id)
);

-- 6. Transactional Outbox (dedicated echo.tools.* stream only)
CREATE TABLE IF NOT EXISTS ecco9_tools.outbox (
  outbox_id       UUID PRIMARY KEY,
  tenant_ref      TEXT NOT NULL CHECK (tenant_ref ~ '^tenant:[a-zA-Z0-9_-]{8,128}$'),
  operation_id    UUID NOT NULL,
  event_id        UUID NOT NULL,
  topic           TEXT NOT NULL CHECK (topic ~ '^echo\.tools\.[a-z0-9_.-]{2,96}$'),
  payload_digest  TEXT NOT NULL CHECK (payload_digest ~ '^sha256:[0-9a-f]{64}$'),
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  published_at    TIMESTAMPTZ,
  attempt_count   INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
  FOREIGN KEY (operation_id, tenant_ref)
    REFERENCES ecco9_tools.operations (operation_id, tenant_ref)
    ON DELETE RESTRICT,
  FOREIGN KEY (event_id, tenant_ref)
    REFERENCES ecco9_tools.operation_events (event_id, tenant_ref)
    ON DELETE RESTRICT
);

-- 7. Invocation Fence (logical invocation deduplication across crash recovery)
CREATE TABLE IF NOT EXISTS ecco9_tools.invocation_fence (
  invocation_key         TEXT NOT NULL CHECK (invocation_key ~ '^inv:[a-zA-Z0-9_.:-]{16,128}$'),
  tenant_ref             TEXT NOT NULL CHECK (tenant_ref ~ '^tenant:[a-zA-Z0-9_-]{8,128}$'),
  operation_id           UUID NOT NULL,
  state                  ecco9_tools.invocation_fence_state_enum NOT NULL DEFAULT 'reserved',
  host_attempt_count     INTEGER NOT NULL DEFAULT 0 CHECK (host_attempt_count >= 0),
  fixture_logical_count  INTEGER NOT NULL DEFAULT 0 CHECK (fixture_logical_count IN (0, 1)),
  reserved_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  reconciled_at          TIMESTAMPTZ,
  PRIMARY KEY (tenant_ref, invocation_key),
  UNIQUE (operation_id, tenant_ref),
  FOREIGN KEY (operation_id, tenant_ref)
    REFERENCES ecco9_tools.operations (operation_id, tenant_ref)
    ON DELETE RESTRICT
);

-- 8. Encrypted Artifact Metadata (opaque references only; never plaintext or key material)
CREATE TABLE IF NOT EXISTS ecco9_tools.artifacts (
  artifact_ref          TEXT PRIMARY KEY CHECK (artifact_ref ~ '^artifact:[a-zA-Z0-9_./:-]{8,128}$'),
  tenant_ref            TEXT NOT NULL CHECK (tenant_ref ~ '^tenant:[a-zA-Z0-9_-]{8,128}$'),
  subject_ref           TEXT NOT NULL CHECK (subject_ref ~ '^subject:[a-zA-Z0-9_-]{8,128}$'),
  session_id            UUID NOT NULL,
  operation_id          UUID,
  purpose               ecco9_tools.purpose_enum NOT NULL DEFAULT 'vs01_readonly_reflection',
  classification        TEXT NOT NULL CHECK (classification IN ('restricted_internal', 'confidential_session')),
  retention_policy_ref  TEXT NOT NULL CHECK (retention_policy_ref ~ '^retention:[a-zA-Z0-9_.-]{3,64}$'),
  key_ref_class         TEXT NOT NULL CHECK (key_ref_class ~ '^keyclass:[a-z0-9_.-]{3,64}$'),
  ciphertext_sha256     TEXT NOT NULL CHECK (ciphertext_sha256 ~ '^sha256:[0-9a-f]{64}$'),
  byte_length           BIGINT NOT NULL CHECK (byte_length >= 0 AND byte_length <= 16777216),
  storage_uri_opaque    TEXT NOT NULL CHECK (
                          char_length(storage_uri_opaque) BETWEEN 19 AND 267
                          AND storage_uri_opaque ~ '^encstore://[a-zA-Z0-9_./-]+$'
                        ),
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  disposed_at           TIMESTAMPTZ,
  UNIQUE (artifact_ref, tenant_ref),
  FOREIGN KEY (session_id, tenant_ref, subject_ref)
    REFERENCES ecco9_tools.sessions (session_id, tenant_ref, subject_ref)
    ON DELETE RESTRICT,
  FOREIGN KEY (operation_id, tenant_ref)
    REFERENCES ecco9_tools.operations (operation_id, tenant_ref)
    ON DELETE RESTRICT
);

-- 9. Encrypted Checkpoint Manifests (baseline / closed lineage for isolated restore)
CREATE TABLE IF NOT EXISTS ecco9_tools.checkpoints (
  checkpoint_ref         TEXT PRIMARY KEY CHECK (checkpoint_ref ~ '^checkpoint:[a-zA-Z0-9_.:-]{8,128}$'),
  parent_checkpoint_ref  TEXT CHECK (parent_checkpoint_ref IS NULL OR parent_checkpoint_ref ~ '^checkpoint:[a-zA-Z0-9_.:-]{8,128}$'),
  parent_checkpoint_hash TEXT CHECK (parent_checkpoint_hash IS NULL OR parent_checkpoint_hash ~ '^sha256:[0-9a-f]{64}$'),
  tenant_ref             TEXT NOT NULL CHECK (tenant_ref ~ '^tenant:[a-zA-Z0-9_-]{8,128}$'),
  subject_ref            TEXT NOT NULL CHECK (subject_ref ~ '^subject:[a-zA-Z0-9_-]{8,128}$'),
  session_id             UUID NOT NULL,
  operation_id           UUID NOT NULL,
  kind                   ecco9_tools.checkpoint_kind_enum NOT NULL,
  purpose                ecco9_tools.purpose_enum NOT NULL DEFAULT 'vs01_readonly_reflection',
  classification         TEXT NOT NULL CHECK (classification IN ('restricted_internal', 'confidential_session')),
  retention_policy_ref   TEXT NOT NULL CHECK (retention_policy_ref ~ '^retention:[a-zA-Z0-9_.-]{3,64}$'),
  compatibility_version  TEXT NOT NULL CHECK (compatibility_version ~ '^v[0-9]+\.[0-9]+$'),
  descriptor_digest      TEXT NOT NULL CHECK (descriptor_digest ~ '^sha256:[0-9a-f]{64}$'),
  fixture_digest         TEXT NOT NULL CHECK (fixture_digest ~ '^sha256:[0-9a-f]{64}$'),
  policy_digest          TEXT NOT NULL CHECK (policy_digest ~ '^sha256:[0-9a-f]{64}$'),
  key_ref_class          TEXT NOT NULL CHECK (key_ref_class ~ '^keyclass:[a-z0-9_.-]{3,64}$'),
  manifest_hash          TEXT NOT NULL CHECK (manifest_hash ~ '^sha256:[0-9a-f]{64}$'),
  state                  TEXT NOT NULL CHECK (state IN ('OPEN', 'CLOSED', 'DISPOSED')),
  created_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  disposed_at            TIMESTAMPTZ,
  UNIQUE (checkpoint_ref, tenant_ref),
  FOREIGN KEY (session_id, tenant_ref, subject_ref)
    REFERENCES ecco9_tools.sessions (session_id, tenant_ref, subject_ref)
    ON DELETE RESTRICT,
  FOREIGN KEY (operation_id, tenant_ref)
    REFERENCES ecco9_tools.operations (operation_id, tenant_ref)
    ON DELETE RESTRICT
);

-- 10. Redacted Terminal Receipts (no raw output, focus content, or stderr)
CREATE TABLE IF NOT EXISTS ecco9_tools.receipts (
  receipt_id            UUID PRIMARY KEY,
  operation_id          UUID NOT NULL,
  tenant_ref            TEXT NOT NULL CHECK (tenant_ref ~ '^tenant:[a-zA-Z0-9_-]{8,128}$'),
  session_ref           TEXT NOT NULL CHECK (session_ref ~ '^session:[a-zA-Z0-9_-]{8,128}$'),
  descriptor_id         TEXT NOT NULL DEFAULT 'fixture.echo.lookup@v1'
                          CHECK (descriptor_id = 'fixture.echo.lookup@v1'),
  descriptor_digest     TEXT NOT NULL CHECK (descriptor_digest ~ '^sha256:[0-9a-f]{64}$'),
  fixture_digest        TEXT NOT NULL CHECK (fixture_digest ~ '^sha256:[0-9a-f]{64}$'),
  policy_digest         TEXT NOT NULL CHECK (policy_digest ~ '^sha256:[0-9a-f]{64}$'),
  outcome               ecco9_tools.receipt_outcome_enum NOT NULL,
  reason_code           TEXT NOT NULL CHECK (reason_code ~ '^[A-Z0-9_]{2,64}$'),
  artifact_ref          TEXT CHECK (artifact_ref IS NULL OR artifact_ref ~ '^artifact:[a-zA-Z0-9_./:-]{8,128}$'),
  artifact_hash         TEXT CHECK (artifact_hash IS NULL OR artifact_hash ~ '^sha256:[0-9a-f]{64}$'),
  event_head_hash       TEXT NOT NULL CHECK (event_head_hash ~ '^sha256:[0-9a-f]{64}$'),
  checkpoint_ref        TEXT CHECK (checkpoint_ref IS NULL OR checkpoint_ref ~ '^checkpoint:[a-zA-Z0-9_.:-]{8,128}$'),
  retention_policy_ref  TEXT NOT NULL CHECK (retention_policy_ref ~ '^retention:[a-zA-Z0-9_.-]{3,64}$'),
  logical_invocations   INTEGER NOT NULL CHECK (logical_invocations IN (0, 1)),
  host_attempts         INTEGER NOT NULL CHECK (host_attempts >= 0),
  redaction_version     TEXT NOT NULL DEFAULT 'v1' CHECK (redaction_version = 'v1'),
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (operation_id, tenant_ref),
  FOREIGN KEY (operation_id, tenant_ref)
    REFERENCES ecco9_tools.operations (operation_id, tenant_ref)
    ON DELETE RESTRICT,
  FOREIGN KEY (artifact_ref, tenant_ref)
    REFERENCES ecco9_tools.artifacts (artifact_ref, tenant_ref)
    ON DELETE RESTRICT,
  FOREIGN KEY (checkpoint_ref, tenant_ref)
    REFERENCES ecco9_tools.checkpoints (checkpoint_ref, tenant_ref)
    ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_sessions_tenant_state
  ON ecco9_tools.sessions (tenant_ref, state);
CREATE INDEX IF NOT EXISTS idx_operations_tenant_session
  ON ecco9_tools.operations (tenant_ref, session_id, state);
CREATE INDEX IF NOT EXISTS idx_outbox_unpublished
  ON ecco9_tools.outbox (tenant_ref, created_at) WHERE published_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_checkpoints_tenant_session
  ON ecco9_tools.checkpoints (tenant_ref, session_id, state);

COMMIT;
