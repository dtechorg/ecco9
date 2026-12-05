package restore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/dtechorg/ecco9-runtime-tools/internal/ledger"
	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
)

// PostgresCheckpointStore persists and verifies encrypted checkpoint manifests in
// ecco9_tools.checkpoints under PostgreSQL 16 FORCE ROW LEVEL SECURITY (NOBYPASSRLS).
type PostgresCheckpointStore struct {
	db *sql.DB
}

func NewPostgresCheckpointStore(db *sql.DB) *PostgresCheckpointStore {
	return &PostgresCheckpointStore{db: db}
}

func (p *PostgresCheckpointStore) withTenantTx(ctx context.Context, sc ledger.ServerContext, fn func(*sql.Tx) error) error {
	if err := sc.Validate(); err != nil {
		return err
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.tenant_ref', $1, true), set_config('app.subject_ref', $2, true)`, sc.TenantRef, sc.SubjectRef); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateCheckpoint persists a validated encrypted checkpoint row under tenant RLS.
func (p *PostgresCheckpointStore) CreateCheckpoint(ctx context.Context, sc ledger.ServerContext, m CheckpointManifest, sentinels []string) (CheckpointManifest, error) {
	if m.TenantRef != sc.TenantRef || m.SubjectRef != sc.SubjectRef {
		return CheckpointManifest{}, &ledger.DomainError{
			Code:    toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED,
			Message: "checkpoint principal mismatch",
		}
	}
	if m.CompatibilityVersion == "" {
		m.CompatibilityVersion = CompatibilityVersionV1
	}
	if m.State == "" {
		m.State = "CLOSED"
	}
	if err := ValidateCheckpoint(m, sentinels); err != nil {
		return CheckpointManifest{}, err
	}
	m.ManifestHash = ComputeManifestHash(m)
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}

	err := p.withTenantTx(ctx, sc, func(tx *sql.Tx) error {
		var parentRef, parentHash sql.NullString
		if m.ParentCheckpointRef != "" {
			parentRef = sql.NullString{String: m.ParentCheckpointRef, Valid: true}
			parentHash = sql.NullString{String: m.ParentCheckpointHash, Valid: true}
		}
		_, err := tx.ExecContext(ctx, `
INSERT INTO ecco9_tools.checkpoints (
checkpoint_ref, parent_checkpoint_ref, parent_checkpoint_hash,
tenant_ref, subject_ref, session_id, operation_id,
kind, purpose, classification, retention_policy_ref,
compatibility_version, descriptor_digest, fixture_digest, policy_digest,
key_ref_class, manifest_hash, state
) VALUES (
$1, $2, $3,
$4, $5, $6, $7,
$8::ecco9_tools.checkpoint_kind_enum, 'vs01_readonly_reflection', $9, $10,
$11, $12, $13, $14,
$15, $16, $17
)`,
			m.CheckpointRef, parentRef, parentHash,
			m.TenantRef, m.SubjectRef, m.SessionID, m.OperationID,
			m.Kind, m.Classification, m.RetentionPolicyRef,
			m.CompatibilityVersion, m.DescriptorDigest, m.FixtureDigest, m.PolicyDigest,
			m.KeyRefClass, m.ManifestHash, m.State,
		)
		return err
	})
	if err != nil {
		return CheckpointManifest{}, fmt.Errorf("insert checkpoint under RLS: %w", err)
	}
	return m, nil
}

// LoadAndRestoreIsolated loads the checkpoint strictly under the caller's tenant RLS context
// and applies the WP-RESTORE isolated fresh-session restore predicate.
func (p *PostgresCheckpointStore) LoadAndRestoreIsolated(ctx context.Context, sc ledger.ServerContext, req RestoreRequest) (RestoreResult, error) {
	var cp CheckpointManifest
	err := p.withTenantTx(ctx, sc, func(tx *sql.Tx) error {
		var parentRef, parentHash sql.NullString
		row := tx.QueryRowContext(ctx, `
SELECT checkpoint_ref, parent_checkpoint_ref, parent_checkpoint_hash,
       tenant_ref, subject_ref, session_id::text, operation_id::text,
       kind::text, classification, retention_policy_ref,
       compatibility_version, descriptor_digest, fixture_digest, policy_digest,
       key_ref_class, manifest_hash, state, created_at
FROM ecco9_tools.checkpoints
WHERE checkpoint_ref = $1`, req.CheckpointRef)
		if err := row.Scan(
			&cp.CheckpointRef, &parentRef, &parentHash,
			&cp.TenantRef, &cp.SubjectRef, &cp.SessionID, &cp.OperationID,
			&cp.Kind, &cp.Classification, &cp.RetentionPolicyRef,
			&cp.CompatibilityVersion, &cp.DescriptorDigest, &cp.FixtureDigest, &cp.PolicyDigest,
			&cp.KeyRefClass, &cp.ManifestHash, &cp.State, &cp.CreatedAt,
		); err != nil {
			return err
		}
		if parentRef.Valid {
			cp.ParentCheckpointRef = parentRef.String
		}
		if parentHash.Valid {
			cp.ParentCheckpointHash = parentHash.String
		}
		cp.Purpose = toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION
		return nil
	})
	if err != nil {
		if err == sql.ErrNoRows {
			// RLS hides cross-tenant rows -> fail closed with TENANT_DENIED / CHECKPOINT_INCOMPATIBLE
			return RestoreResult{}, &ledger.DomainError{
				Code:    toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED,
				Message: "checkpoint invisible under caller tenant RLS context",
			}
		}
		return RestoreResult{}, err
	}
	return EvaluateIsolatedRestore(sc, cp, req)
}
