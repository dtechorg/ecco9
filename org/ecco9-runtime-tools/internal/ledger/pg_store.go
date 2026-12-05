package ledger

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
	_ "github.com/lib/pq"
	"google.golang.org/protobuf/proto"
)

// PostgresStore implements the WP-G3 ledger, inbox/outbox, and invocation fence
// directly against WP-G1 PostgreSQL tables under FORCE ROW LEVEL SECURITY.
// Every transaction binds app.tenant_ref via SET LOCAL using server-resolved context.
type PostgresStore struct {
	db *sql.DB
}

func NewPostgresStore(db *sql.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (p *PostgresStore) beginTenantTx(ctx context.Context, tenantRef string) (*sql.Tx, error) {
	if !tenantRefRe.MatchString(tenantRef) {
		return nil, newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "invalid tenant_ref")
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, SQLSetLocalTenantContext, tenantRef); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func mapPGError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "CONSENT_WITHDRAWN"):
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_CONSENT_WITHDRAWN, "consent withdrawn")
	case strings.Contains(msg, "CONSENT_REQUIRED") || strings.Contains(msg, "SESSION_STATE_DENIED"):
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_CONSENT_REQUIRED, "session consent or state invalid")
	case strings.Contains(msg, "TENANT_DENIED") || strings.Contains(msg, "row-level security"):
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "tenant isolation denial")
	default:
		return err
	}
}

func lookupKeyToSQL(k toolsv1.FixtureLookupKey) (string, error) {
	switch k {
	case toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE:
		return "baseline", nil
	case toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_COUNTEREVIDENCE:
		return "counterevidence", nil
	case toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_LIMITATIONS:
		return "limitations", nil
	default:
		return "", newDomainError(toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, "invalid lookup_key")
	}
}

func sqlToLookupKey(s string) toolsv1.FixtureLookupKey {
	switch s {
	case "baseline":
		return toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE
	case "counterevidence":
		return toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_COUNTEREVIDENCE
	case "limitations":
		return toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_LIMITATIONS
	default:
		return toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_UNSPECIFIED
	}
}

func eventTypeToSQL(t toolsv1.ToolsEventType) string {
	switch t {
	case toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_SESSION_PREPARED_V1:
		return "session.prepared.v1"
	case toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_REQUESTED_V1:
		return "tool.requested.v1"
	case toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_RESERVED_V1:
		return "tool.reserved.v1"
	case toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_STARTED_V1:
		return "tool.started.v1"
	case toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_COMPLETED_V1:
		return "tool.completed.v1"
	case toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_FAILED_V1:
		return "tool.failed.v1"
	case toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_CANCELLED_V1:
		return "tool.cancelled.v1"
	case toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_RECEIPT_CREATED_V1:
		return "receipt.created.v1"
	case toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_CHECKPOINT_CREATED_V1:
		return "checkpoint.created.v1"
	case toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_CHECKPOINT_RESTORED_V1:
		return "checkpoint.restored.v1"
	case toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_SESSION_CLOSED_V1:
		return "session.closed.v1"
	default:
		return "tool.failed.v1"
	}
}

func sqlToEventType(s string) toolsv1.ToolsEventType {
	switch s {
	case "session.prepared.v1":
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_SESSION_PREPARED_V1
	case "tool.requested.v1":
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_REQUESTED_V1
	case "tool.reserved.v1":
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_RESERVED_V1
	case "tool.started.v1":
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_STARTED_V1
	case "tool.completed.v1":
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_COMPLETED_V1
	case "tool.failed.v1":
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_FAILED_V1
	case "tool.cancelled.v1":
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_CANCELLED_V1
	case "receipt.created.v1":
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_RECEIPT_CREATED_V1
	case "checkpoint.created.v1":
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_CHECKPOINT_CREATED_V1
	case "checkpoint.restored.v1":
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_CHECKPOINT_RESTORED_V1
	case "session.closed.v1":
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_SESSION_CLOSED_V1
	default:
		return toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_UNSPECIFIED
	}
}

func opStateToSQL(s toolsv1.OperationState) string {
	switch s {
	case toolsv1.OperationState_OPERATION_STATE_NEW:
		return "NEW"
	case toolsv1.OperationState_OPERATION_STATE_ADMITTED:
		return "ADMITTED"
	case toolsv1.OperationState_OPERATION_STATE_QUEUED:
		return "QUEUED"
	case toolsv1.OperationState_OPERATION_STATE_VALIDATED:
		return "VALIDATED"
	case toolsv1.OperationState_OPERATION_STATE_RESERVED:
		return "RESERVED"
	case toolsv1.OperationState_OPERATION_STATE_RUNNING:
		return "RUNNING"
	case toolsv1.OperationState_OPERATION_STATE_ARTIFACT_STAGED:
		return "ARTIFACT_STAGED"
	case toolsv1.OperationState_OPERATION_STATE_RECEIPTED:
		return "RECEIPTED"
	case toolsv1.OperationState_OPERATION_STATE_CLOSED:
		return "CLOSED"
	case toolsv1.OperationState_OPERATION_STATE_FAILED:
		return "FAILED"
	case toolsv1.OperationState_OPERATION_STATE_CANCELLED:
		return "CANCELLED"
	case toolsv1.OperationState_OPERATION_STATE_WITHHELD:
		return "WITHHELD"
	default:
		return "FAILED"
	}
}

