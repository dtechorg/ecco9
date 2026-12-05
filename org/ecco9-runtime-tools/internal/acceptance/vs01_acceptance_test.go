package acceptance

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/dtechorg/ecco9-runtime-tools/internal/ledger"
	"github.com/dtechorg/ecco9-runtime-tools/internal/mcphost"
	"github.com/dtechorg/ecco9-runtime-tools/internal/redaction"
	"github.com/dtechorg/ecco9-runtime-tools/internal/restore"
	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
	_ "github.com/lib/pq"
)

type BoundedClaimVerdict struct {
	Schema                  string          `json:"schema"`
	ClaimCeiling            string          `json:"claim_ceiling"`
	MCPRevisionPinned       string          `json:"mcp_revision_pinned"`
	PostgresRLSVerified     bool            `json:"postgres_rls_verified"`
	FamiliesPassed          int             `json:"families_passed"`
	FamiliesTotal           int             `json:"families_total"`
	FamilyResults           map[string]bool `json:"family_results"`
	VerifiedEventChainDepth int             `json:"verified_event_chain_depth"`
	VerifiedAt              string          `json:"verified_at"`
}

func buildFixtureBinary(t *testing.T) (string, string) {
	t.Helper()
	binPath := filepath.Join(t.TempDir(), "fixture-echo-lookup")
	cmd := exec.Command("go", "build", "-o", binPath, "../../cmd/fixture-echo-lookup")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fixture-echo-lookup failed: %v\n%s", err, string(out))
	}
	raw, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatalf("read fixture binary: %v", err)
	}
	sum := sha256.Sum256(raw)
	return binPath, "sha256:" + hex.EncodeToString(sum[:])
}

