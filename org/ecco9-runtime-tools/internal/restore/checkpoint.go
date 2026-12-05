package restore

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sync"
	"time"

	"github.com/dtechorg/ecco9-runtime-tools/internal/ledger"
	"github.com/dtechorg/ecco9-runtime-tools/internal/redaction"
	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
)

const CompatibilityVersionV1 = "v1.0"

var (
	checkpointRefRe = regexp.MustCompile(`^checkpoint:[a-zA-Z0-9_.:-]{8,128}$`)
	sha256Re        = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	keyRefClassRe   = regexp.MustCompile(`^keyclass:[a-z0-9_.-]{3,64}$`)
	retentionRe     = regexp.MustCompile(`^retention:[a-zA-Z0-9_.-]{3,64}$`)
	validKinds      = map[string]struct{}{
		"baseline":        {},
		"pre_invocation":  {},
		"post_invocation": {},
		"closed":          {},
	}
)

// CheckpointManifest mirrors ecco9_tools.checkpoints (opaque encrypted refs only; zero key material).
type CheckpointManifest struct {
	CheckpointRef        string
	ParentCheckpointRef  string
	ParentCheckpointHash string
	TenantRef            string
	SubjectRef           string
	SessionID            string
	OperationID          string
	Kind                 string // baseline | pre_invocation | post_invocation | closed
	Purpose              toolsv1.SessionPurpose
	Classification       string
	RetentionPolicyRef   string
	CompatibilityVersion string
	DescriptorDigest     string
	FixtureDigest        string
	PolicyDigest         string
	KeyRefClass          string
	ManifestHash         string
	State                string // OPEN | CLOSED | DISPOSED
	CreatedAt            time.Time
}