func sqlToOpState(s string) toolsv1.OperationState {
	switch s {
	case "NEW":
		return toolsv1.OperationState_OPERATION_STATE_NEW
	case "ADMITTED":
		return toolsv1.OperationState_OPERATION_STATE_ADMITTED
	case "QUEUED":
		return toolsv1.OperationState_OPERATION_STATE_QUEUED
	case "VALIDATED":
		return toolsv1.OperationState_OPERATION_STATE_VALIDATED
	case "RESERVED":
		return toolsv1.OperationState_OPERATION_STATE_RESERVED
	case "RUNNING":
		return toolsv1.OperationState_OPERATION_STATE_RUNNING
	case "ARTIFACT_STAGED":
		return toolsv1.OperationState_OPERATION_STATE_ARTIFACT_STAGED
	case "RECEIPTED":
		return toolsv1.OperationState_OPERATION_STATE_RECEIPTED
	case "CLOSED":
		return toolsv1.OperationState_OPERATION_STATE_CLOSED
	case "FAILED":
		return toolsv1.OperationState_OPERATION_STATE_FAILED
	case "CANCELLED":
		return toolsv1.OperationState_OPERATION_STATE_CANCELLED
	case "WITHHELD":
		return toolsv1.OperationState_OPERATION_STATE_WITHHELD
	default:
		return toolsv1.OperationState_OPERATION_STATE_UNSPECIFIED
	}
}

func outcomeToSQL(o toolsv1.ReceiptOutcome) string {
	switch o {
	case toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_COMPLETED:
		return "completed"
	case toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_DENIED:
		return "denied"
	case toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_FAILED:
		return "failed"
	case toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_CANCELLED:
		return "cancelled"
	case toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_WITHHELD:
		return "withheld"
	default:
		return "failed"
	}
}

func sqlToOutcome(s string) toolsv1.ReceiptOutcome {
	switch s {
	case "completed":
		return toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_COMPLETED
	case "denied":
		return toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_DENIED
	case "failed":
		return toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_FAILED
	case "cancelled":
		return toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_CANCELLED
	case "withheld":
		return toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_WITHHELD
	default:
		return toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_UNSPECIFIED
	}
}

func reasonCodeToSQL(r toolsv1.ReasonCode) string {
	if r == toolsv1.ReasonCode_REASON_CODE_UNSPECIFIED {
		return "OK"
	}
	return strings.TrimPrefix(r.String(), "REASON_CODE_")
}

func sqlToReasonCode(s string) toolsv1.ReasonCode {
	if v, ok := toolsv1.ReasonCode_value["REASON_CODE_"+s]; ok {
		return toolsv1.ReasonCode(v)
	}
	return toolsv1.ReasonCode_REASON_CODE_UNSPECIFIED
}

func (p *PostgresStore) SeedConsentAndSession(ctx context.Context, consentID string, s SessionRecord) error {
	tx, err := p.beginTenantTx(ctx, s.TenantRef)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
INSERT INTO ecco9_tools.consents (
  consent_id, tenant_ref, subject_ref, purpose, consent_version, consent_receipt_ref,
  classification, retention_policy_ref, policy_digest, granted_at, expires_at
) VALUES ($1, $2, $3, 'vs01_readonly_reflection', $4, $5, $6, $7, $8, now(), $9)
ON CONFLICT (consent_id) DO NOTHING;`,
		consentID, s.TenantRef, s.SubjectRef, s.ConsentVersion, s.ConsentReceiptRef,
		s.Classification, s.RetentionPolicyRef, s.PolicyDigest, s.ConsentExpiresAt,
	)
	if err != nil {
		return mapPGError(err)
	}

	stateStr := strings.TrimPrefix(s.State.String(), "SESSION_STATE_")
	if stateStr == "UNSPECIFIED" || stateStr == "" {
		stateStr = "PREPARED"
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO ecco9_tools.sessions (
  session_id, tenant_ref, subject_ref, purpose, classification, retention_policy_ref,
  consent_id, consent_receipt_ref, consent_version, consent_expires_at,
  effect_ceiling, policy_digest, descriptor_digest, state, state_version
) VALUES ($1, $2, $3, 'vs01_readonly_reflection', $4, $5, $6, $7, $8, $9, 'read_only', $10, $11, $12, $13);`,
		s.SessionID, s.TenantRef, s.SubjectRef, s.Classification, s.RetentionPolicyRef,
		consentID, s.ConsentReceiptRef, s.ConsentVersion, s.ConsentExpiresAt,
		s.PolicyDigest, s.DescriptorDigest, stateStr, max(uint64(1), s.StateVersion),
	)
	if err != nil {
		return mapPGError(err)
	}
	return tx.Commit()
}

