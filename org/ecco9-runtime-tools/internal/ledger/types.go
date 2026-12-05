package ledger

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
)

const (
	FixedDescriptorID      = "fixture.echo.lookup@v1"
	ReceiptTypeV1          = "ecco9.tools.receipt.v1"
	RedactionVersionV1     = "v1"
	EventSpecVersion       = "1.0"
	DefaultEventSource     = "//ecco9/runtime-tools/vs01"
	GenesisPriorEventHash  = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	TopicOperationRequest  = "echo.tools.operation.requested"
	TopicOperationReserved = "echo.tools.operation.reserved"
	TopicOperationStarted  = "echo.tools.operation.started"
	TopicOperationTerminal = "echo.tools.operation.terminal"
	TopicReceiptCreated    = "echo.tools.receipt.created"
)

var (
	sha256Re      = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	tenantRefRe   = regexp.MustCompile(`^tenant:[a-zA-Z0-9_-]{8,128}$`)
	subjectRefRe  = regexp.MustCompile(`^subject:[a-zA-Z0-9_-]{8,128}$`)
	artifactRefRe = regexp.MustCompile(`^artifact:[a-zA-Z0-9_./:-]{8,128}$`)
	retentionRe   = regexp.MustCompile(`^retention:[a-zA-Z0-9_.-]{3,64}$`)
	outboxTopicRe = regexp.MustCompile(`^echo\.tools\.[a-z0-9_.-]{2,96}$`)
)

// DomainError carries a closed VS-01 ReasonCode without leaking raw sensitive input.
type DomainError struct {
	Code    toolsv1.ReasonCode
	Message string
}

func (e *DomainError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code.String(), e.Message)
}

func newDomainError(code toolsv1.ReasonCode, msg string) error {
	return &DomainError{Code: code, Message: msg}
}

// ReasonOf extracts the closed VS-01 ReasonCode from err, or UNSPECIFIED.
func ReasonOf(err error) toolsv1.ReasonCode {
	var de *DomainError
	if errors.As(err, &de) {
		return de.Code
	}
	return toolsv1.ReasonCode_REASON_CODE_UNSPECIFIED
}

// ServerContext holds strictly server-resolved caller identity (never from request body).
type ServerContext struct {
	TenantRef  string
	SubjectRef string
}

func (c ServerContext) Validate() error {
	if !tenantRefRe.MatchString(c.TenantRef) || !subjectRefRe.MatchString(c.SubjectRef) {
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_TENANT_DENIED, "missing or invalid server-resolved principal context")
	}
	return nil
}

// SessionRecord mirrors ecco9_tools.sessions for WP-G1/WP-G3 enforcement.
type SessionRecord struct {
	SessionID          string
	TenantRef          string
	SubjectRef         string
	Purpose            toolsv1.SessionPurpose
	Classification     string
	RetentionPolicyRef string
	ConsentReceiptRef  string
	ConsentVersion     uint32
	ConsentExpiresAt   time.Time
	WithdrawnAt        *time.Time
	DispositionState   toolsv1.DispositionState
	EffectCeiling      toolsv1.EffectClass
	PolicyDigest       string
	DescriptorDigest   string
	State              toolsv1.SessionState
	StateVersion       uint64
}

// AdmitRequest is the closed admission input created after gateway validation.
type AdmitRequest struct {
	SessionID             string
	IdempotencyKey        string
	DescriptorID          string
	DescriptorDigest      string
	FixtureDigest         string
	PolicyDigest          string
	ReleaseManifestDigest string
	FocusArtifactRef      string
	LookupKey             toolsv1.FixtureLookupKey
	CorrelationID         string
	CausationID           string
	Provenance            string
}