// ComputeManifestHash deterministically hashes the immutable checkpoint fields.
func ComputeManifestHash(m CheckpointManifest) string {
	canonical := fmt.Sprintf(
		"%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s",
		m.CheckpointRef,
		m.ParentCheckpointRef,
		m.ParentCheckpointHash,
		m.TenantRef,
		m.SubjectRef,
		m.SessionID,
		m.OperationID,
		m.Kind,
		m.Purpose.String(),
		m.Classification,
		m.RetentionPolicyRef,
		m.CompatibilityVersion,
		m.DescriptorDigest,
		m.FixtureDigest,
		m.PolicyDigest,
		m.KeyRefClass,
	)
	sum := sha256.Sum256([]byte(canonical))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// RestoreRequest requests restoring a closed checkpoint into a fresh, inactive, distinct target session.
type RestoreRequest struct {
	CheckpointRef        string
	TargetSession        ledger.SessionRecord
	ExpectedPolicyDigest string
	ExpectedDescriptor   string
}

// RestoreResult records the verified isolated restore outcome.
type RestoreResult struct {
	CheckpointRef      string
	SourceSessionID    string
	TargetSessionID    string
	VerifiedManifest   string
	TargetSessionState toolsv1.SessionState
	RestoredAt         time.Time
}

// MemoryCheckpointStore enforces WP-RESTORE invariants in memory for hermetic unit/acceptance tests.
type MemoryCheckpointStore struct {
	mu          sync.RWMutex
	checkpoints map[string]CheckpointManifest
}

func NewMemoryCheckpointStore() *MemoryCheckpointStore {
	return &MemoryCheckpointStore{
		checkpoints: make(map[string]CheckpointManifest),
	}
}

func ValidateCheckpoint(m CheckpointManifest, sentinels []string) error {
	if !checkpointRefRe.MatchString(m.CheckpointRef) {
		return &ledger.DomainError{Code: toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE, Message: "invalid checkpoint_ref"}
	}
	if _, ok := validKinds[m.Kind]; !ok {
		return &ledger.DomainError{Code: toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE, Message: "invalid checkpoint kind"}
	}
	if m.Purpose != toolsv1.SessionPurpose_SESSION_PURPOSE_VS01_READONLY_REFLECTION {
		return &ledger.DomainError{Code: toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE, Message: "unsupported checkpoint purpose"}
	}
	if !keyRefClassRe.MatchString(m.KeyRefClass) || !retentionRe.MatchString(m.RetentionPolicyRef) {
		return &ledger.DomainError{Code: toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE, Message: "invalid key_ref_class or retention_policy_ref"}
	}
	for _, d := range []string{m.DescriptorDigest, m.FixtureDigest, m.PolicyDigest} {
		if !sha256Re.MatchString(d) {
			return &ledger.DomainError{Code: toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE, Message: "malformed sha256 digest in checkpoint"}
		}
	}
	if m.ParentCheckpointRef != "" {
		if !checkpointRefRe.MatchString(m.ParentCheckpointRef) || !sha256Re.MatchString(m.ParentCheckpointHash) {
			return &ledger.DomainError{Code: toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE, Message: "invalid parent checkpoint linkage"}
		}
	}
	if err := redaction.AssertNoSentinelLeakage(sentinels, m); err != nil {
		return err
	}
	expected := ComputeManifestHash(m)
	if m.ManifestHash != "" && m.ManifestHash != expected {
		return &ledger.DomainError{
			Code:    toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE,
			Message: "checkpoint manifest_hash mismatch",
		}
	}
	return nil
}

// CreateCheckpoint validates, hashes, and persists an immutable encrypted checkpoint manifest.
func (s *MemoryCheckpointStore) CreateCheckpoint(ctx ledger.ServerContext, m CheckpointManifest, sentinels []string) (CheckpointManifest, error) {
	if err := ctx.Validate(); err != nil {
		return CheckpointManifest{}, err
	}
	if m.TenantRef != ctx.TenantRef || m.SubjectRef != ctx.SubjectRef {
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

	s.mu.Lock()
	defer s.mu.Unlock()
	if m.ParentCheckpointRef != "" {
		parent, ok := s.checkpoints[m.ParentCheckpointRef]
		if !ok || parent.TenantRef != ctx.TenantRef || parent.ManifestHash != m.ParentCheckpointHash {
			return CheckpointManifest{}, &ledger.DomainError{
				Code:    toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE,
				Message: "parent checkpoint missing or hash mismatch",
			}
		}
	}
	s.checkpoints[m.CheckpointRef] = m
	return m, nil
}

// RestoreIntoIsolatedSession enforces WP-RESTORE compatibility and strict fresh-inactive target isolation.
func (s *MemoryCheckpointStore) RestoreIntoIsolatedSession(ctx ledger.ServerContext, req RestoreRequest) (RestoreResult, error) {
	if err := ctx.Validate(); err != nil {
		return RestoreResult{}, err
	}
	s.mu.RLock()
	cp, ok := s.checkpoints[req.CheckpointRef]
	s.mu.RUnlock()
	if !ok {
		return RestoreResult{}, &ledger.DomainError{
			Code:    toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE,
			Message: "checkpoint not found",
		}
	}
	return EvaluateIsolatedRestore(ctx, cp, req)
}

// EvaluateIsolatedRestore applies the deterministic WP-RESTORE compatibility & isolation predicate.
func EvaluateIsolatedRestore(ctx ledger.ServerContext, cp CheckpointManifest, req RestoreRequest) (RestoreResult, error) {
	// 1. Strict same-tenant & same-subject binding
	if cp.TenantRef != ctx.TenantRef || cp.SubjectRef != ctx.SubjectRef ||
		req.TargetSession.TenantRef != ctx.TenantRef || req.TargetSession.SubjectRef != ctx.SubjectRef {
		return RestoreResult{}, &ledger.DomainError{
			Code:    toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED,
			Message: "cross-tenant or cross-subject checkpoint restore denied",
		}
	}
	// 2. Verify manifest digest integrity
	if cp.ManifestHash != ComputeManifestHash(cp) {
		return RestoreResult{}, &ledger.DomainError{
			Code:    toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE,
			Message: "checkpoint manifest digest tampered",
		}
	}
	// 3. Only CLOSED checkpoints may be restored (never DISPOSED)
	if cp.State != "CLOSED" {
		return RestoreResult{}, &ledger.DomainError{
			Code:    toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE,
			Message: fmt.Sprintf("checkpoint state %q is not restorable", cp.State),
		}
	}
	// 4. Same purpose, compatibility version, policy & descriptor digests
	if req.TargetSession.Purpose != cp.Purpose ||
		cp.CompatibilityVersion != CompatibilityVersionV1 ||
		(req.ExpectedPolicyDigest != "" && req.ExpectedPolicyDigest != cp.PolicyDigest) ||
		(req.ExpectedDescriptor != "" && req.ExpectedDescriptor != cp.DescriptorDigest) {
		return RestoreResult{}, &ledger.DomainError{
			Code:    toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE,
			Message: "checkpoint purpose/policy/descriptor compatibility predicate failed",
		}
	}
	// 5. Target session MUST be a fresh, inactive, distinct session (never same or active session!)
	if req.TargetSession.SessionID == "" || req.TargetSession.SessionID == cp.SessionID {
		return RestoreResult{}, &ledger.DomainError{
			Code:    toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE,
			Message: "restore into source or empty session denied; fresh isolated target required",
		}
	}
	if req.TargetSession.State != toolsv1.SessionState_SESSION_STATE_DRAFT &&
		req.TargetSession.State != toolsv1.SessionState_SESSION_STATE_AWAITING_CONSENT {
		return RestoreResult{}, &ledger.DomainError{
			Code:    toolsv1.ReasonCode_REASON_CODE_CHECKPOINT_INCOMPATIBLE,
			Message: fmt.Sprintf("restore into active/non-fresh session state %s denied", req.TargetSession.State.String()),
		}
	}
	if req.TargetSession.WithdrawnAt != nil {
		return RestoreResult{}, &ledger.DomainError{
			Code:    toolsv1.ReasonCode_REASON_CODE_CONSENT_WITHDRAWN,
			Message: "cannot restore into withdrawn target session",
		}
	}
	return RestoreResult{
		CheckpointRef:      cp.CheckpointRef,
		SourceSessionID:    cp.SessionID,
		TargetSessionID:    req.TargetSession.SessionID,
		VerifiedManifest:   cp.ManifestHash,
		TargetSessionState: toolsv1.SessionState_SESSION_STATE_PREPARED,
		RestoredAt:         time.Now().UTC(),
	}, nil
}
