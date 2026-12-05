package mcphost

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
)

func buildFixtureBinary(t *testing.T) (string, string) {
	t.Helper()
	binPath := filepath.Join(t.TempDir(), "fixture-echo-lookup")
	cmd := exec.Command("go", "build", "-o", binPath, "../../cmd/fixture-echo-lookup")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed building fixture-echo-lookup: %v\n%s", err, string(out))
	}
	digest, err := ComputeFileSHA256(binPath)
	if err != nil {
		t.Fatalf("ComputeFileSHA256: %v", err)
	}
	return binPath, digest
}

func TestConfinedMCPHostHappyPathDedupeAndEnvIsolation(t *testing.T) {
	binPath, digest := buildFixtureBinary(t)
	dedupePath := filepath.Join(t.TempDir(), "dedupe.json")

	// Set ambient secret in parent process; child MUST NOT see it (env -i).
	t.Setenv("SECRET_CANARY", "super-secret-ambient-credential")

	host := NewHost(Config{
		BinaryPath:      binPath,
		ExpectedSHA256:  digest,
		DedupeStatePath: dedupePath,
	})

	ctx := context.Background()
	out1, err := host.Execute(ctx, CallInput{
		InvocationKey: "inv:mcphost_happy_0001",
		LookupKey:     toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
	})
	if err != nil {
		t.Fatalf("Execute #1 failed: %v", err)
	}
	if out1.LookupKey != "baseline" || out1.LogicalInvocations != 1 || out1.Deduplicated {
		t.Fatalf("unexpected Execute #1 output: %+v", out1)
	}
	if out1.SecretCanarySeen {
		t.Fatalf("SECURITY FAILURE: ambient SECRET_CANARY leaked into confined fixture subprocess")
	}

	// Simulate crash-recovery host retry with identical invocation_key -> logical count MUST remain 1
	out2, err := host.Execute(ctx, CallInput{
		InvocationKey: "inv:mcphost_happy_0001",
		LookupKey:     toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
	})
	if err != nil {
		t.Fatalf("Execute #2 failed: %v", err)
	}
	if host.SpawnCount() != 2 || out2.LogicalInvocations != 1 || !out2.Deduplicated {
		t.Fatalf("expected host_attempts=2 logical_invocations=1 deduplicated=true, got spawns=%d out=%+v", host.SpawnCount(), out2)
	}

	// Verify remaining closed enum values
	for _, lk := range []toolsv1.FixtureLookupKey{
		toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_COUNTEREVIDENCE,
		toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_LIMITATIONS,
	} {
		out, err := host.Execute(ctx, CallInput{
			InvocationKey: "inv:mcphost_" + lk.String(),
			LookupKey:     lk,
		})
		if err != nil || out.OutputSHA256 == "" {
			t.Fatalf("Execute(%v) failed: out=%+v err=%v", lk, out, err)
		}
	}
}

func TestConfinedMCPHostPreSpawnRejectionAndNegativeFaults(t *testing.T) {
	binPath, digest := buildFixtureBinary(t)
	ctx := context.Background()

	// 1. Tampered digest -> FIXTURE_DIGEST_MISMATCH with ZERO spawns
	badDigestHost := NewHost(Config{
		BinaryPath:     binPath,
		ExpectedSHA256: "sha256:0000000000000000000000000000000000000000000000000000000000000000",
	})
	_, err := badDigestHost.Execute(ctx, CallInput{
		InvocationKey: "inv:bad_digest_0001",
		LookupKey:     toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
	})
	if ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_FIXTURE_DIGEST_MISMATCH || badDigestHost.SpawnCount() != 0 {
		t.Fatalf("expected FIXTURE_DIGEST_MISMATCH with 0 spawns, got err=%v spawns=%d", err, badDigestHost.SpawnCount())
	}

	// 2. Invalid selector -> UNSUPPORTED_SELECTOR with ZERO spawns
	cleanHost := NewHost(Config{BinaryPath: binPath, ExpectedSHA256: digest})
	_, err = cleanHost.Execute(ctx, CallInput{
		InvocationKey: "inv:bad_sel_0001",
		LookupKey:     toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_UNSPECIFIED,
	})
	if ReasonOf(err) != toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR || cleanHost.SpawnCount() != 0 {
		t.Fatalf("expected UNSUPPORTED_SELECTOR with 0 spawns, got err=%v spawns=%d", err, cleanHost.SpawnCount())
	}

	// 3-7. Negative fault injection suite
	cases := []struct {
		fault  string
		expect toolsv1.ReasonCode
	}{
		{"stdout_banner", toolsv1.ReasonCode_REASON_CODE_MCP_PROTOCOL_INVALID},
		{"wrong_protocol", toolsv1.ReasonCode_REASON_CODE_MCP_PROTOCOL_INVALID},
		{"extra_tool", toolsv1.ReasonCode_REASON_CODE_MCP_CATALOG_MISMATCH},
		{"oversize_output", toolsv1.ReasonCode_REASON_CODE_MCP_OUTPUT_OVERSIZE},
		{"hang", toolsv1.ReasonCode_REASON_CODE_MCP_TIMEOUT},
	}
	for _, tc := range cases {
		h := NewHost(Config{
			BinaryPath:        binPath,
			ExpectedSHA256:    digest,
			DedupeStatePath:   filepath.Join(t.TempDir(), "d.json"),
			HandshakeTimeout:  2 * time.Second,
			CallTimeout:       300 * time.Millisecond,
			TestOnlyFaultMode: tc.fault,
		})
		_, err := h.Execute(ctx, CallInput{
			InvocationKey: "inv:fault_" + tc.fault + "_0001",
			LookupKey:     toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE,
		})
		if ReasonOf(err) != tc.expect {
			t.Fatalf("fault=%s expected %v, got %v", tc.fault, tc.expect, err)
		}
	}

	// Verify binary still exists and was not mutated
	if _, err := os.Stat(binPath); err != nil {
		t.Fatalf("fixture binary missing: %v", err)
	}
}
