package redaction

import (
	"testing"

	"github.com/dtechorg/ecco9-runtime-tools/internal/ledger"
	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
)

func TestValidateTelemetryLabelsAllowlist(t *testing.T) {
	good := map[string]string{
		"service":        "ecco9-runtime-tools",
		"operation_type": "tool.invoke",
		"status":         "completed",
		"effect_class":   "read_only",
		"descriptor_id":  "fixture.echo.lookup@v1",
	}
	if err := ValidateTelemetryLabels(good); err != nil {
		t.Fatalf("expected allowlisted labels to pass, got %v", err)
	}

	for _, badKey := range []string{"tenant_id", "subject_id", "session_id", "narrative", "raw_payload", "secret"} {
		bad := map[string]string{"service": "ecco9-runtime-tools", badKey: "sensitive_val"}
		err := ValidateTelemetryLabels(bad)
		if ledger.ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_REDACTION_FAILED {
			t.Fatalf("expected REDACTION_FAILED for forbidden key %q, got %v", badKey, err)
		}
	}
}

func TestAssertNoSentinelLeakage(t *testing.T) {
	sentinels := []string{"CANARY_NARRATIVE_9F3A", "CANARY_SECRET_77B1"}
	clean := TelemetryRecord{
		Channel: "span",
		Attributes: map[string]string{
			"service":       "ecco9-runtime-tools",
			"status":        "completed",
			"descriptor_id": "fixture.echo.lookup@v1",
		},
		Message: "operation receipted with digest sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	if err := AssertNoSentinelLeakage(sentinels, clean); err != nil {
		t.Fatalf("expected clean record to pass sentinel scan, got %v", err)
	}

	leaked := TelemetryRecord{
		Channel: "log",
		Message: "debug dump CANARY_NARRATIVE_9F3A",
	}
	if err := AssertNoSentinelLeakage(sentinels, leaked); ledger.ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_REDACTION_FAILED {
		t.Fatalf("expected REDACTION_FAILED on canary leak, got %v", err)
	}

	keyLeak := `{"meta":"-----BEGIN PRIVATE KEY-----MII..."}`
	if err := AssertNoSentinelLeakage(sentinels, keyLeak); ledger.ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_REDACTION_FAILED {
		t.Fatalf("expected REDACTION_FAILED on private key material, got %v", err)
	}
}
