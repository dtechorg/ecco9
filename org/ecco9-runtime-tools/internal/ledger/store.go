package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
	"google.golang.org/protobuf/proto"
)

// Ledger defines the WP-G3 transactional operation, event, inbox/outbox, and fence contract.
type Ledger interface {
	PutSession(ctx context.Context, s SessionRecord) error
	WithdrawSession(ctx context.Context, sc ServerContext, sessionID string, expectedVersion uint64) (SessionRecord, error)
	AdmitOperation(ctx context.Context, sc ServerContext, req AdmitRequest) (AdmitResult, error)
	ReserveInvocation(ctx context.Context, sc ServerContext, operationID, invocationKey, provenance string) (InvocationFence, error)
	MarkStarted(ctx context.Context, sc ServerContext, operationID, invocationKey, provenance string) (InvocationFence, error)
	RecordCompletion(ctx context.Context, sc ServerContext, in CompletionInput) (*toolsv1.RedactedReceipt, error)
	RecordFailure(ctx context.Context, sc ServerContext, in FailureInput) (*toolsv1.RedactedReceipt, error)
	RecordInboxOnce(ctx context.Context, key InboxKey) (bool, error)
	GetOperation(ctx context.Context, sc ServerContext, operationID string) (OperationRecord, *toolsv1.RedactedReceipt, error)
	GetOperationEvents(ctx context.Context, sc ServerContext, operationID string) ([]*toolsv1.RedactedToolEvent, error)
	ListUnpublishedOutbox(ctx context.Context, limit int) ([]OutboxMessage, error)
	MarkOutboxPublished(ctx context.Context, outboxID string) error
	IncrementOutboxAttempt(ctx context.Context, outboxID string) error
}

// MemoryStore implements Ledger with strict atomic single-transaction semantics for hermetic
// WP-G3 tests and local verification without requiring external network dependencies.
type MemoryStore struct {
	mu           sync.Mutex
	now          func() time.Time
	seqCounter   uint64
	sessions     map[string]SessionRecord
	operations   map[string]OperationRecord
	idemIndex    map[string]string
	events       map[string][]*toolsv1.RedactedToolEvent
	outbox       []OutboxMessage
	inbox        map[InboxKey]time.Time
	fences       map[string]InvocationFence
	receipts     map[string]*toolsv1.RedactedReceipt
}

func NewMemoryStore(clock func() time.Time) *MemoryStore {
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	return &MemoryStore{
		now:        clock,
		sessions:   make(map[string]SessionRecord),
		operations: make(map[string]OperationRecord),
		idemIndex:  make(map[string]string),
		events:     make(map[string][]*toolsv1.RedactedToolEvent),
		inbox:      make(map[InboxKey]time.Time),
		fences:     make(map[string]InvocationFence),
		receipts:   make(map[string]*toolsv1.RedactedReceipt),
	}
}

func (m *MemoryStore) nextID(prefix string) string {
	m.seqCounter++
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d", prefix, m.seqCounter, m.now().UnixNano())))
	return fmt.Sprintf("%s-%s", prefix, hex.EncodeToString(sum[:12]))
}

func (m *MemoryStore) PutSession(_ context.Context, s SessionRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !tenantRefRe.MatchString(s.TenantRef) || !subjectRefRe.MatchString(s.SubjectRef) {
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "invalid session tenant/subject refs")
	}
	if s.EffectCeiling != toolsv1.EffectClass_EFFECT_CLASS_READ_ONLY {
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, "effect_ceiling must be READ_ONLY")
	}
	if s.Purpose != toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION {
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_PURPOSE_DENIED, "invalid VS-01 session purpose")
	}
	if !retentionRe.MatchString(s.RetentionPolicyRef) || !sha256Re.MatchString(s.PolicyDigest) || !sha256Re.MatchString(s.DescriptorDigest) {
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, "invalid session policy/retention metadata")
	}
	if s.StateVersion == 0 {
		s.StateVersion = 1
	}
	m.sessions[s.SessionID] = s
	return nil
}

