package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
)

const (
	testPolicyDigest     = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testDescriptorDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	testFixtureDigest    = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	testManifestDigest   = "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	testArtifactHash     = "sha256:eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
)

type stubPublisher struct {
	failFirst int
	calls     int
	published []string
	events    []*toolsv1.RedactedToolEvent
}

func (p *stubPublisher) PublishRedacted(_ context.Context, topic string, ev *toolsv1.RedactedToolEvent) error {
	p.calls++
	if p.calls <= p.failFirst {
		return errors.New("transient transport failure")
	}
	p.published = append(p.published, topic+":"+ev.GetId())
	p.events = append(p.events, ev)
	return nil
}

func seedPreparedSession(t *testing.T, store *MemoryStore, now time.Time) (ServerContext, SessionRecord) {
	t.Helper()
	sc := ServerContext{TenantRef: "tenant:alpha_0001", SubjectRef: "subject:alice_0001"}
	sess := SessionRecord{
		SessionID:          "sess-0001",
		TenantRef:          sc.TenantRef,
		SubjectRef:         sc.SubjectRef,
		Purpose:            toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
		Classification:     "restricted_internal",
		RetentionPolicyRef: "retention:vs01_7d",
		ConsentReceiptRef:  "consent:rcpt_0001",
		ConsentVersion:     1,
		ConsentExpiresAt:   now.Add(24 * time.Hour),
		DispositionState:   toolsv1.DispositionState_DISPOSITION_STATE_NONE,
		EffectCeiling:      toolsv1.EffectClass_EFFECT_CLASS_READ_ONLY,
		PolicyDigest:       testPolicyDigest,
		DescriptorDigest:   testDescriptorDigest,
		State:              toolsv1.SessionState_SESSION_STATE_PREPARED,
		StateVersion:       1,
	}
	if err := store.PutSession(context.Background(), sess); err != nil {
		t.Fatalf("PutSession: %v", err)
	}
	return sc, sess
}

func validAdmitReq() AdmitRequest {
	return AdmitRequest{
		SessionID:             "sess-0001",
		IdempotencyKey:        "idem_key_0001",
		DescriptorID:          FixedDescriptorID,
		DescriptorDigest:      testDescriptorDigest,
		FixtureDigest:         testFixtureDigest,
		PolicyDigest:          testPolicyDigest,
		ReleaseManifestDigest: testManifestDigest,
		FocusArtifactRef:      "artifact:focus/opaque_0001",
		LookupKey:             toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
	}
}

