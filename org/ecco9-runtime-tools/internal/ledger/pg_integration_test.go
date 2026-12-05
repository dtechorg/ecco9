package ledger

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
)

func TestPostgresRLSEndToEndLedgerAndOutbox(t *testing.T) {
	dsn := os.Getenv("ECCO9_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("set ECCO9_TEST_PG_DSN to run live WP-G1 Postgres RLS + WP-G3 ledger/outbox integration tests")
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		t.Fatalf("db.Ping: %v", err)
	}

	store := NewPostgresStore(db)
	ctx := context.Background()
	now := time.Now().UTC()

	scA := ServerContext{TenantRef: "tenant:it_alpha_" + newUUIDv4()[:8], SubjectRef: "subject:it_alice_" + newUUIDv4()[:8]}
	scB := ServerContext{TenantRef: "tenant:it_bravo_" + newUUIDv4()[:8], SubjectRef: "subject:it_bob_" + newUUIDv4()[:8]}

	sess1ID := newUUIDv4()
	consent1ID := newUUIDv4()
	if err := store.SeedConsentAndSession(ctx, consent1ID, SessionRecord{
		SessionID:          sess1ID,
		TenantRef:          scA.TenantRef,
		SubjectRef:         scA.SubjectRef,
		Purpose:            toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
		Classification:     "restricted_internal",
		RetentionPolicyRef: "retention:vs01_7d",
		ConsentReceiptRef:  "consent:it_rcpt_" + sess1ID[:8],
		ConsentVersion:     1,
		ConsentExpiresAt:   now.Add(24 * time.Hour),
		EffectCeiling:      toolsv1.EffectClass_EFFECT_CLASS_READ_ONLY,
		PolicyDigest:       testPolicyDigest,
		DescriptorDigest:   testDescriptorDigest,
		State:              toolsv1.SessionState_SESSION_STATE_PREPARED,
		StateVersion:       1,
	}); err != nil {
		t.Fatalf("SeedConsentAndSession #1: %v", err)
	}

	req := AdmitRequest{
		SessionID:             sess1ID,
		IdempotencyKey:        "it_idem_" + sess1ID[:8],
		DescriptorID:          FixedDescriptorID,
		DescriptorDigest:      testDescriptorDigest,
		FixtureDigest:         testFixtureDigest,
		PolicyDigest:          testPolicyDigest,
		ReleaseManifestDigest: testManifestDigest,
		FocusArtifactRef:      "artifact:focus/it_" + sess1ID[:8],
		LookupKey:             toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
	}

	// 1. Cross-tenant admission denied via PostgreSQL FORCE RLS + assert_session_admissible
	if _, err := store.AdmitOperation(ctx, scB, req); ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED {
		t.Fatalf("expected TENANT_DENIED for Tenant B on Tenant A session, got %v", err)
	}

	// 2. Idempotent admission under Tenant A
	res1, err := store.AdmitOperation(ctx, scA, req)
	if err != nil || res1.Deduplicated {
		t.Fatalf("AdmitOperation #1 failed: res=%+v err=%v", res1, err)
	}
	res2, err := store.AdmitOperation(ctx, scA, req)
	if err != nil || !res2.Deduplicated || res2.Operation.OperationID != res1.Operation.OperationID {
		t.Fatalf("AdmitOperation #2 expected dedupe of %s, got res=%+v err=%v", res1.Operation.OperationID, res2, err)
	}

	// 3. Reserve + crash-recovery double start + completion -> redacted receipt + hash chain
	invKey := "inv:pgit_" + strings.ReplaceAll(sess1ID, "-", "")
	if _, err := store.ReserveInvocation(ctx, scA, res1.Operation.OperationID, invKey, "pg-it-worker"); err != nil {
		t.Fatalf("ReserveInvocation: %v", err)
	}
	if _, err := store.MarkStarted(ctx, scA, res1.Operation.OperationID, invKey, "pg-it-worker-1"); err != nil {
		t.Fatalf("MarkStarted #1: %v", err)
	}
	fence, err := store.MarkStarted(ctx, scA, res1.Operation.OperationID, invKey, "pg-it-worker-2")
	if err != nil || fence.HostAttemptCount != 2 {
		t.Fatalf("MarkStarted #2 expected host_attempt_count=2, got %+v err=%v", fence, err)
	}

	rcpt, err := store.RecordCompletion(ctx, scA, CompletionInput{
		OperationID:         res1.Operation.OperationID,
		InvocationKey:       invKey,
		ArtifactRef:         "artifact:result/it_" + sess1ID[:8],
		ArtifactHash:        testArtifactHash,
		FixtureLogicalCount: 1,
		Provenance:          "pg-it-worker-2",
	})
	if err != nil {
		t.Fatalf("RecordCompletion: %v", err)
	}
	if rcpt.GetOutcome() != toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_COMPLETED ||
		rcpt.GetAttemptSummary().GetHostAttempts() != 2 ||
		rcpt.GetAttemptSummary().GetLogicalInvocations() != 1 {
		t.Fatalf("unexpected receipt: %+v", rcpt)
	}

	// Verify event chain read back from PostgreSQL + cross-tenant GetOperationEvents denial
	if _, err := store.GetOperationEvents(ctx, scB, res1.Operation.OperationID); ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED {
		t.Fatalf("expected TENANT_DENIED for Tenant B GetOperationEvents, got %v", err)
	}
	events, err := store.GetOperationEvents(ctx, scA, res1.Operation.OperationID)
	if err != nil {
		t.Fatalf("GetOperationEvents: %v", err)
	}
	if len(events) != 6 {
		t.Fatalf("expected 6 persisted PG events, got %d", len(events))
	}
	if err := VerifyEventChain(events); err != nil {
		t.Fatalf("VerifyEventChain failed on PostgreSQL rows: %v", err)
	}

	// 4. Outbox relay under FORCE RLS drains all 6 echo.tools.* rows, zero on second pass
	pub := &stubPublisher{}
	n1, err := store.RelayTenantOutbox(ctx, scA.TenantRef, 20, pub)
	if err != nil || n1 != 6 {
		t.Fatalf("expected 6 published outbox rows, got %d err=%v", n1, err)
	}
	n2, err := store.RelayTenantOutbox(ctx, scA.TenantRef, 20, pub)
	if err != nil || n2 != 0 {
		t.Fatalf("expected 0 outbox rows on second pass, got %d err=%v", n2, err)
	}
	// Verify Tenant B sees 0 of Tenant A's outbox rows
	nB, err := store.RelayTenantOutbox(ctx, scB.TenantRef, 20, pub)
	if err != nil || nB != 0 {
		t.Fatalf("expected 0 outbox rows under Tenant B, got %d err=%v", nB, err)
	}

	// Verify zero raw tenant/subject leakage in published outbox events & receipt
	rawRcpt, _ := json.Marshal(rcpt)
	if strings.Contains(string(rawRcpt), scA.TenantRef) || strings.Contains(string(rawRcpt), scA.SubjectRef) {
		t.Fatalf("raw tenant/subject leaked into Postgres RedactedReceipt")
	}

	// 5. Inbox deduplication in PostgreSQL
	ikey := InboxKey{TenantRef: scA.TenantRef, Source: "pg-it-gateway", EventID: "evt_" + sess1ID[:12]}
	if ok, err := store.RecordInboxOnce(ctx, ikey); err != nil || !ok {
		t.Fatalf("RecordInboxOnce #1: ok=%v err=%v", ok, err)
	}
	if ok, err := store.RecordInboxOnce(ctx, ikey); err != nil || ok {
		t.Fatalf("RecordInboxOnce #2 expected false, got ok=%v err=%v", ok, err)
	}

	// 6. Live PostgreSQL withdrawal-wins-race test
	sess2ID := newUUIDv4()
	if err := store.SeedConsentAndSession(ctx, newUUIDv4(), SessionRecord{
		SessionID:          sess2ID,
		TenantRef:          scA.TenantRef,
		SubjectRef:         scA.SubjectRef,
		Purpose:            toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
		Classification:     "restricted_internal",
		RetentionPolicyRef: "retention:vs01_7d",
		ConsentReceiptRef:  "consent:it_rcpt_" + sess2ID[:8],
		ConsentVersion:     1,
		ConsentExpiresAt:   now.Add(24 * time.Hour),
		EffectCeiling:      toolsv1.EffectClass_EFFECT_CLASS_READ_ONLY,
		PolicyDigest:       testPolicyDigest,
		DescriptorDigest:   testDescriptorDigest,
		State:              toolsv1.SessionState_SESSION_STATE_PREPARED,
		StateVersion:       1,
	}); err != nil {
		t.Fatalf("SeedConsentAndSession #2: %v", err)
	}
	req2 := req
	req2.SessionID = sess2ID
	req2.IdempotencyKey = "it_idem_" + sess2ID[:8]
	ad2, err := store.AdmitOperation(ctx, scA, req2)
	if err != nil {
		t.Fatalf("AdmitOperation #2: %v", err)
	}
	invKey2 := "inv:pgit_" + strings.ReplaceAll(sess2ID, "-", "")
	if _, err := store.ReserveInvocation(ctx, scA, ad2.Operation.OperationID, invKey2, "pg-it-w"); err != nil {
		t.Fatalf("ReserveInvocation #2: %v", err)
	}
	if _, err := store.MarkStarted(ctx, scA, ad2.Operation.OperationID, invKey2, "pg-it-w"); err != nil {
		t.Fatalf("MarkStarted #2: %v", err)
	}
	if err := store.WithdrawSession(ctx, scA, sess2ID, 1); err != nil {
		t.Fatalf("WithdrawSession: %v", err)
	}
	withheldRcpt, err := store.RecordCompletion(ctx, scA, CompletionInput{
		OperationID:         ad2.Operation.OperationID,
		InvocationKey:       invKey2,
		ArtifactRef:         "artifact:result/withheld_" + sess2ID[:8],
		ArtifactHash:        testArtifactHash,
		FixtureLogicalCount: 1,
	})
	if err != nil {
		t.Fatalf("RecordCompletion after withdrawal: %v", err)
	}
	if withheldRcpt.GetOutcome() != toolsv1.ReceiptOutcome_RECEIPT_OUTCOME_WITHHELD ||
		withheldRcpt.GetReasonCode() != toolsv1.ReasonCode_REASON_CODE_CONSENT_WITHDRAWN ||
		withheldRcpt.GetArtifactRef() != "" {
		t.Fatalf("expected WITHHELD receipt without artifact_ref, got %+v", withheldRcpt)
	}
}