// OperationRecord mirrors ecco9_tools.operations.
type OperationRecord struct {
	OperationID           string
	SessionID             string
	TenantRef             string
	SubjectRef            string
	IdempotencyKey        string
	DescriptorID          string
	DescriptorDigest      string
	FixtureDigest         string
	PolicyDigest          string
	ReleaseManifestDigest string
	FocusArtifactRef      string
	LookupKey             toolsv1.FixtureLookupKey
	State                 toolsv1.OperationState
	TerminalOutcome       toolsv1.ReceiptOutcome
	ReasonCode            toolsv1.ReasonCode
	CorrelationID         string
	CausationID           string
	StateVersion          uint64
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// AdmitResult reports whether the operation was newly admitted or deduplicated.
type AdmitResult struct {
	Operation    OperationRecord
	Deduplicated bool
}

// InvocationFence mirrors ecco9_tools.invocation_fence.
type InvocationFence struct {
	InvocationKey       string
	TenantRef           string
	OperationID         string
	State               string // reserved | running | terminal | ambiguous
	HostAttemptCount    uint32
	FixtureLogicalCount uint32
	ReservedAt          time.Time
	ReconciledAt        *time.Time
}

// OutboxMessage mirrors ecco9_tools.outbox for dedicated echo.tools.* dispatch.
type OutboxMessage struct {
	OutboxID      string
	TenantRef     string
	OperationID   string
	EventID       string
	Topic         string
	PayloadDigest string
	Event         *toolsv1.RedactedToolEvent
	CreatedAt     time.Time
	PublishedAt   *time.Time
	AttemptCount  int
}

// InboxKey uniquely identifies an inbound event per tenant.
type InboxKey struct {
	TenantRef string
	Source    string
	EventID   string
}

// CompletionInput records an already-encrypted result artifact reference and hash.
type CompletionInput struct {
	OperationID         string
	InvocationKey       string
	ArtifactRef         string
	ArtifactHash        string
	CheckpointRef       string
	FixtureLogicalCount uint32
	Provenance          string
}

// FailureInput records a classified terminal fault without raw stderr or output.
type FailureInput struct {
	OperationID   string
	InvocationKey string
	Outcome       toolsv1.ReceiptOutcome
	ReasonCode    toolsv1.ReasonCode
	Provenance    string
}

// ValidateAdmitRequest enforces closed VS-01 invariants prior to database admission.
func ValidateAdmitRequest(req AdmitRequest) error {
	if strings.TrimSpace(req.SessionID) == "" {
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, "session_id is required")
	}
	if len(req.IdempotencyKey) < 8 || len(req.IdempotencyKey) > 128 {
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, "idempotency_key must be 8..128 characters")
	}
	if req.DescriptorID != FixedDescriptorID {
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, "only fixed descriptor fixture.echo.lookup@v1 is permitted")
	}
	for label, digest := range map[string]string{
		"descriptor_digest":       req.DescriptorDigest,
		"fixture_digest":          req.FixtureDigest,
		"policy_digest":           req.PolicyDigest,
		"release_manifest_digest": req.ReleaseManifestDigest,
	} {
		if !sha256Re.MatchString(digest) {
			return newDomainError(toolsv1.ReasonCode_REASON_CODE_FIXTURE_DIGEST_MISMATCH, fmt.Sprintf("invalid %s format", label))
		}
	}
	if !artifactRefRe.MatchString(req.FocusArtifactRef) {
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, "invalid focus_artifact_ref")
	}
	switch req.LookupKey {
	case toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
		toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_COUNTEREVIDENCE,
		toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_LIMITATIONS:
	default:
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, "lookup_key outside closed VS-01 enum")
	}
	return nil
}

// ValidateOutboxTopic enforces the echo.tools.* allowlist.
func ValidateOutboxTopic(topic string) error {
	if !outboxTopicRe.MatchString(topic) {
		return newDomainError(toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, "outbox topic outside echo.tools.* allowlist")
	}
	return nil
}

// ComputeEventHash computes a deterministic SHA-256 digest linking each redacted event to its predecessor.
func ComputeEventHash(ev *toolsv1.RedactedToolEvent) string {
	canonical := strings.Join([]string{
		ev.GetId(),
		ev.GetSource(),
		ev.GetEventType().String(),
		ev.GetOperationId(),
		ev.GetCorrelationId(),
		ev.GetCausationId(),
		fmt.Sprintf("%d", ev.GetSequence()),
		ev.GetPolicyDigest(),
		ev.GetDescriptorDigest(),
		ev.GetFixtureDigest(),
		ev.GetClassification(),
		ev.GetRetentionRef(),
		ev.GetProvenance(),
		ev.GetDataRef(),
		ev.GetDataHash(),
		ev.GetPriorEventHash(),
		ev.GetTenantPartition(),
		ev.GetOutcome().String(),
		ev.GetReasonCode().String(),
	}, "|")
	sum := sha256.Sum256([]byte(canonical))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// ComputeTenantPartition derives an opaque non-reversible partition key from tenant_ref.
func ComputeTenantPartition(tenantRef string) string {
	sum := sha256.Sum256([]byte("ecco9.tools.partition:" + tenantRef))
	return "part:" + hex.EncodeToString(sum[:16])
}

// VerifyEventChain verifies sequence continuity (1..N) and SHA-256 hash linking across events.
func VerifyEventChain(events []*toolsv1.RedactedToolEvent) error {
	prior := GenesisPriorEventHash
	for i, ev := range events {
		expectedSeq := uint64(i + 1)
		if ev.GetSequence() != expectedSeq {
			return fmt.Errorf("event sequence gap: expected %d, got %d", expectedSeq, ev.GetSequence())
		}
		if ev.GetPriorEventHash() != prior {
			return fmt.Errorf("event %d prior_event_hash mismatch", expectedSeq)
		}
		computed := ComputeEventHash(ev)
		if ev.GetEventHash() != computed {
			return fmt.Errorf("event %d event_hash mismatch: expected %s, got %s", expectedSeq, computed, ev.GetEventHash())
		}
		prior = ev.GetEventHash()
	}
	return nil
}

func isTerminalOpState(s toolsv1.OperationState) bool {
	switch s {
	case toolsv1.OperationState_OPERATION_STATE_CLOSED,
		toolsv1.OperationState_OPERATION_STATE_FAILED,
		toolsv1.OperationState_OPERATION_STATE_CANCELLED,
		toolsv1.OperationState_OPERATION_STATE_WITHHELD:
		return true
	default:
		return false
	}
}