func TestEndToEndLedgerIdempotencyHashChainAndOutboxRelay(t *testing.T) {
	now := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)
	store := NewMemoryStore(func() time.Time { return now })
	ctx := context.Background()
	sc, _ := seedPreparedSession(t, store, now)

	// 1. Admit operation once and replay duplicate request
	res1, err := store.AdmitOperation(ctx, sc, validAdmitReq())
	if err != nil {
		t.Fatalf("AdmitOperation #1 failed: %v", err)
	}
	if res1.Deduplicated {
		t.Fatalf("expected first admission not deduplicated")
	}

	res2, err := store.AdmitOperation(ctx, sc, validAdmitReq())
	if err != nil {
		t.Fatalf("AdmitOperation #2 failed: %v", err)
	}
	if !res2.Deduplicated || res2.Operation.OperationID != res1.Operation.OperationID {
		t.Fatalf("expected deduplicated same operation_id, got %+v", res2)
	}

	// Outbox must contain only 1 tool.requested.v1 event
	pending, err := store.ListUnpublishedOutbox(ctx, 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("expected 1 outbox row after duplicate admit, got %d (err=%v)", len(pending), err)
	}

	// 2. Reserve + crash-recovery retry (2 host attempts, 1 logical fixture lookup)
	invKey := "inv:0123456789abcdef0123456789abcdef"
	if _, err := store.ReserveInvocation(ctx, sc, res1.Operation.OperationID, invKey, "worker-a"); err != nil {
		t.Fatalf("ReserveInvocation: %v", err)
	}
	if _, err := store.MarkStarted(ctx, sc, res1.Operation.OperationID, invKey, "worker-a"); err != nil {
		t.Fatalf("MarkStarted #1: %v", err)
	}
	fence, err := store.MarkStarted(ctx, sc, res1.Operation.OperationID, invKey, "worker-b-recovery")
	if err != nil {
		t.Fatalf("MarkStarted #2: %v", err)
	}
	if fence.HostAttemptCount != 2 {
		t.Fatalf("expected host_attempt_count=2, got %d", fence.HostAttemptCount)
	}

	// 3. Complete and verify receipt + event chain
	rcpt, err := store.RecordCompletion(ctx, sc, CompletionInput{
		OperationID:         res1.Operation.OperationID,
		InvocationKey:       invKey,
		ArtifactRef:         "artifact:result/opaque_0001",
		ArtifactHash:        testArtifactHash,
		CheckpointRef:       "checkpoint:closed_0001",
		FixtureLogicalCount: 1,
		Provenance:          "worker-b-recovery",
	})
	if err != nil {
		t.Fatalf("RecordCompletion: %v", err)
	}
	if rcpt.GetOutcome() != toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_COMPLETED ||
		rcpt.GetAttemptSummary().GetLogicalInvocations() != 1 ||
		rcpt.GetAttemptSummary().GetHostAttempts() != 2 {
		t.Fatalf("unexpected receipt: %+v", rcpt)
	}

	events, err := store.GetOperationEvents(ctx, sc, res1.Operation.OperationID)
	if err != nil {
		t.Fatalf("GetOperationEvents: %v", err)
	}
	if len(events) != 6 {
		t.Fatalf("expected 6 chained events (requested, reserved, started x2, completed, receipt), got %d", len(events))
	}
	if err := VerifyEventChain(events); err != nil {
		t.Fatalf("VerifyEventChain failed: %v", err)
	}
	if rcpt.GetEventHeadHash() != events[len(events)-1].GetEventHash() {
		t.Fatalf("receipt event_head_hash mismatch")
	}

	// 4. Outbox relay with transient failure then idempotent retry
	pub := &stubPublisher{failFirst: 1}
	relay := NewOutboxRelay(store, pub, 10)
	okCount, failCount, err := relay.RelayOnce(ctx)
	if err != nil || failCount != 1 || okCount != 5 {
		t.Fatalf("expected 5 published and 1 transient fail on pass 1, got ok=%d fail=%d err=%v", okCount, failCount, err)
	}
	okCount, failCount, err = relay.RelayOnce(ctx)
	if err != nil || failCount != 0 || okCount != 1 {
		t.Fatalf("expected remaining 1 published on retry pass 2, got ok=%d fail=%d err=%v", okCount, failCount, err)
	}
	// Third pass is a no-op
	okCount, failCount, err = relay.RelayOnce(ctx)
	if err != nil || okCount != 0 || failCount != 0 {
		t.Fatalf("expected empty outbox on pass 3, got ok=%d fail=%d err=%v", okCount, failCount, err)
	}

	// 5. Redaction check: raw tenant_ref and subject_ref must NEVER appear in events or receipt
	rawReceipt, _ := json.Marshal(rcpt)
	if strings.Contains(string(rawReceipt), sc.TenantRef) || strings.Contains(string(rawReceipt), sc.SubjectRef) {
		t.Fatalf("raw tenant/subject identifier leaked into RedactedReceipt")
	}
	for _, ev := range pub.events {
		rawEv, _ := json.Marshal(ev)
		if strings.Contains(string(rawEv), sc.TenantRef) || strings.Contains(string(rawEv), sc.SubjectRef) {
			t.Fatalf("raw tenant/subject identifier leaked into RedactedToolEvent")
		}
	}
}