func TestVS01SevenFamilyAcceptanceHarness(t *testing.T) {
	const (
		descriptorDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		policyDigest     = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		manifestDigest   = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
		artifactHash     = "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	)

	binPath, fixtureDigest := buildFixtureBinary(t)
	dedupePath := filepath.Join(t.TempDir(), "fixture-dedupe.json")
	results := map[string]bool{}
	sentinels := []string{
		"CANARY_SECRET_TOKEN_VS01_9921",
		"CANARY_USER_NARRATIVE_PRIVATE_8842",
		"CANARY_ENCRYPTION_KEY_MATERIAL_7731",
	}

	ctx := context.Background()
	now := time.Now().UTC()
	ctxA := ledger.ServerContext{TenantRef: "tenant:tenant_vs01_alpha", SubjectRef: "subject:subj_vs01_alpha"}
	ctxB := ledger.ServerContext{TenantRef: "tenant:tenant_vs01_bravo", SubjectRef: "subject:subj_vs01_bravo"}
	store := ledger.NewMemoryStore(func() time.Time { return now })

	// ------------------------------------------------------------------
	// VS01-01: SESSION_CONSENT_TENANCY
	// ------------------------------------------------------------------
	sessionA := ledger.SessionRecord{
		SessionID:          "10000000-0000-4000-8000-000000000001",
		TenantRef:          ctxA.TenantRef,
		SubjectRef:         ctxA.SubjectRef,
		Purpose:            toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
		Classification:     "confidential_session",
		RetentionPolicyRef: "retention:vs01.30d",
		ConsentReceiptRef:  "consent:vs01.alpha.001",
		ConsentVersion:     1,
		ConsentExpiresAt:   now.Add(2 * time.Hour),
		DispositionState:   toolsv1.DispositionState_DISPOSITION_STATE_NONE,
		EffectCeiling:      toolsv1.EffectClass_EFFECT_CLASS_READ_ONLY,
		PolicyDigest:       policyDigest,
		DescriptorDigest:   descriptorDigest,
		State:              toolsv1.SessionState_SESSION_STATE_PREPARED,
		StateVersion:       1,
	}
	if err := store.PutSession(ctx, sessionA); err != nil {
		t.Fatalf("VS01-01 put session failed: %v", err)
	}
	// Cross-tenant admission MUST be denied
	_, crossErr := store.AdmitOperation(ctx, ctxB, ledger.AdmitRequest{
		SessionID:             sessionA.SessionID,
		IdempotencyKey:        "idem-cross-tenant-001",
		DescriptorID:          ledger.FixedDescriptorID,
		DescriptorDigest:      descriptorDigest,
		FixtureDigest:         fixtureDigest,
		PolicyDigest:          policyDigest,
		ReleaseManifestDigest: manifestDigest,
		FocusArtifactRef:      "artifact:focus/vs01/001",
		LookupKey:             toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
	})
	if ledger.ReasonOf(crossErr) != toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED {
		t.Fatalf("VS01-01 expected TENANT_DENIED, got %v", crossErr)
	}
	results["VS01-01_SESSION_CONSENT_TENANCY"] = true

	// ------------------------------------------------------------------
	// VS01-02: CLOSED_DESCRIPTOR_ZERO_SPAWN
	// ------------------------------------------------------------------
	host := mcphost.NewHost(mcphost.Config{
		BinaryPath:       binPath,
		ExpectedSHA256:   fixtureDigest,
		DedupeStatePath:  dedupePath,
		HandshakeTimeout: 3 * time.Second,
		CallTimeout:      5 * time.Second,
	})
	_, descErr := host.Execute(ctx, mcphost.CallInput{
		InvocationKey: "inv:vs01_denied_000000000001",
		LookupKey:     toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_UNSPECIFIED,
	})
	if mcphost.ReasonOf(descErr) != toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR {
		t.Fatalf("VS01-02 expected UNSUPPORTED_SELECTOR, got %v", descErr)
	}
	if host.SpawnCount() != 0 {
		t.Fatalf("VS01-02 expected zero spawns on denied selector, got %d", host.SpawnCount())
	}
	// Also verify ledger rejects non-fixed descriptor IDs
	_, badDescErr := store.AdmitOperation(ctx, ctxA, ledger.AdmitRequest{
		SessionID:             sessionA.SessionID,
		IdempotencyKey:        "idem-bad-descriptor-001",
		DescriptorID:          "unknown.shell.exec@v1",
		DescriptorDigest:      descriptorDigest,
		FixtureDigest:         fixtureDigest,
		PolicyDigest:          policyDigest,
		ReleaseManifestDigest: manifestDigest,
		FocusArtifactRef:      "artifact:focus/vs01/001",
		LookupKey:             toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
	})
	if ledger.ReasonOf(badDescErr) != toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR {
		t.Fatalf("VS01-02 expected UNSUPPORTED_SELECTOR on unknown descriptor, got %v", badDescErr)
	}
	results["VS01-02_CLOSED_DESCRIPTOR_ZERO_SPAWN"] = true

	// ------------------------------------------------------------------
	// VS01-03 & VS01-04: DURABLE_LINEAGE_REPLAY + MCP_HOST_CONFINEMENT
	// ------------------------------------------------------------------
	admitRes, err := store.AdmitOperation(ctx, ctxA, ledger.AdmitRequest{
		SessionID:             sessionA.SessionID,
		IdempotencyKey:        "idem-vs01-accept-001",
		DescriptorID:          ledger.FixedDescriptorID,
		DescriptorDigest:      descriptorDigest,
		FixtureDigest:         fixtureDigest,
		PolicyDigest:          policyDigest,
		ReleaseManifestDigest: manifestDigest,
		FocusArtifactRef:      "artifact:focus/vs01/001",
		LookupKey:             toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
	})
	if err != nil {
		t.Fatalf("VS01-03 admit failed: %v", err)
	}
	dupRes, err := store.AdmitOperation(ctx, ctxA, ledger.AdmitRequest{
		SessionID:             sessionA.SessionID,
		IdempotencyKey:        "idem-vs01-accept-001",
		DescriptorID:          ledger.FixedDescriptorID,
		DescriptorDigest:      descriptorDigest,
		FixtureDigest:         fixtureDigest,
		PolicyDigest:          policyDigest,
		ReleaseManifestDigest: manifestDigest,
		FocusArtifactRef:      "artifact:focus/vs01/001",
		LookupKey:             toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
	})
	if err != nil || !dupRes.Deduplicated || dupRes.Operation.OperationID != admitRes.Operation.OperationID {
		t.Fatalf("VS01-03 idempotency dedupe failed: %+v err=%v", dupRes, err)
	}

	invKey := "inv:vs01_accept_000000000001"
	if _, err := store.ReserveInvocation(ctx, ctxA, admitRes.Operation.OperationID, invKey, "vs01-acceptance"); err != nil {
		t.Fatalf("VS01-03 reserve invocation failed: %v", err)
	}
	if _, err := store.MarkStarted(ctx, ctxA, admitRes.Operation.OperationID, invKey, "vs01-acceptance"); err != nil {
		t.Fatalf("VS01-03 mark started failed: %v", err)
	}

	invokeRes, err := host.Execute(ctx, mcphost.CallInput{
		InvocationKey: invKey,
		LookupKey:     toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
	})
	if err != nil {
		t.Fatalf("VS01-04 MCP confined fixture call failed: %v", err)
	}
	if invokeRes.LogicalInvocations != 1 || invokeRes.SecretCanarySeen {
		t.Fatalf("VS01-04 unexpected MCP result: %+v", invokeRes)
	}
	// Verify tampered digest prevents spawn (zero spawns)
	tamperedHost := mcphost.NewHost(mcphost.Config{
		BinaryPath:       binPath,
		ExpectedSHA256:   "sha256:0000000000000000000000000000000000000000000000000000000000000000",
		DedupeStatePath:  dedupePath,
		HandshakeTimeout: 3 * time.Second,
		CallTimeout:      5 * time.Second,
	})
	if _, err := tamperedHost.Execute(ctx, mcphost.CallInput{
		InvocationKey: "inv:vs01_tamper_000000000001",
		LookupKey:     toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
	}); mcphost.ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_FIXTURE_DIGEST_MISMATCH || tamperedHost.SpawnCount() != 0 {
		t.Fatalf("VS01-04 tampered binary must fail closed with 0 spawns, err=%v spawns=%d", err, tamperedHost.SpawnCount())
	}

	receipt, err := store.RecordCompletion(ctx, ctxA, ledger.CompletionInput{
		OperationID:         admitRes.Operation.OperationID,
		InvocationKey:       invKey,
		ArtifactRef:         "artifact:result/vs01/001",
		ArtifactHash:        artifactHash,
		CheckpointRef:       "checkpoint:vs01_post_0001",
		FixtureLogicalCount: invokeRes.LogicalInvocations,
		Provenance:          "vs01-acceptance",
	})
	if err != nil {
		t.Fatalf("VS01-03 complete operation failed: %v", err)
	}
	events, err := store.GetOperationEvents(ctx, ctxA, admitRes.Operation.OperationID)
	if err != nil || len(events) < 4 {
		t.Fatalf("VS01-03 expected >=4 hash-chained events, got %d err=%v", len(events), err)
	}
	results["VS01-03_DURABLE_LINEAGE_REPLAY"] = true
	results["VS01-04_MCP_HOST_CONFINEMENT"] = true

	// ------------------------------------------------------------------
	// VS01-05: REDACTION_SENTINEL_ABSENCE (WP-G7)
	// ------------------------------------------------------------------
	proj, err := redaction.ProjectReceipt(receipt)
	if err != nil {
		t.Fatalf("VS01-05 receipt projection failed: %v", err)
	}
	span := redaction.TelemetryRecord{
		Channel: "span",
		Attributes: map[string]string{
			"service":        "ecco9-runtime-tools",
			"operation_type": "tool.invoke",
			"status":         "completed",
			"effect_class":   "read_only",
			"descriptor_id":  ledger.FixedDescriptorID,
			"mcp_revision":   mcphost.PinnedProtocolVersion,
		},
		Message: "vs01 operation completed with redacted receipt",
	}
	if err := redaction.ValidateTelemetryLabels(span.Attributes); err != nil {
		t.Fatalf("VS01-05 telemetry label allowlist failed: %v", err)
	}
	outboxMsgs, err := store.ListUnpublishedOutbox(ctx, 20)
	if err != nil {
		t.Fatalf("VS01-05 list outbox failed: %v", err)
	}
	if err := redaction.AssertNoSentinelLeakage(sentinels, span, proj, events, outboxMsgs); err != nil {
		t.Fatalf("VS01-05 sentinel leak detected: %v", err)
	}
	results["VS01-05_REDACTION_SENTINEL_ABSENCE"] = true

	// ------------------------------------------------------------------
	// VS01-06: CHECKPOINT_ISOLATED_RESTORE (WP-RESTORE)
	// ------------------------------------------------------------------
	cpStore := restore.NewMemoryCheckpointStore()
	cp, err := cpStore.CreateCheckpoint(ctxA, restore.CheckpointManifest{
		CheckpointRef:      "checkpoint:vs01_post_0001",
		TenantRef:          ctxA.TenantRef,
		SubjectRef:         ctxA.SubjectRef,
		SessionID:          sessionA.SessionID,
		OperationID:        admitRes.Operation.OperationID,
		Kind:               "post_invocation",
		Purpose:            toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
		Classification:     "confidential_session",
		RetentionPolicyRef: "retention:vs01.30d",
		DescriptorDigest:   descriptorDigest,
		FixtureDigest:      fixtureDigest,
		PolicyDigest:       policyDigest,
		KeyRefClass:        "keyclass:kms.vs01.v1",
		State:              "CLOSED",
	}, sentinels)
	if err != nil {
		t.Fatalf("VS01-06 create checkpoint failed: %v", err)
	}
	restoreRes, err := cpStore.RestoreIntoIsolatedSession(ctxA, restore.RestoreRequest{
		CheckpointRef: cp.CheckpointRef,
		TargetSession: ledger.SessionRecord{
			SessionID:  "10000000-0000-4000-8000-000000000099",
			TenantRef:  ctxA.TenantRef,
			SubjectRef: ctxA.SubjectRef,
			Purpose:    toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
			State:      toolsv1.SessionState_SESSION_STATE_DRAFT,
		},
		ExpectedPolicyDigest: policyDigest,
		ExpectedDescriptor:   descriptorDigest,
	})
	if err != nil || restoreRes.TargetSessionState != toolsv1.SessionState_SESSION_STATE_PREPARED {
		t.Fatalf("VS01-06 isolated restore failed: res=%+v err=%v", restoreRes, err)
	}

	// Optional live PostgreSQL 16 FORCE RLS checkpoint verification when ECCO9_TEST_PG_DSN is set
	pgVerified := false
	if dsn := os.Getenv("ECCO9_TEST_PG_DSN"); dsn != "" {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			t.Fatalf("VS01-06 open PG16 failed: %v", err)
		}
		defer db.Close()
		pgLedger := ledger.NewPostgresStore(db)
		suffix := time.Now().UTC().Format("150405000")
		pgSessionID := "90000000-0000-4000-8000-" + fmtSuffixHex12(suffix)
		pgConsentID := "91000000-0000-4000-8000-" + fmtSuffixHex12(suffix)
		pgSession := sessionA
		pgSession.SessionID = pgSessionID
		pgSession.ConsentReceiptRef = "consent:vs01.pg." + suffix
		if err := pgLedger.SeedConsentAndSession(ctx, pgConsentID, pgSession); err != nil {
			t.Fatalf("VS01-06 PG16 seed session failed: %v", err)
		}
		pgAdmit, err := pgLedger.AdmitOperation(ctx, ctxA, ledger.AdmitRequest{
			SessionID:             pgSessionID,
			IdempotencyKey:        "idem-vs01-pg-cp-" + suffix,
			DescriptorID:          ledger.FixedDescriptorID,
			DescriptorDigest:      descriptorDigest,
			FixtureDigest:         fixtureDigest,
			PolicyDigest:          policyDigest,
			ReleaseManifestDigest: manifestDigest,
			FocusArtifactRef:      "artifact:focus/vs01/pg" + suffix,
			LookupKey:             toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
		})
		if err != nil {
			t.Fatalf("VS01-06 PG16 admit failed: %v", err)
		}
		pgCPStore := restore.NewPostgresCheckpointStore(db)
		pgCPRef := "checkpoint:pg_vs01_" + suffix
		_, err = pgCPStore.CreateCheckpoint(ctx, ctxA, restore.CheckpointManifest{
			CheckpointRef:      pgCPRef,
			TenantRef:          ctxA.TenantRef,
			SubjectRef:         ctxA.SubjectRef,
			SessionID:          pgSessionID,
			OperationID:        pgAdmit.Operation.OperationID,
			Kind:               "post_invocation",
			Purpose:            toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
			Classification:     "confidential_session",
			RetentionPolicyRef: "retention:vs01.30d",
			DescriptorDigest:   descriptorDigest,
			FixtureDigest:      fixtureDigest,
			PolicyDigest:       policyDigest,
			KeyRefClass:        "keyclass:kms.vs01.v1",
			State:              "CLOSED",
		}, sentinels)
		if err != nil {
			t.Fatalf("VS01-06 PG16 create checkpoint under RLS failed: %v", err)
		}
		// Tenant B MUST NOT see Tenant A's checkpoint under FORCE ROW LEVEL SECURITY
		if _, err := pgCPStore.LoadAndRestoreIsolated(ctx, ctxB, restore.RestoreRequest{
			CheckpointRef: pgCPRef,
			TargetSession: ledger.SessionRecord{
				SessionID:  "92000000-0000-4000-8000-" + fmtSuffixHex12(suffix),
				TenantRef:  ctxB.TenantRef,
				SubjectRef: ctxB.SubjectRef,
				Purpose:    toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
				State:      toolsv1.SessionState_SESSION_STATE_DRAFT,
			},
		}); ledger.ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED {
			t.Fatalf("VS01-06 PG16 RLS failed to hide cross-tenant checkpoint: err=%v", err)
		}
		// Tenant A isolated restore into fresh DRAFT session MUST succeed
		if _, err := pgCPStore.LoadAndRestoreIsolated(ctx, ctxA, restore.RestoreRequest{
			CheckpointRef: pgCPRef,
			TargetSession: ledger.SessionRecord{
				SessionID:  "93000000-0000-4000-8000-" + fmtSuffixHex12(suffix),
				TenantRef:  ctxA.TenantRef,
				SubjectRef: ctxA.SubjectRef,
				Purpose:    toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION,
				State:      toolsv1.SessionState_SESSION_STATE_DRAFT,
			},
			ExpectedPolicyDigest: policyDigest,
			ExpectedDescriptor:   descriptorDigest,
		}); err != nil {
			t.Fatalf("VS01-06 PG16 isolated restore failed: %v", err)
		}
		pgVerified = true
	}
	results["VS01-06_CHECKPOINT_ISOLATED_RESTORE"] = true

	// ------------------------------------------------------------------
	// VS01-07: INDEPENDENT_REPLAY_AND_CLAIM_BOUNDARY
	// ------------------------------------------------------------------
	if err := ledger.VerifyEventChain(events); err != nil {
		t.Fatalf("VS01-07 event hash chain verification failed: %v", err)
	}
	if receipt.GetEventHeadHash() != events[len(events)-1].GetEventHash() {
		t.Fatalf("VS01-07 receipt head hash %s != final event hash %s", receipt.GetEventHeadHash(), events[len(events)-1].GetEventHash())
	}
	results["VS01-07_INDEPENDENT_REPLAY_AND_CLAIM_BOUNDARY"] = true

	verdict := BoundedClaimVerdict{
		Schema:                  "ecco9.vs01.acceptance-verdict/v1",
		ClaimCeiling:            "read_only_development_evidence_only",
		MCPRevisionPinned:       mcphost.PinnedProtocolVersion,
		PostgresRLSVerified:     pgVerified,
		FamiliesPassed:          len(results),
		FamiliesTotal:           7,
		FamilyResults:           results,
		VerifiedEventChainDepth: len(events),
		VerifiedAt:              time.Now().UTC().Format(time.RFC3339),
	}
	out, _ := json.MarshalIndent(verdict, "", "  ")
	t.Logf("VS-01 Acceptance Verdict:\n%s", string(out))
}

func fmtSuffixHex12(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:6])
}
