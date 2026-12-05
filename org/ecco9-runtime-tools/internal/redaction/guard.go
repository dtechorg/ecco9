package redaction

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/dtechorg/ecco9-runtime-tools/internal/ledger"
	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
)

// BoundedLabelAllowlist defines the closed set of telemetry/OTLP metric & span attribute keys
// permitted on VS-01 runtime-tools observability channels (WP-G7).
var BoundedLabelAllowlist = map[string]struct{}{
	"service":        {},
	"operation_type": {},
	"status":         {},
	"effect_class":   {},
	"error_code":     {},
	"schema_version": {},
	"descriptor_id":  {},
	"mcp_revision":   {},
}

var (
	secretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`),
		regexp.MustCompile(`(?i)\b(bearer\s+[a-z0-9._-]{16,}|ghp_[a-zA-Z0-9]{20,}|github_pat_[a-zA-Z0-9_]{20,}|sk-[a-zA-Z0-9]{20,})\b`),
		regexp.MustCompile(`(?i)(raw_key_material|encryption_key|plaintext_secret)\s*[:=]`),
	}
	boundedValueRe = regexp.MustCompile(`^[a-zA-Z0-9_.:/@-]{1,64}$`)
)

// TelemetryRecord captures redacted OTLP span/metric/log metadata for WP-G7 verification.
type TelemetryRecord struct {
	Channel    string            `json:"channel"` // log | span | metric | receipt | outbox
	Attributes map[string]string `json:"attributes"`
	Message    string            `json:"message"`
}

// RedactedReceiptProjection is the WP-G7 safe projection of a terminal operation receipt.
type RedactedReceiptProjection struct {
	ReceiptType        string `json:"receipt_type"`
	RedactionVersion   string `json:"redaction_version"`
	OperationID        string `json:"operation_id"`
	DescriptorID       string `json:"descriptor_id"`
	DescriptorDigest   string `json:"descriptor_digest"`
	FixtureDigest      string `json:"fixture_digest"`
	PolicyDigest       string `json:"policy_digest"`
	Outcome            string `json:"outcome"`
	ReasonCode         string `json:"reason_code"`
	ArtifactRef        string `json:"artifact_ref,omitempty"`
	ArtifactHash       string `json:"artifact_hash,omitempty"`
	EventHeadHash      string `json:"event_head_hash"`
	CheckpointRef      string `json:"checkpoint_ref,omitempty"`
	LogicalInvocations uint32 `json:"logical_invocations"`
	HostAttempts       uint32 `json:"host_attempts"`
}

// ValidateTelemetryLabels enforces the closed bounded label allowlist (rejects raw tenant/subject/narrative/secret keys).
func ValidateTelemetryLabels(labels map[string]string) error {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, ok := BoundedLabelAllowlist[k]; !ok {
			return &ledger.DomainError{
				Code:    toolsv1.ReasonCode_REASON_CODE_REDACTION_FAILED,
				Message: fmt.Sprintf("telemetry label %q is outside WP-G7 bounded allowlist", k),
			}
		}
		v := labels[k]
		if !boundedValueRe.MatchString(v) {
			return &ledger.DomainError{
				Code:    toolsv1.ReasonCode_REASON_CODE_REDACTION_FAILED,
				Message: fmt.Sprintf("telemetry label %q value violates bounded format", k),
			}
		}
	}
	return nil
}

// ProjectReceipt produces a WP-G7 redaction-safe receipt projection containing digests/references only.
func ProjectReceipt(receipt *toolsv1.RedactedReceipt) (*RedactedReceiptProjection, error) {
	if receipt == nil {
		return nil, &ledger.DomainError{
			Code:    toolsv1.ReasonCode_REASON_CODE_REDACTION_FAILED,
			Message: "cannot project nil receipt",
		}
	}
	proj := &RedactedReceiptProjection{
		ReceiptType:        ledger.ReceiptTypeV1,
		RedactionVersion:   ledger.RedactionVersionV1,
		OperationID:        receipt.GetOperationId(),
		DescriptorID:       receipt.GetDescriptorId(),
		DescriptorDigest:   receipt.GetDescriptorDigest(),
		FixtureDigest:      receipt.GetFixtureDigest(),
		PolicyDigest:       receipt.GetPolicyDigest(),
		Outcome:            receipt.GetOutcome().String(),
		ReasonCode:         receipt.GetReasonCode().String(),
		ArtifactRef:        receipt.GetArtifactRef(),
		ArtifactHash:       receipt.GetArtifactHash(),
		EventHeadHash:      receipt.GetEventHeadHash(),
		CheckpointRef:      receipt.GetCheckpointRef(),
		LogicalInvocations: receipt.GetAttemptSummary().GetLogicalInvocations(),
		HostAttempts:       receipt.GetAttemptSummary().GetHostAttempts(),
	}
	return proj, nil
}

// AssertNoSentinelLeakage scans arbitrary serialized payloads (logs, OTLP records, receipts, outbox envelopes,
// checkpoint metadata) and fails closed with REASON_CODE_REDACTION_FAILED if any seeded canary sentinel or
// credential/key pattern appears.
func AssertNoSentinelLeakage(sentinels []string, payloads ...any) error {
	for idx, p := range payloads {
		var raw string
		switch v := p.(type) {
		case string:
			raw = v
		case []byte:
			raw = string(v)
		default:
			b, err := json.Marshal(v)
			if err != nil {
				return &ledger.DomainError{
					Code:    toolsv1.ReasonCode_REASON_CODE_REDACTION_FAILED,
					Message: fmt.Sprintf("unable to serialize payload[%d] for sentinel scan", idx),
				}
			}
			raw = string(b)
		}
		for _, s := range sentinels {
			if s == "" {
				continue
			}
			if strings.Contains(raw, s) {
				return &ledger.DomainError{
					Code:    toolsv1.ReasonCode_REASON_CODE_REDACTION_FAILED,
					Message: fmt.Sprintf("seeded canary sentinel leaked in payload[%d]", idx),
				}
			}
		}
		for _, pat := range secretPatterns {
			if pat.MatchString(raw) {
				return &ledger.DomainError{
					Code:    toolsv1.ReasonCode_REASON_CODE_REDACTION_FAILED,
					Message: fmt.Sprintf("credential/key pattern leaked in payload[%d]", idx),
				}
			}
		}
	}
	return nil
}
