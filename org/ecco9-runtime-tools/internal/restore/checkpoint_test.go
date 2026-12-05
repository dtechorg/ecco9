package restore

import (
	"testing"

	"github.com/dtechorg/ecco9-runtime-tools/internal/ledger"
	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
)

const (
	testDigestA = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	testDigestB = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	testDigestC = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
)

func TestIsolatedCheckpointRestoreAndNegativeGuards(t *testing.T) {
	store := NewMemoryCheckpointStore()
	ctxA := ledger.ServerContext{TenantRef: "tenant:tenant_alpha_001", SubjectRef: "subject:subj_alpha_001"}
	ctxB := ledger.ServerContext{TenantRef: "tenant:tenant_bravo_002", SubjectRef: "subject:subj_bravo_002"}

	base, err := store.CreateCheckpoint(ctxA, CheckpointManifest{
		CheckpointRef:      "checkpoint:cp_base_0001",
		TenantRef:          ctxA.TenantRef,
		SubjectRef:         ctxA.SubjectRef,
		SessionID:          "11111111-1111-4111-8111-111111111111",
		OperationID:        "22222222-2222-4222-8222-222222222222",
		Kind:               "baseline",
		Purpose:            toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
		Classification:     "confidential_session",
		RetentionPolicyRef: "retention:vs01.30d",
		DescriptorDigest:   testDigestA,
		FixtureDigest:      testDigestB,
		PolicyDigest:       testDigestC,
		KeyRefClass:        "keyclass:kms.vs01.v1",
		State:              "CLOSED",
	}, []string{"CANARY_SECRET_X"})
	if err != nil {
		t.Fatalf("create baseline checkpoint failed: %v", err)
	}

	post, err := store.CreateCheckpoint(ctxA, CheckpointManifest{
		CheckpointRef:        "checkpoint:cp_post_0002",
		ParentCheckpointRef:  base.CheckpointRef,
		ParentCheckpointHash: base.ManifestHash,
		TenantRef:            ctxA.TenantRef,
		SubjectRef:           ctxA.SubjectRef,
		SessionID:            "11111111-1111-4111-8111-111111111111",
		OperationID:          "22222222-2222-4222-8222-222222222222",
		Kind:                 "post_invocation",
		Purpose:              toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
		Classification:       "confidential_session",
		RetentionPolicyRef:   "retention:vs01.30d",
		DescriptorDigest:     testDigestA,
		FixtureDigest:        testDigestB,
		PolicyDigest:         testDigestC,
		KeyRefClass:          "keyclass:kms.vs01.v1",
		State:                "CLOSED",
	}, []string{"CANARY_SECRET_X"})
	if err != nil {
		t.Fatalf("create chained post checkpoint failed: %v", err)
	}

	// 1. Positive: restore into a fresh, inactive, distinct target session succeeds
	res, err := store.RestoreIntoIsolatedSession(ctxA, RestoreRequest{
		CheckpointRef: post.CheckpointRef,
		TargetSession: ledger.SessionRecord{
			SessionID:  "33333333-3333-4333-8333-333333333333",
			TenantRef:  ctxA.TenantRef,
			SubjectRef: ctxA.SubjectRef,
			Purpose:    toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
			State:      toolsv1.SessionState_SESSION_STATE_DRAFT,
		},
		ExpectedPolicyDigest: testDigestC,
		ExpectedDescriptor:   testDigestA,
	})
	if err != nil {
		t.Fatalf("expected isolated restore to succeed, got %v", err)
	}
	if res.TargetSessionState != toolsv1.SessionState_SESSION_STATE_PREPARED {
		t.Fatalf("expected target state PREPARED, got %v", res.TargetSessionState)
	}

	// 2. Negative: active target session DENIED
	_, err = store.RestoreIntoIsolatedSession(ctxA, RestoreRequest{
		CheckpointRef: post.CheckpointRef,
		TargetSession: ledger.SessionRecord{
			SessionID:  "44444444-4444-4444-8444-444444444444",
			TenantRef:  ctxA.TenantRef,
			SubjectRef: ctxA.SubjectRef,
			Purpose:    toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
			State:      toolsv1.SessionState_SESSION_STATE_EXPLORING,
		},
	})
	if ledger.ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE {
		t.Fatalf("expected CHECKPOINT_INCOMPATIBLE for active session, got %v", err)
	}

	// 3. Negative: same source session DENIED
	_, err = store.RestoreIntoIsolatedSession(ctxA, RestoreRequest{
		CheckpointRef: post.CheckpointRef,
		TargetSession: ledger.SessionRecord{
			SessionID:  "11111111-1111-4111-8111-111111111111",
			TenantRef:  ctxA.TenantRef,
			SubjectRef: ctxA.SubjectRef,
			Purpose:    toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
			State:      toolsv1.SessionState_SESSION_STATE_DRAFT,
		},
	})
	if ledger.ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE {
		t.Fatalf("expected CHECKPOINT_INCOMPATIBLE for same session, got %v", err)
	}

	// 4. Negative: cross-tenant restore DENIED
	_, err = store.RestoreIntoIsolatedSession(ctxB, RestoreRequest{
		CheckpointRef: post.CheckpointRef,
		TargetSession: ledger.SessionRecord{
			SessionID:  "55555555-5555-4555-8555-555555555555",
			TenantRef:  ctxB.TenantRef,
			SubjectRef: ctxB.SubjectRef,
			Purpose:    toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
			State:      toolsv1.SessionState_SESSION_STATE_DRAFT,
		},
	})
	if ledger.ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED {
		t.Fatalf("expected TENANT_DENIED for cross-tenant restore, got %v", err)
	}
}