func (m *MemoryStore) WithdrawSession(_ context.Context, sc ServerContext, sessionID string, expectedVersion uint64) (SessionRecord, error) {
	if err := sc.Validate(); err != nil {
		return SessionRecord{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	s, ok := m.sessions[sessionID]
	if !ok || s.TenantRef != sc.TenantRef || s.SubjectRef != sc.SubjectRef {
		return SessionRecord{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "session unavailable in tenant context")
	}
	if s.StateVersion != expectedVersion {
		return SessionRecord{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_NONAUTHORITATIVE_MESSAGE, "session state_version mismatch")
	}
	now := m.now()
	s.WithdrawnAt = &now
	s.State = toolsv1.SessionState_SESSION_STATE_PAUSED_WITHDRAWN
	s.DispositionState = toolsv1.DispositionState_DISPOSITION_STATE_WITHHELD
	s.StateVersion++
	m.sessions[sessionID] = s
	return s, nil
}

func (m *MemoryStore) checkSessionAdmissibleLocked(sc ServerContext, sessionID string, allowExploring bool) (SessionRecord, error) {
	s, ok := m.sessions[sessionID]
	if !ok || s.TenantRef != sc.TenantRef || s.SubjectRef != sc.SubjectRef {
		return SessionRecord{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "session unavailable in tenant context")
	}
	if s.WithdrawnAt != nil || s.State == toolsv1.SessionState_SESSION_STATE_PAUSED_WITHDRAWN || s.State == toolsv1.SessionState_SESSION_STATE_DISPOSED_WITHDRAWN {
		return SessionRecord{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_CONSENT_WITHDRAWN, "session consent has been withdrawn")
	}
	if !s.ConsentExpiresAt.After(m.now()) {
		return SessionRecord{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_CONSENT_REQUIRED, "session consent has expired")
	}
	if s.EffectCeiling != toolsv1.EffectClass_EFFECT_CLASS_READ_ONLY {
		return SessionRecord{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, "effect ceiling must remain read_only")
	}
	if s.Purpose != toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION {
		return SessionRecord{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_PURPOSE_DENIED, "session purpose mismatch")
	}
	if s.State != toolsv1.SessionState_SESSION_STATE_PREPARED && !(allowExploring && s.State == toolsv1.SessionState_SESSION_STATE_EXPLORING) {
		return SessionRecord{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_CONSENT_REQUIRED, "session is not in an admissible state")
	}
	return s, nil
}

// AdmitOperation performs atomic admission: checks session/consent/descriptor, enforces idempotency,
// writes OperationRecord + sequence-1 tool.requested.v1 event + transactional outbox row. Zero spawn.
func (m *MemoryStore) AdmitOperation(_ context.Context, sc ServerContext, req AdmitRequest) (AdmitResult, error) {
	if err := sc.Validate(); err != nil {
		return AdmitResult{}, err
	}
	if err := ValidateAdmitRequest(req); err != nil {
		return AdmitResult{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	session, err := m.checkSessionAdmissibleLocked(sc, req.SessionID, false)
	if err != nil {
		return AdmitResult{}, err
	}
	if session.PolicyDigest != req.PolicyDigest || session.DescriptorDigest != req.DescriptorDigest {
		return AdmitResult{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_FIXTURE_DIGEST_MISMATCH, "request policy/descriptor digests do not match session")
	}

	idemKey := fmt.Sprintf("%s|%s|%s|%s|%s",
		sc.TenantRef, req.SessionID, req.IdempotencyKey, req.DescriptorDigest, req.PolicyDigest)
	if existingID, exists := m.idemIndex[idemKey]; exists {
		return AdmitResult{Operation: m.operations[existingID], Deduplicated: true}, nil
	}

	now := m.now()
	opID := m.nextID("op")
	corrID := req.CorrelationID
	if corrID == "" {
		corrID = m.nextID("corr")
	}
	causID := req.CausationID
	if causID == "" {
		causID = corrID
	}
	prov := req.Provenance
	if prov == "" {
		prov = "vs01-ledger-admission"
	}

	op := OperationRecord{
		OperationID:           opID,
		SessionID:             req.SessionID,
		TenantRef:             sc.TenantRef,
		SubjectRef:            sc.SubjectRef,
		IdempotencyKey:        req.IdempotencyKey,
		DescriptorID:          req.DescriptorID,
		DescriptorDigest:      req.DescriptorDigest,
		FixtureDigest:         req.FixtureDigest,
		PolicyDigest:          req.PolicyDigest,
		ReleaseManifestDigest: req.ReleaseManifestDigest,
		FocusArtifactRef:      req.FocusArtifactRef,
		LookupKey:             req.LookupKey,
		State:                 toolsv1.OperationState_OPERATION_STATE_QUEUED,
		ReasonCode:            toolsv1.ReasonCode_REASON_CODE_OK,
		CorrelationID:         corrID,
		CausationID:           causID,
		StateVersion:          1,
		CreatedAt:             now,
		UpdatedAt:             now,
	}

	ev, err := m.appendEventAndOutboxLocked(op, session, toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_REQUESTED_V1,
		TopicOperationRequest, req.FocusArtifactRef, "", prov, toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_UNSPECIFIED, toolsv1.ReasonCode_REASON_CODE_OK)
	if err != nil {
		return AdmitResult{}, err
	}
	_ = ev

	m.operations[opID] = op
	m.idemIndex[idemKey] = opID
	return AdmitResult{Operation: op, Deduplicated: false}, nil
}

// ReserveInvocation re-checks session/consent/withdrawal and reserves a unique invocation_key fence.
func (m *MemoryStore) ReserveInvocation(_ context.Context, sc ServerContext, operationID, invocationKey, provenance string) (InvocationFence, error) {
	if err := sc.Validate(); err != nil {
		return InvocationFence{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	op, ok := m.operations[operationID]
	if !ok || op.TenantRef != sc.TenantRef {
		return InvocationFence{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "operation unavailable in tenant context")
	}
	if isTerminalOpState(op.State) {
		return InvocationFence{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_NONAUTHORITATIVE_MESSAGE, "cannot reserve terminal operation")
	}
	session, err := m.checkSessionAdmissibleLocked(sc, op.SessionID, true)
	if err != nil {
		return InvocationFence{}, err
	}

	fenceKey := sc.TenantRef + "|" + invocationKey
	if existing, exists := m.fences[fenceKey]; exists {
		if existing.OperationID != operationID {
			return InvocationFence{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_AMBIGUOUS_INVOCATION, "invocation_key bound to different operation")
		}
		return existing, nil
	}

	fence := InvocationFence{
		InvocationKey:       invocationKey,
		TenantRef:           sc.TenantRef,
		OperationID:         operationID,
		State:               "reserved",
		HostAttemptCount:    0,
		FixtureLogicalCount: 0,
		ReservedAt:          m.now(),
	}
	m.fences[fenceKey] = fence

	op.State = toolsv1.OperationState_OPERATION_STATE_RESERVED
	op.StateVersion++
	op.UpdatedAt = m.now()
	m.operations[operationID] = op

	if provenance == "" {
		provenance = "vs01-worker-reserve"
	}
	if _, err := m.appendEventAndOutboxLocked(op, session, toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_RESERVED_V1,
		TopicOperationReserved, "", "", provenance, toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_UNSPECIFIED, toolsv1.ReasonCode_REASON_CODE_OK); err != nil {
		return InvocationFence{}, err
	}
	return fence, nil
}

// MarkStarted re-checks session withdrawal immediately before spawn and records a host attempt.
func (m *MemoryStore) MarkStarted(_ context.Context, sc ServerContext, operationID, invocationKey, provenance string) (InvocationFence, error) {
	if err := sc.Validate(); err != nil {
		return InvocationFence{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	op, ok := m.operations[operationID]
	if !ok || op.TenantRef != sc.TenantRef {
		return InvocationFence{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "operation unavailable in tenant context")
	}
	if isTerminalOpState(op.State) {
		return InvocationFence{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_NONAUTHORITATIVE_MESSAGE, "cannot start terminal operation")
	}
	session, err := m.checkSessionAdmissibleLocked(sc, op.SessionID, true)
	if err != nil {
		return InvocationFence{}, err
	}

	fenceKey := sc.TenantRef + "|" + invocationKey
	fence, exists := m.fences[fenceKey]
	if !exists || fence.OperationID != operationID {
		return InvocationFence{}, newDomainError(toolsv1.ReasonCode_REASON_CODE_AMBIGUOUS_INVOCATION, "invocation fence not reserved")
	}

	fence.State = "running"
	fence.HostAttemptCount++
	m.fences[fenceKey] = fence

	op.State = toolsv1.OperationState_OPERATION_STATE_RUNNING
	op.StateVersion++
	op.UpdatedAt = m.now()
	m.operations[operationID] = op

	if provenance == "" {
		provenance = "vs01-worker-start"
	}
	if _, err := m.appendEventAndOutboxLocked(op, session, toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_STARTED_V1,
		TopicOperationStarted, "", "", provenance, toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_UNSPECIFIED, toolsv1.ReasonCode_REASON_CODE_OK); err != nil {
		return InvocationFence{}, err
	}
	return fence, nil
}

// RecordCompletion atomically records an encrypted artifact reference, enforces withdrawal-wins-race,
// appends terminal + receipt.created.v1 events, and projects a schema-valid RedactedReceipt.
func (m *MemoryStore) RecordCompletion(_ context.Context, sc ServerContext, in CompletionInput) (*toolsv1.RedactedReceipt, error) {
	if err := sc.Validate(); err != nil {
		return nil, err
	}
	if !artifactRefRe.MatchString(in.ArtifactRef) || !sha256Re.MatchString(in.ArtifactHash) {
		return nil, newDomainError(toolsv1.ReasonCode_REASON_CODE_REDACTION_FAILED, "invalid encrypted artifact reference or digest")
	}
	if in.FixtureLogicalCount > 1 {
		return nil, newDomainError(toolsv1.ReasonCode_REASON_CODE_AMBIGUOUS_INVOCATION, "fixture logical invocation count exceeded 1")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	op, ok := m.operations[in.OperationID]
	if !ok || op.TenantRef != sc.TenantRef {
		return nil, newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "operation unavailable in tenant context")
	}
	if existing, done := m.receipts[in.OperationID]; done {
		return proto.Clone(existing).(*toolsv1.RedactedReceipt), nil
	}

	session := m.sessions[op.SessionID]
	fenceKey := sc.TenantRef + "|" + in.InvocationKey
	fence, ok := m.fences[fenceKey]
	if !ok || fence.OperationID != in.OperationID {
		return nil, newDomainError(toolsv1.ReasonCode_REASON_CODE_AMBIGUOUS_INVOCATION, "missing invocation fence")
	}

	now := m.now()
	fence.State = "terminal"
	fence.FixtureLogicalCount = in.FixtureLogicalCount
	fence.ReconciledAt = &now
	m.fences[fenceKey] = fence

	prov := in.Provenance
	if prov == "" {
		prov = "vs01-worker-complete"
	}

	// Withdrawal-wins-race: if consent was withdrawn after spawn, suppress disclosure as WITHHELD.
	withdrawn := session.WithdrawnAt != nil || session.State == toolsv1.SessionState_SESSION_STATE_PAUSED_WITHDRAWN
	if withdrawn {
		op.State = toolsv1.OperationState_OPERATION_STATE_WITHHELD
		op.TerminalOutcome = toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_WITHHELD
		op.ReasonCode = toolsv1.ReasonCode_REASON_CODE_CONSENT_WITHDRAWN
		op.StateVersion++
		op.UpdatedAt = now
		m.operations[op.OperationID] = op

		if _, err := m.appendEventAndOutboxLocked(op, session, toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_CANCELLED_V1,
			TopicOperationTerminal, "", "", prov, op.TerminalOutcome, op.ReasonCode); err != nil {
			return nil, err
		}
		return m.finalizeReceiptLocked(op, session, fence, "", "", "", prov)
	}

	op.State = toolsv1.OperationState_OPERATION_STATE_CLOSED
	op.TerminalOutcome = toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_COMPLETED
	op.ReasonCode = toolsv1.ReasonCode_REASON_CODE_OK
	op.StateVersion++
	op.UpdatedAt = now
	m.operations[op.OperationID] = op

	if _, err := m.appendEventAndOutboxLocked(op, session, toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_COMPLETED_V1,
		TopicOperationTerminal, in.ArtifactRef, in.ArtifactHash, prov, op.TerminalOutcome, op.ReasonCode); err != nil {
		return nil, err
	}
	return m.finalizeReceiptLocked(op, session, fence, in.ArtifactRef, in.ArtifactHash, in.CheckpointRef, prov)
}

// RecordFailure transitions an operation to a classified terminal fault and projects a redacted receipt.
func (m *MemoryStore) RecordFailure(_ context.Context, sc ServerContext, in FailureInput) (*toolsv1.RedactedReceipt, error) {
	if err := sc.Validate(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	op, ok := m.operations[in.OperationID]
	if !ok || op.TenantRef != sc.TenantRef {
		return nil, newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "operation unavailable in tenant context")
	}
	if existing, done := m.receipts[in.OperationID]; done {
		return proto.Clone(existing).(*toolsv1.RedactedReceipt), nil
	}

	session := m.sessions[op.SessionID]
	var fence InvocationFence
	if in.InvocationKey != "" {
		if f, ok := m.fences[sc.TenantRef+"|"+in.InvocationKey]; ok {
			now := m.now()
			f.State = "terminal"
			f.ReconciledAt = &now
			m.fences[sc.TenantRef+"|"+in.InvocationKey] = f
			fence = f
		}
	}

	outcome := in.Outcome
	if outcome == toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_UNSPECIFIED {
		outcome = toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_FAILED
	}
	evType := toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_FAILED_V1
	opState := toolsv1.OperationState_OPERATION_STATE_FAILED
	if outcome == toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_CANCELLED {
		evType = toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_CANCELLED_V1
		opState = toolsv1.OperationState_OPERATION_STATE_CANCELLED
	} else if outcome == toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_WITHHELD {
		evType = toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_TOOL_CANCELLED_V1
		opState = toolsv1.OperationState_OPERATION_STATE_WITHHELD
	}

	op.State = opState
	op.TerminalOutcome = outcome
	op.ReasonCode = in.ReasonCode
	op.StateVersion++
	op.UpdatedAt = m.now()
	m.operations[op.OperationID] = op

	prov := in.Provenance
	if prov == "" {
		prov = "vs01-worker-failure"
	}
	if _, err := m.appendEventAndOutboxLocked(op, session, evType, TopicOperationTerminal, "", "", prov, outcome, in.ReasonCode); err != nil {
		return nil, err
	}
	return m.finalizeReceiptLocked(op, session, fence, "", "", "", prov)
}

func (m *MemoryStore) finalizeReceiptLocked(
	op OperationRecord,
	session SessionRecord,
	fence InvocationFence,
	artifactRef, artifactHash, checkpointRef, prov string,
) (*toolsv1.RedactedReceipt, error) {
	evList := m.events[op.OperationID]
	headHash := GenesisPriorEventHash
	if len(evList) > 0 {
		headHash = evList[len(evList)-1].GetEventHash()
	}

	receipt := &toolsv1.RedactedReceipt{
		Type:             ReceiptTypeV1,
		OperationId:      op.OperationID,
		SessionRef:       "session:" + op.SessionID,
		DescriptorId:     op.DescriptorID,
		DescriptorDigest: op.DescriptorDigest,
		FixtureDigest:    op.FixtureDigest,
		PolicyDigest:     op.PolicyDigest,
		Outcome:          op.TerminalOutcome,
		ReasonCode:       op.ReasonCode,
		ArtifactRef:      artifactRef,
		ArtifactHash:     artifactHash,
		EventHeadHash:    headHash,
		CheckpointRef:    checkpointRef,
		RetentionRef:     session.RetentionPolicyRef,
		AttemptSummary: &toolsv1.AttemptSummary{
			LogicalInvocations: fence.FixtureLogicalCount,
			HostAttempts:       fence.HostAttemptCount,
		},
		RedactionVersion: RedactionVersionV1,
	}

	raw, err := proto.Marshal(receipt)
	if err != nil {
		return nil, err
	}
	rcptHash := sha256.Sum256(raw)
	rcptDigest := "sha256:" + hex.EncodeToString(rcptHash[:])
	rcptRef := "receipt:" + op.OperationID

	ev, err := m.appendEventAndOutboxLocked(op, session, toolsv1.ToolsEventType_TOOLS_EVENT_TYPE_RECEIPT_CREATED_V1,
		TopicReceiptCreated, rcptRef, rcptDigest, prov, op.TerminalOutcome, op.ReasonCode)
	if err != nil {
		return nil, err
	}
	receipt.EventHeadHash = ev.GetEventHash()
	m.receipts[op.OperationID] = receipt
	return proto.Clone(receipt).(*toolsv1.RedactedReceipt), nil
}

func (m *MemoryStore) appendEventAndOutboxLocked(
	op OperationRecord,
	session SessionRecord,
	evType toolsv1.ToolsEventType,
	topic, dataRef, dataHash, prov string,
	outcome toolsv1.ReceiptOutcome,
	reason toolsv1.ReasonCode,
) (*toolsv1.RedactedToolEvent, error) {
	if err := ValidateOutboxTopic(topic); err != nil {
		return nil, err
	}
	existing := m.events[op.OperationID]
	prior := GenesisPriorEventHash
	if len(existing) > 0 {
		prior = existing[len(existing)-1].GetEventHash()
	}
	ev := &toolsv1.RedactedToolEvent{
		Id:               m.nextID("evt"),
		Source:           DefaultEventSource,
		EventType:        evType,
		SpecVersion:      EventSpecVersion,
		TimeUnixMs:       m.now().UnixMilli(),
		OperationId:      op.OperationID,
		CorrelationId:    op.CorrelationID,
		CausationId:      op.CausationID,
		Sequence:         uint64(len(existing) + 1),
		PolicyDigest:     op.PolicyDigest,
		DescriptorDigest: op.DescriptorDigest,
		FixtureDigest:    op.FixtureDigest,
		Classification:   session.Classification,
		RetentionRef:     session.RetentionPolicyRef,
		Provenance:       prov,
		DataRef:          dataRef,
		DataHash:         dataHash,
		PriorEventHash:   prior,
		TenantPartition:  ComputeTenantPartition(op.TenantRef),
		Outcome:          outcome,
		ReasonCode:       reason,
	}
	ev.EventHash = ComputeEventHash(ev)
	m.events[op.OperationID] = append(existing, ev)

	m.outbox = append(m.outbox, OutboxMessage{
		OutboxID:      m.nextID("outbox"),
		TenantRef:     op.TenantRef,
		OperationID:   op.OperationID,
		EventID:       ev.GetId(),
		Topic:         topic,
		PayloadDigest: ev.GetEventHash(),
		Event:         proto.Clone(ev).(*toolsv1.RedactedToolEvent),
		CreatedAt:     m.now(),
	})
	return ev, nil
}

func (m *MemoryStore) RecordInboxOnce(_ context.Context, key InboxKey) (bool, error) {
	if !tenantRefRe.MatchString(key.TenantRef) || len(key.Source) < 3 || len(key.EventID) < 8 {
		return false, newDomainError(toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, "invalid inbox deduplication key")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.inbox[key]; exists {
		return false, nil
	}
	m.inbox[key] = m.now()
	return true, nil
}

func (m *MemoryStore) GetOperation(_ context.Context, sc ServerContext, operationID string) (OperationRecord, *toolsv1.RedactedReceipt, error) {
	if err := sc.Validate(); err != nil {
		return OperationRecord{}, nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	op, ok := m.operations[operationID]
	if !ok || op.TenantRef != sc.TenantRef {
		return OperationRecord{}, nil, newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "operation unavailable in tenant context")
	}
	var rcpt *toolsv1.RedactedReceipt
	if r, exists := m.receipts[operationID]; exists {
		rcpt = proto.Clone(r).(*toolsv1.RedactedReceipt)
	}
	return op, rcpt, nil
}

func (m *MemoryStore) GetOperationEvents(_ context.Context, sc ServerContext, operationID string) ([]*toolsv1.RedactedToolEvent, error) {
	if err := sc.Validate(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	op, ok := m.operations[operationID]
	if !ok || op.TenantRef != sc.TenantRef {
		return nil, newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "operation unavailable in tenant context")
	}
	src := m.events[operationID]
	out := make([]*toolsv1.RedactedToolEvent, len(src))
	for i, ev := range src {
		out[i] = proto.Clone(ev).(*toolsv1.RedactedToolEvent)
	}
	return out, nil
}

func (m *MemoryStore) ListUnpublishedOutbox(_ context.Context, limit int) ([]OutboxMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	out := make([]OutboxMessage, 0, limit)
	for _, msg := range m.outbox {
		if msg.PublishedAt == nil {
			cp := msg
			cp.Event = proto.Clone(msg.Event).(*toolsv1.RedactedToolEvent)
			out = append(out, cp)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *MemoryStore) MarkOutboxPublished(_ context.Context, outboxID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.outbox {
		if m.outbox[i].OutboxID == outboxID {
			if m.outbox[i].PublishedAt == nil {
				now := m.now()
				m.outbox[i].PublishedAt = &now
				m.outbox[i].AttemptCount++
			}
			return nil
		}
	}
	return fmt.Errorf("outbox message %s not found", outboxID)
}

func (m *MemoryStore) IncrementOutboxAttempt(_ context.Context, outboxID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.outbox {
		if m.outbox[i].OutboxID == outboxID {
			m.outbox[i].AttemptCount++
			return nil
		}
	}
	return fmt.Errorf("outbox message %s not found", outboxID)
}