func TestCrossTenantDenialAndSelectorRejection(t *testing.T) {
	now := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)
	store := NewMemoryStore(func() time.Time { return now })
	ctx := context.Background()
	scA, _ := seedPreparedSession(t, store, now)
	scB := ServerContext{TenantRef: "tenant:bravo_0002", SubjectRef: "subject:bob_0002"}

	// Foreign tenant admission rejected
	if _, err := store.AdmitOperation(ctx, scB, validAdmitReq()); ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED {
		t.Fatalf("expected TENANT_DENIED for foreign tenant, got %v", err)
	}

	// Caller attempting to pick an arbitrary descriptor rejected before admission
	badReq := validAdmitReq()
	badReq.DescriptorID = "shell.exec@v1"
	if _, err := store.AdmitOperation(ctx, scA, badReq); ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR {
		t.Fatalf("expected UNSUPPORTED_SELECTOR for arbitrary descriptor, got %v", err)
	}

	// Admit under Tenant A and confirm Tenant B cannot read operation or events
	res, err := store.AdmitOperation(ctx, scA, validAdmitReq())
	if err != nil {
		t.Fatalf("AdmitOperation: %v", err)
	}
	if _, _, err := store.GetOperation(ctx, scB, res.Operation.OperationID); ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED {
		t.Fatalf("expected TENANT_DENIED on cross-tenant GetOperation, got %v", err)
	}
	if _, err := store.GetOperationEvents(ctx, scB, res.Operation.OperationID); ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED {
		t.Fatalf("expected TENANT_DENIED on cross-tenant GetOperationEvents, got %v", err)
	}
}

func TestWithdrawalWinsRaceAndInboxDeduplication(t *testing.T) {
	now := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)
	store := NewMemoryStore(func() time.Time { return now })
	ctx := context.Background()
	sc, _ := seedPreparedSession(t, store, now)

	res, err := store.AdmitOperation(ctx, sc, validAdmitReq())
	if err != nil {
		t.Fatalf("AdmitOperation: %v", err)
	}
	invKey := "inv:fedcba9876543210fedcba9876543210"
	if _, err := store.ReserveInvocation(ctx, sc, res.Operation.OperationID, invKey, "worker"); err != nil {
		t.Fatalf("ReserveInvocation: %v", err)
	}
	if _, err := store.MarkStarted(ctx, sc, res.Operation.OperationID, invKey, "worker"); err != nil {
		t.Fatalf("MarkStarted: %v", err)
	}

	// Withdraw consent AFTER spawn -> completion MUST be withheld, never completed disclosure
	if _, err := store.WithdrawSession(ctx, sc, "sess-0001", 1); err != nil {
		t.Fatalf("WithdrawSession: %v", err)
	}
	rcpt, err := store.RecordCompletion(ctx, sc, CompletionInput{
		OperationID:         res.Operation.OperationID,
		InvocationKey:       invKey,
		ArtifactRef:         "artifact:result/opaque_withheld",
		ArtifactHash:        testArtifactHash,
		FixtureLogicalCount: 1,
	})
	if err != nil {
		t.Fatalf("RecordCompletion after withdrawal: %v", err)
	}
	if rcpt.GetOutcome() != toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_WITHHELD ||
		rcpt.GetReasonCode() != toolsv1.ReasonCode_REASON_CODE_CONSENT_WITHDRAWN ||
		rcpt.GetArtifactRef() != "" {
		t.Fatalf("expected WITHHELD receipt without artifact disclosure, got %+v", rcpt)
	}

	// Subsequent admission on withdrawn session fails with CONSENT_WITHDRAWN
	nextReq := validAdmitReq()
	nextReq.IdempotencyKey = "idem_key_0002"
	if _, err := store.AdmitOperation(ctx, sc, nextReq); ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_CONSENT_WITHDRAWN {
		t.Fatalf("expected CONSENT_WITHDRAWN after withdrawal, got %v", err)
	}

	// Inbox deduplication
	key := InboxKey{TenantRef: sc.TenantRef, Source: "gateway", EventID: "evt_00000001"}
	first, err := store.RecordInboxOnce(ctx, key)
	if err != nil || !first {
		t.Fatalf("expected first inbox insert true, got %v (err=%v)", first, err)
	}
	second, err := store.RecordInboxOnce(ctx, key)
	if err != nil || second {
		t.Fatalf("expected duplicate inbox insert false, got %v (err=%v)", second, err)
	}
}