func (p *PostgresStore) WithdrawSession(ctx context.Context, sc ServerContext, sessionID string, expectedVersion uint64) error {
	if err := sc.Validate(); err != nil {
		return err
	}
	tx, err := p.beginTenantTx(ctx, sc.TenantRef)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
UPDATE ecco9_tools.sessions
   SET state = 'PAUSED_WITHDRAWN',
       withdrawn_at = now(),
       disposition_state = 'withheld',
       state_version = $2
 WHERE session_id = $1 AND tenant_ref = $3 AND subject_ref = $4 AND state_version = $5;`,
		sessionID, expectedVersion+1, sc.TenantRef, sc.SubjectRef, expectedVersion,
	)
	if err != nil {
		return mapPGError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "session not found or version mismatch")
	}
	return tx.Commit()
}

func (p *PostgresStore) appendEventAndOutboxTx(
	ctx context.Context,
	tx *sql.Tx,
	op OperationRecord,
	classification, retentionRef string,
	evType toolsv1.ToolsEventType,
	topic, dataRef, dataHash, prov string,
	outcome toolsv1.ReceiptOutcome,
	reason toolsv1.ReasonCode,
) (*toolsv1.RedactedToolEvent, error) {
	if err := ValidateOutboxTopic(topic); err != nil {
		return nil, err
	}
	var lastSeq uint64
	var priorHash string
	err := tx.QueryRowContext(ctx, `
SELECT sequence, event_hash
  FROM ecco9_tools.operation_events
 WHERE operation_id = $1
 ORDER BY sequence DESC
 LIMIT 1;`, op.OperationID).Scan(&lastSeq, &priorHash)
	if errors.Is(err, sql.ErrNoRows) {
		lastSeq = 0
		priorHash = GenesisPriorEventHash
	} else if err != nil {
		return nil, mapPGError(err)
	}

	ev := &toolsv1.RedactedToolEvent{
		Id:               newUUIDv4(),
		Source:           DefaultEventSource,
		EventType:        evType,
		SpecVersion:      EventSpecVersion,
		TimeUnixMs:       time.Now().UTC().UnixMilli(),
		OperationId:      op.OperationID,
		CorrelationId:    op.CorrelationID,
		CausationId:      op.CausationID,
		Sequence:         lastSeq + 1,
		PolicyDigest:     op.PolicyDigest,
		DescriptorDigest: op.DescriptorDigest,
		FixtureDigest:    op.FixtureDigest,
		Classification:   classification,
		RetentionRef:     retentionRef,
		Provenance:       prov,
		DataRef:          dataRef,
		DataHash:         dataHash,
		PriorEventHash:   priorHash,
		TenantPartition:  ComputeTenantPartition(op.TenantRef),
		Outcome:          outcome,
		ReasonCode:       reason,
	}
	ev.EventHash = ComputeEventHash(ev)

	var nullableRef, nullableHash any
	if dataRef != "" {
		nullableRef = dataRef
	}
	if dataHash != "" {
		nullableHash = dataHash
	}
	_, err = tx.ExecContext(ctx, SQLAppendOperationEvent,
		ev.Id, op.OperationID, op.TenantRef, ev.Sequence, eventTypeToSQL(evType), ev.Source,
		op.CorrelationID, op.CausationID, ev.PriorEventHash, ev.EventHash,
		nullableRef, nullableHash, classification, retentionRef, prov,
	)
	if err != nil {
		return nil, mapPGError(err)
	}

	_, err = tx.ExecContext(ctx, SQLInsertOutbox,
		newUUIDv4(), op.TenantRef, op.OperationID, ev.Id, topic, ev.EventHash,
	)
	if err != nil {
		return nil, mapPGError(err)
	}
	return ev, nil
}

func (p *PostgresStore) AdmitOperation(ctx context.Context, sc ServerContext, req AdmitRequest) (AdmitResult, error) {
	if err := sc.Validate(); err != nil {
		return AdmitResult{}, err
	}
	if err := ValidateAdmitRequest(req); err != nil {
		return AdmitResult{}, err
	}
	lkStr, err := lookupKeyToSQL(req.LookupKey)
	if err != nil {
		return AdmitResult{}, err
	}

	tx, err := p.beginTenantTx(ctx, sc.TenantRef)
	if err != nil {
		return AdmitResult{}, err
	}
	defer tx.Rollback()

	var sessID, sessPolicyDigest, sessDescDigest string
	var sessVer uint64
	if err := tx.QueryRowContext(ctx, SQLAssertSessionAdmissible, req.SessionID).
		Scan(&sessID, &sessVer, &sessPolicyDigest, &sessDescDigest); err != nil {
		return AdmitResult{}, mapPGError(err)
	}
	if sessPolicyDigest != req.PolicyDigest || sessDescDigest != req.DescriptorDigest {
		return AdmitResult{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_FIXTURE_DIGEST_MISMATCH, "session digest mismatch")
	}

	var classification, retentionRef string
	if err := tx.QueryRowContext(ctx, `
SELECT classification, retention_policy_ref
  FROM ecco9_tools.sessions
 WHERE session_id = $1 AND subject_ref = $2;`, req.SessionID, sc.SubjectRef).
		Scan(&classification, &retentionRef); err != nil {
		return AdmitResult{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "session subject mismatch")
	}

	opID := newUUIDv4()
	corrID := req.CorrelationID
	if corrID == "" {
		corrID = newUUIDv4()
	}
	causID := req.CausationID
	if causID == "" {
		causID = corrID
	}

	var insertedID, insertedState string
	var insertedVer uint64
	err = tx.QueryRowContext(ctx, SQLInsertOperationIdempotent,
		opID, req.SessionID, sc.TenantRef, sc.SubjectRef, req.IdempotencyKey,
		req.DescriptorDigest, req.FixtureDigest, req.PolicyDigest,
		req.ReleaseManifestDigest, req.FocusArtifactRef, lkStr,
		corrID, causID,
	).Scan(&insertedID, &insertedState, &insertedVer)

	if errors.Is(err, sql.ErrNoRows) {
		// Idempotent replay: fetch existing operation without writing duplicate event/outbox.
		var op OperationRecord
		var lkOut, stateOut, termOut, reasonOut string
		if err := tx.QueryRowContext(ctx, SQLSelectOperationByIdempotency,
			sc.TenantRef, req.SessionID, req.IdempotencyKey, req.DescriptorDigest, req.PolicyDigest,
		).Scan(
			&op.OperationID, &op.SessionID, &op.TenantRef, &op.SubjectRef, &op.IdempotencyKey,
			&op.DescriptorID, &op.DescriptorDigest, &op.FixtureDigest, &op.PolicyDigest,
			&op.ReleaseManifestDigest, &op.FocusArtifactRef, &lkOut, &stateOut,
			&termOut, &reasonOut, &op.CorrelationID, &op.CausationID, &op.StateVersion,
			&op.CreatedAt, &op.UpdatedAt,
		); err != nil {
			return AdmitResult{}, mapPGError(err)
		}
		op.LookupKey = sqlToLookupKey(lkOut)
		op.State = sqlToOpState(stateOut)
		op.TerminalOutcome = sqlToOutcome(termOut)
		op.ReasonCode = sqlToReasonCode(reasonOut)
		if err := tx.Commit(); err != nil {
			return AdmitResult{}, err
		}
		return AdmitResult{Operation: op, Deduplicated: true}, nil
	} else if err != nil {
		return AdmitResult{}, mapPGError(err)
	}

	prov := req.Provenance
	if prov == "" {
		prov = "vs01-pg-admission"
	}
	op := OperationRecord{
		OperationID:           insertedID,
		SessionID:             req.SessionID,
		TenantRef:             sc.TenantRef,
		SubjectRef:            sc.SubjectRef,
		IdempotencyKey:        req.IdempotencyKey,
		DescriptorID:          FixedDescriptorID,
		DescriptorDigest:      req.DescriptorDigest,
		FixtureDigest:         req.FixtureDigest,
		PolicyDigest:          req.PolicyDigest,
		ReleaseManifestDigest: req.ReleaseManifestDigest,
		FocusArtifactRef:      req.FocusArtifactRef,
		LookupKey:             req.LookupKey,
		State:                 sqlToOpState(insertedState),
		ReasonCode:            toolsv1.ReasonCode_REASON_CODE_OK,
		CorrelationID:         corrID,
		CausationID:           causID,
		StateVersion:          insertedVer,
	}
	if _, err := p.appendEventAndOutboxTx(ctx, tx, op, classification, retentionRef,
		toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_REQUESTED_V1, TopicOperationRequest,
		req.FocusArtifactRef, "", prov, toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_UNSPECIFIED,
		toolsv1.ReasonCode_REASON_CODE_OK); err != nil {
		return AdmitResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return AdmitResult{}, err
	}
	return AdmitResult{Operation: op, Deduplicated: false}, nil
}

func (p *PostgresStore) loadOpAndSessionMetaTx(ctx context.Context, tx *sql.Tx, operationID string) (OperationRecord, string, string, *time.Time, string, error) {
	var op OperationRecord
	var lkOut, stateOut, termOut, reasonOut, classification, retentionRef, sessState string
	var withdrawnAt sql.NullTime
	err := tx.QueryRowContext(ctx, `
SELECT o.operation_id, o.session_id, o.tenant_ref, o.subject_ref, o.idempotency_key,
       o.descriptor_id, o.descriptor_digest, o.fixture_digest, o.policy_digest,
       o.release_manifest_digest, o.focus_artifact_ref, o.lookup_key, o.state,
       COALESCE(o.terminal_outcome::text, ''), o.reason_code, o.correlation_id,
       o.causation_id, o.state_version, o.created_at, o.updated_at,
       s.classification, s.retention_policy_ref, s.withdrawn_at, s.state
  FROM ecco9_tools.operations o
  JOIN ecco9_tools.sessions s ON s.session_id = o.session_id AND s.tenant_ref = o.tenant_ref
 WHERE o.operation_id = $1;`, operationID).Scan(
		&op.OperationID, &op.SessionID, &op.TenantRef, &op.SubjectRef, &op.IdempotencyKey,
		&op.DescriptorID, &op.DescriptorDigest, &op.FixtureDigest, &op.PolicyDigest,
		&op.ReleaseManifestDigest, &op.FocusArtifactRef, &lkOut, &stateOut,
		&termOut, &reasonOut, &op.CorrelationID, &op.CausationID, &op.StateVersion,
		&op.CreatedAt, &op.UpdatedAt, &classification, &retentionRef, &withdrawnAt, &sessState,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return OperationRecord{}, "", "", nil, "", newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "operation unavailable in tenant context")
	}
	if err != nil {
		return OperationRecord{}, "", "", nil, "", mapPGError(err)
	}
	op.LookupKey = sqlToLookupKey(lkOut)
	op.State = sqlToOpState(stateOut)
	op.TerminalOutcome = sqlToOutcome(termOut)
	op.ReasonCode = sqlToReasonCode(reasonOut)
	var wa *time.Time
	if withdrawnAt.Valid {
		t := withdrawnAt.Time
		wa = &t
	}
	return op, classification, retentionRef, wa, sessState, nil
}

func (p *PostgresStore) ReserveInvocation(ctx context.Context, sc ServerContext, operationID, invocationKey, provenance string) (InvocationFence, error) {
	if err := sc.Validate(); err != nil {
		return InvocationFence{}, err
	}
	tx, err := p.beginTenantTx(ctx, sc.TenantRef)
	if err != nil {
		return InvocationFence{}, err
	}
	defer tx.Rollback()

	op, classification, retentionRef, _, _, err := p.loadOpAndSessionMetaTx(ctx, tx, operationID)
	if err != nil {
		return InvocationFence{}, err
	}
	var sid, pd, dd string
	var sv uint64
	if err := tx.QueryRowContext(ctx, SQLAssertSessionAdmissible, op.SessionID).Scan(&sid, &sv, &pd, &dd); err != nil {
		return InvocationFence{}, mapPGError(err)
	}

	var fence InvocationFence
	fence.TenantRef = sc.TenantRef
	fence.OperationID = operationID
	err = tx.QueryRowContext(ctx, SQLReserveInvocationFence, invocationKey, sc.TenantRef, operationID).
		Scan(&fence.InvocationKey, &fence.State, &fence.HostAttemptCount, &fence.FixtureLogicalCount)
	if errors.Is(err, sql.ErrNoRows) {
		// Already reserved
		if err := tx.QueryRowContext(ctx, `
SELECT invocation_key, state, host_attempt_count, fixture_logical_count
  FROM ecco9_tools.invocation_fence
 WHERE tenant_ref = $1 AND invocation_key = $2 AND operation_id = $3;`,
			sc.TenantRef, invocationKey, operationID).
			Scan(&fence.InvocationKey, &fence.State, &fence.HostAttemptCount, &fence.FixtureLogicalCount); err != nil {
			return InvocationFence{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_AMBIGUOUS_INVOCATION, "invocation fence conflict")
		}
		if err := tx.Commit(); err != nil {
			return InvocationFence{}, err
		}
		return fence, nil
	} else if err != nil {
		return InvocationFence{}, mapPGError(err)
	}

	if _, err := tx.ExecContext(ctx, `
UPDATE ecco9_tools.operations
   SET state = 'RESERVED', state_version = $2
 WHERE operation_id = $1 AND state_version = $3;`,
		operationID, op.StateVersion+1, op.StateVersion,
	); err != nil {
		return InvocationFence{}, mapPGError(err)
	}
	op.StateVersion++
	op.State = toolsv1.OperationState_OPERATION_STATE_RESERVED

	if provenance == "" {
		provenance = "vs01-pg-reserve"
	}
	if _, err := p.appendEventAndOutboxTx(ctx, tx, op, classification, retentionRef,
		toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_RESERVED_V1, TopicOperationReserved,
		"", "", provenance, toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_UNSPECIFIED,
		toolsv1.ReasonCode_REASON_CODE_OK); err != nil {
		return InvocationFence{}, err
	}
	if err := tx.Commit(); err != nil {
		return InvocationFence{}, err
	}
	return fence, nil
}

func (p *PostgresStore) MarkStarted(ctx context.Context, sc ServerContext, operationID, invocationKey, provenance string) (InvocationFence, error) {
	if err := sc.Validate(); err != nil {
		return InvocationFence{}, err
	}
	tx, err := p.beginTenantTx(ctx, sc.TenantRef)
	if err != nil {
		return InvocationFence{}, err
	}
	defer tx.Rollback()

	op, classification, retentionRef, _, _, err := p.loadOpAndSessionMetaTx(ctx, tx, operationID)
	if err != nil {
		return InvocationFence{}, err
	}
	var sid, pd, dd string
	var sv uint64
	if err := tx.QueryRowContext(ctx, SQLAssertSessionAdmissible, op.SessionID).Scan(&sid, &sv, &pd, &dd); err != nil {
		return InvocationFence{}, mapPGError(err)
	}

	var fence InvocationFence
	fence.TenantRef = sc.TenantRef
	fence.OperationID = operationID
	err = tx.QueryRowContext(ctx, `
UPDATE ecco9_tools.invocation_fence
   SET state = 'running', host_attempt_count = host_attempt_count + 1
 WHERE tenant_ref = $1 AND invocation_key = $2 AND operation_id = $3
 RETURNING invocation_key, state, host_attempt_count, fixture_logical_count;`,
		sc.TenantRef, invocationKey, operationID,
	).Scan(&fence.InvocationKey, &fence.State, &fence.HostAttemptCount, &fence.FixtureLogicalCount)
	if err != nil {
		return InvocationFence{}, mapPGError(err)
	}

	if _, err := tx.ExecContext(ctx, `
UPDATE ecco9_tools.operations
   SET state = 'RUNNING', state_version = $2
 WHERE operation_id = $1 AND state_version = $3;`,
		operationID, op.StateVersion+1, op.StateVersion,
	); err != nil {
		return InvocationFence{}, mapPGError(err)
	}
	op.StateVersion++
	op.State = toolsv1.OperationState_OPERATION_STATE_RUNNING

	if provenance == "" {
		provenance = "vs01-pg-start"
	}
	if _, err := p.appendEventAndOutboxTx(ctx, tx, op, classification, retentionRef,
		toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_STARTED_V1, TopicOperationStarted,
		"", "", provenance, toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_UNSPECIFIED,
		toolsv1.ReasonCode_REASON_CODE_OK); err != nil {
		return InvocationFence{}, err
	}
	if err := tx.Commit(); err != nil {
		return InvocationFence{}, err
	}
	return fence, nil
}

func (p *PostgresStore) RecordCompletion(ctx context.Context, sc ServerContext, in CompletionInput) (*toolsv1.RedactedReceipt, error) {
	if err := sc.Validate(); err != nil {
		return nil, err
	}
	if !artifactRefRe.MatchString(in.ArtifactRef) || !sha256Re.MatchString(in.ArtifactHash) {
		return nil, newDomainError(toolsv1.ReasonCode_REASON_CODE_REDACTION_FAILED, "invalid encrypted artifact reference or digest")
	}
	tx, err := p.beginTenantTx(ctx, sc.TenantRef)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	op, classification, retentionRef, withdrawnAt, sessState, err := p.loadOpAndSessionMetaTx(ctx, tx, in.OperationID)
	if err != nil {
		return nil, err
	}

	var hostAttempts uint32
	if err := tx.QueryRowContext(ctx, `
UPDATE ecco9_tools.invocation_fence
   SET state = 'terminal', fixture_logical_count = $4, reconciled_at = now()
 WHERE tenant_ref = $1 AND invocation_key = $2 AND operation_id = $3
 RETURNING host_attempt_count;`,
		sc.TenantRef, in.InvocationKey, in.OperationID, in.FixtureLogicalCount,
	).Scan(&hostAttempts); err != nil {
		return nil, mapPGError(err)
	}

	prov := in.Provenance
	if prov == "" {
		prov = "vs01-pg-complete"
	}
	withdrawn := withdrawnAt != nil || sessState == "PAUSED_WITHDRAWN" || sessState == "DISPOSED_WITHDRAWN"

	var finalState toolsv1.OperationState
	var finalOutcome toolsv1.ReceiptOutcome
	var finalReason toolsv1.ReasonCode
	var termEventType toolsv1.ToolsEventType
	var outArtifactRef, outArtifactHash, outCheckpointRef string

	if withdrawn {
		finalState = toolsv1.OperationState_OPERATION_STATE_WITHHELD
		finalOutcome = toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_WITHHELD
		finalReason = toolsv1.ReasonCode_REASON_CODE_CONSENT_WITHDRAWN
		termEventType = toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_CANCELLED_V1
	} else {
		finalState = toolsv1.OperationState_OPERATION_STATE_CLOSED
		finalOutcome = toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_COMPLETED
		finalReason = toolsv1.ReasonCode_REASON_CODE_OK
		termEventType = toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_COMPLETED_V1
		outArtifactRef = in.ArtifactRef
		outArtifactHash = in.ArtifactHash
		outCheckpointRef = in.CheckpointRef

		// Ensure encrypted artifact metadata exists for FK integrity
		_, err = tx.ExecContext(ctx, `
INSERT INTO ecco9_tools.artifacts (
  artifact_ref, tenant_ref, subject_ref, session_id, operation_id,
  purpose, classification, retention_policy_ref, key_ref_class,
  ciphertext_sha256, byte_length, storage_uri_opaque
) VALUES ($1, $2, $3, $4, $5, 'vs01_readonly_reflection', $6, $7, 'keyclass:vs01-ephemeral', $8, 128, $9)
ON CONFLICT (artifact_ref) DO NOTHING;`,
			outArtifactRef, op.TenantRef, op.SubjectRef, op.SessionID, op.OperationID,
			classification, retentionRef, outArtifactHash,
			"encstore://vs01/results/"+op.OperationID,
		)
		if err != nil {
			return nil, mapPGError(err)
		}
	}

	if _, err := tx.ExecContext(ctx, `
UPDATE ecco9_tools.operations
   SET state = $2, terminal_outcome = $3, reason_code = $4, state_version = $5
 WHERE operation_id = $1 AND state_version = $6;`,
		op.OperationID, opStateToSQL(finalState), outcomeToSQL(finalOutcome),
		reasonCodeToSQL(finalReason), op.StateVersion+1, op.StateVersion,
	); err != nil {
		return nil, mapPGError(err)
	}
	op.State = finalState
	op.TerminalOutcome = finalOutcome
	op.ReasonCode = finalReason
	op.StateVersion++

	termEv, err := p.appendEventAndOutboxTx(ctx, tx, op, classification, retentionRef,
		termEventType, TopicOperationTerminal, outArtifactRef, outArtifactHash,
		prov, finalOutcome, finalReason)
	if err != nil {
		return nil, err
	}

	receipt := &toolsv1.RedactedReceipt{
		Type:             ReceiptTypeV1,
		OperationId:      op.OperationID,
		SessionRef:       "session:" + op.SessionID,
		DescriptorId:     op.DescriptorID,
		DescriptorDigest: op.DescriptorDigest,
		FixtureDigest:    op.FixtureDigest,
		PolicyDigest:     op.PolicyDigest,
		Outcome:          finalOutcome,
		ReasonCode:       finalReason,
		ArtifactRef:      outArtifactRef,
		ArtifactHash:     outArtifactHash,
		EventHeadHash:    termEv.GetEventHash(),
		CheckpointRef:    outCheckpointRef,
		RetentionRef:     retentionRef,
		AttemptSummary: &toolsv1.AttemptSummary{
			LogicalInvocations: in.FixtureLogicalCount,
			HostAttempts:       hostAttempts,
		},
		RedactionVersion: RedactionVersionV1,
	}

	raw, err := proto.Marshal(receipt)
	if err != nil {
		return nil, err
	}
	rSum := sha256.Sum256(raw)
	rDigest := "sha256:" + hex.EncodeToString(rSum[:])

	rcptEv, err := p.appendEventAndOutboxTx(ctx, tx, op, classification, retentionRef,
		toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_RECEIPT_CREATED_V1, TopicReceiptCreated,
		"receipt:"+op.OperationID, rDigest, prov, finalOutcome, finalReason)
	if err != nil {
		return nil, err
	}
	receipt.EventHeadHash = rcptEv.GetEventHash()

	var nArtRef, nArtHash, nChkRef any
	if outArtifactRef != "" {
		nArtRef = outArtifactRef
		nArtHash = outArtifactHash
	}
	if outCheckpointRef != "" {
		nChkRef = outCheckpointRef
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO ecco9_tools.receipts (
  receipt_id, operation_id, tenant_ref, session_ref, descriptor_id,
  descriptor_digest, fixture_digest, policy_digest, outcome, reason_code,
  artifact_ref, artifact_hash, event_head_hash, checkpoint_ref,
  retention_policy_ref, logical_invocations, host_attempts, redaction_version
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, 'v1');`,
		newUUIDv4(), op.OperationID, op.TenantRef, receipt.SessionRef, op.DescriptorID,
		op.DescriptorDigest, op.FixtureDigest, op.PolicyDigest, outcomeToSQL(finalOutcome),
		reasonCodeToSQL(finalReason), nArtRef, nArtHash, receipt.EventHeadHash, nChkRef,
		retentionRef, in.FixtureLogicalCount, hostAttempts,
	)
	if err != nil {
		return nil, mapPGError(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return receipt, nil
}

func (p *PostgresStore) RecordInboxOnce(ctx context.Context, key InboxKey) (bool, error) {
	tx, err := p.beginTenantTx(ctx, key.TenantRef)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id string
	err = tx.QueryRowContext(ctx, SQLInsertInboxIdempotent, newUUIDv4(), key.TenantRef, key.Source, key.EventID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Commit()
		return false, nil
	}
	if err != nil {
		return false, mapPGError(err)
	}
	return true, tx.Commit()
}

func (p *PostgresStore) GetOperationEvents(ctx context.Context, sc ServerContext, operationID string) ([]*toolsv1.RedactedToolEvent, error) {
	if err := sc.Validate(); err != nil {
		return nil, err
	}
	tx, err := p.beginTenantTx(ctx, sc.TenantRef)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	op, _, _, _, _, err := p.loadOpAndSessionMetaTx(ctx, tx, operationID)
	if err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, `
SELECT event_id, source, event_type, sequence, correlation_id, causation_id,
       prior_event_hash, event_hash, COALESCE(data_ref, ''), COALESCE(data_hash, ''),
       classification, retention_policy_ref, provenance, created_at
  FROM ecco9_tools.operation_events
 WHERE operation_id = $1
 ORDER BY sequence ASC;`, operationID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()

	var out []*toolsv1.RedactedToolEvent
	for rows.Next() {
		var id, src, et, corr, caus, prior, hash, dref, dhash, cls, ret, prov string
		var seq uint64
		var createdAt time.Time
		if err := rows.Scan(&id, &src, &et, &seq, &corr, &caus, &prior, &hash, &dref, &dhash, &cls, &ret, &prov, &createdAt); err != nil {
			return nil, err
		}
		ev := &toolsv1.RedactedToolEvent{
			Id:               id,
			Source:           src,
			EventType:        sqlToEventType(et),
			SpecVersion:      EventSpecVersion,
			TimeUnixMs:       createdAt.UnixMilli(),
			OperationId:      op.OperationID,
			CorrelationId:    corr,
			CausationId:      caus,
			Sequence:         seq,
			PolicyDigest:     op.PolicyDigest,
			DescriptorDigest: op.DescriptorDigest,
			FixtureDigest:    op.FixtureDigest,
			Classification:   cls,
			RetentionRef:     ret,
			Provenance:       prov,
			DataRef:          dref,
			DataHash:         dhash,
			PriorEventHash:   prior,
			EventHash:        hash,
			TenantPartition:  ComputeTenantPartition(op.TenantRef),
		}
		if ev.EventType == toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_COMPLETED_V1 ||
			ev.EventType == toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_FAILED_V1 ||
			ev.EventType == toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_CANCELLED_V1 ||
			ev.EventType == toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_RECEIPT_CREATED_V1 {
			ev.Outcome = op.TerminalOutcome
			ev.ReasonCode = op.ReasonCode
		} else {
			ev.ReasonCode = toolsv1.ReasonCode_REASON_CODE_OK
		}
		out = append(out, ev)
	}
	return out, tx.Commit()
}

// RelayTenantOutbox drains unpublished echo.tools.* outbox rows for one tenant under FORCE RLS.
func (p *PostgresStore) RelayTenantOutbox(ctx context.Context, tenantRef string, limit int, pub OutboxPublisher) (int, error) {
	tx, err := p.beginTenantTx(ctx, tenantRef)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, SQLClaimUnpublishedOutbox, limit)
	if err != nil {
		return 0, mapPGError(err)
	}
	type pendingRow struct {
		outboxID, tenantRef, opID, eventID, topic, payloadDigest string
	}
	var batch []pendingRow
	for rows.Next() {
		var r pendingRow
		var createdAt time.Time
		var attempts int
		if err := rows.Scan(&r.outboxID, &r.tenantRef, &r.opID, &r.eventID, &r.topic, &r.payloadDigest, &createdAt, &attempts); err != nil {
			rows.Close()
			return 0, err
		}
		batch = append(batch, r)
	}
	rows.Close()

	published := 0
	for _, item := range batch {
		if err := ValidateOutboxTopic(item.topic); err != nil {
			continue
		}
		ev := &toolsv1.RedactedToolEvent{
			Id:              item.eventID,
			OperationId:     item.opID,
			EventHash:       item.payloadDigest,
			TenantPartition: ComputeTenantPartition(item.tenantRef),
		}
		if err := pub.PublishRedacted(ctx, item.topic, ev); err != nil {
			continue
		}
		if _, err := tx.ExecContext(ctx, SQLMarkOutboxPublished, item.outboxID); err != nil {
			return published, mapPGError(err)
		}
		published++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return published, nil
}
