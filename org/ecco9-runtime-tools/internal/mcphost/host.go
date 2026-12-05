// Package mcphost implements the WP-G5 confined stdio MCP 2025-06-18 runner.
// It verifies the fixture binary SHA-256 digest before execve, spawns without a
// shell under a strict env -i allowlist and dedicated process group, enforces exact
// 2025-06-18 handshake and single-tool catalog equality, bounds stdout/stderr, and
// guarantees process-group cancellation and reaping on timeout.
package mcphost

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	toolsv1 "github.com/dtechorg/ecco9-sdk-go/gen/ecco9/tools/v1"
)

const (
	PinnedProtocolVersion = "2025-06-18"
	PinnedToolName        = "fixture.echo.lookup"
	DefaultMaxLineBytes   = 64 * 1024
	DefaultMaxStderrBytes = 8 * 1024
)

type HostError struct {
	ReasonCode toolsv1.ReasonCode
	Message    string
}

func (e *HostError) Error() string {
	return fmt.Sprintf("%s: %s", e.ReasonCode.String(), e.Message)
}

func ReasonOf(err error) toolsv1.ReasonCode {
	var he *HostError
	if errors.As(err, &he) {
		return he.ReasonCode
	}
	return toolsv1.ReasonCode_REASON_CODE_UNSPECIFIED
}

type Config struct {
	BinaryPath       string
	ExpectedSHA256   string // "sha256:<64hex>"
	DedupeStatePath  string
	HandshakeTimeout time.Duration
	CallTimeout      time.Duration
	MaxLineBytes     int
	MaxStderrBytes   int
	// TestOnlyFaultMode is injected ONLY by unit tests to exercise negative failure codes.
	TestOnlyFaultMode string
}

type CallInput struct {
	InvocationKey string
	LookupKey     toolsv1.FixtureLookupKey
}

type CallOutput struct {
	LookupKey          string   `json:"lookup_key"`
	Summary            string   `json:"summary"`
	Evidence           []string `json:"evidence"`
	InvocationKey      string   `json:"invocation_key"`
	LogicalInvocations uint32   `json:"logical_invocations"`
	Deduplicated       bool     `json:"deduplicated"`
	SecretCanarySeen   bool     `json:"secret_canary_seen"`
	OutputSHA256       string   `json:"-"`
	RawOutput          []byte   `json:"-"`
}

type Host struct {
	cfg        Config
	spawnCount atomic.Uint64
}

func NewHost(cfg Config) *Host {
	if cfg.HandshakeTimeout <= 0 {
		cfg.HandshakeTimeout = 3 * time.Second
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = 5 * time.Second
	}
	if cfg.MaxLineBytes <= 0 {
		cfg.MaxLineBytes = DefaultMaxLineBytes
	}
	if cfg.MaxStderrBytes <= 0 {
		cfg.MaxStderrBytes = DefaultMaxStderrBytes
	}
	return &Host{cfg: cfg}
}

func (h *Host) SpawnCount() uint64 {
	return h.spawnCount.Load()
}

// ComputeFileSHA256 computes "sha256:<64hex>" for a binary path.
func ComputeFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, f); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), nil
}

func lookupKeyString(k toolsv1.FixtureLookupKey) (string, error) {
	switch k {
	case toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_BASELINE:
		return "baseline", nil
	case toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_COUNTEREVIDENCE:
		return "counterevidence", nil
	case toolsv1.FixtureLookupKey_FIXTURE_LOOKUP_KEY_LIMITATIONS:
		return "limitations", nil
	default:
		return "", &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, Message: "invalid lookup_key"}
	}
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// Execute runs one confined MCP 2025-06-18 stdio session against the digest-verified fixture binary.
func (h *Host) Execute(ctx context.Context, in CallInput) (*CallOutput, error) {
	// 1. Validate closed inputs BEFORE spawning any process.
	lk, err := lookupKeyString(in.LookupKey)
	if err != nil {
		return nil, err
	}
	if len(in.InvocationKey) < 8 || len(in.InvocationKey) > 128 {
		return nil, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_UNSUPPORTED_SELECTOR, Message: "invalid invocation_key"}
	}
	if !filepath.IsAbs(h.cfg.BinaryPath) {
		return nil, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_FIXTURE_DIGEST_MISMATCH, Message: "fixture binary path must be absolute"}
	}

	// 2. Verify SHA-256 binary digest BEFORE execve (zero spawn on mismatch).
	actualDigest, err := ComputeFileSHA256(h.cfg.BinaryPath)
	if err != nil || actualDigest != h.cfg.ExpectedSHA256 {
		return nil, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_FIXTURE_DIGEST_MISMATCH, Message: "fixture binary digest verification failed"}
	}

	// 3. Spawn confined subprocess with strict env -i allowlist and dedicated process group.
	cmd := exec.Command(h.cfg.BinaryPath)
	env := []string{"LC_ALL=C"}
	if h.cfg.DedupeStatePath != "" {
		env = append(env, "ECCO9_FIXTURE_DEDUPE_PATH="+h.cfg.DedupeStatePath)
	}
	if h.cfg.TestOnlyFaultMode != "" {
		env = append(env, "ECCO9_FIXTURE_FAULT_MODE="+h.cfg.TestOnlyFaultMode)
	}
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderrBuf, limit: h.cfg.MaxStderrBytes}

	h.spawnCount.Add(1)
	if err := cmd.Start(); err != nil {
		return nil, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_PROTOCOL_INVALID, Message: "spawn failed"}
	}

	reap := func(sendCancel bool) {
		if sendCancel {
			_, _ = io.WriteString(stdin, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":3,"reason":"timeout"}}`+"\n")
		}
		_ = stdin.Close()
		pgid := cmd.Process.Pid
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(250 * time.Millisecond):
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			<-done
		}
	}

	reader := bufio.NewReaderSize(stdout, 4096)

	send := func(msg any) error {
		b, err := json.Marshal(msg)
		if err != nil {
			return err
		}
		_, err = stdin.Write(append(b, '\n'))
		return err
	}

	readOne := func(timeout time.Duration) (rpcEnvelope, error) {
		type res struct {
			line []byte
			err  error
		}
		ch := make(chan res, 1)
		go func() {
			line, err := readBoundedLine(reader, h.cfg.MaxLineBytes)
			ch <- res{line: line, err: err}
		}()
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return rpcEnvelope{}, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_TIMEOUT, Message: "context cancelled"}
		case <-timer.C:
			return rpcEnvelope{}, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_TIMEOUT, Message: "mcp stdio response timeout"}
		case r := <-ch:
			if r.err != nil {
				if errors.Is(r.err, errLineTooLong) {
					return rpcEnvelope{}, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_OUTPUT_OVERSIZE, Message: "stdout frame exceeded max byte limit"}
				}
				return rpcEnvelope{}, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_PROTOCOL_INVALID, Message: "stdout stream read failure"}
			}
			var env rpcEnvelope
			if err := json.Unmarshal(r.line, &env); err != nil || env.JSONRPC != "2.0" {
				return rpcEnvelope{}, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_PROTOCOL_INVALID, Message: "non-JSON-RPC stdout framing"}
			}
			if env.Error != nil {
				return rpcEnvelope{}, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_PROTOCOL_INVALID, Message: env.Error.Message}
			}
			return env, nil
		}
	}

	// 4. initialize (2025-06-18 exact match)
	if err := send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": PinnedProtocolVersion,
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "ecco9-runtime-tools", "version": "1.0.0"},
		},
	}); err != nil {
		reap(false)
		return nil, err
	}
	initEnv, err := readOne(h.cfg.HandshakeTimeout)
	if err != nil {
		reap(true)
		return nil, err
	}
	var initRes struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(initEnv.Result, &initRes); err != nil || initRes.ProtocolVersion != PinnedProtocolVersion {
		reap(false)
		return nil, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_PROTOCOL_INVALID, Message: "protocol version mismatch"}
	}

	// 5. notifications/initialized
	if err := send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}); err != nil {
		reap(false)
		return nil, err
	}

	// 6. tools/list -> strict single-tool catalog match
	if err := send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": map[string]any{}}); err != nil {
		reap(false)
		return nil, err
	}
	listEnv, err := readOne(h.cfg.HandshakeTimeout)
	if err != nil {
		reap(true)
		return nil, err
	}
	if err := verifyExactCatalog(listEnv.Result); err != nil {
		reap(false)
		return nil, err
	}

	// 7. tools/call with server-derived invocation_key and closed enum lookup_key
	if err := send(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name": PinnedToolName,
			"arguments": map[string]any{
				"invocation_key": in.InvocationKey,
				"lookup_key":     lk,
			},
		},
	}); err != nil {
		reap(false)
		return nil, err
	}
	callEnv, err := readOne(h.cfg.CallTimeout)
	if err != nil {
		reap(true)
		return nil, err
	}
	reap(false)

	var callRes struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(callEnv.Result, &callRes); err != nil || callRes.IsError || len(callRes.Content) != 1 || callRes.Content[0].Type != "text" {
		return nil, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_PROTOCOL_INVALID, Message: "malformed tools/call content"}
	}
	raw := []byte(callRes.Content[0].Text)
	if len(raw) > h.cfg.MaxLineBytes {
		return nil, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_OUTPUT_OVERSIZE, Message: "tool output exceeded limit"}
	}
	var out CallOutput
	if err := json.Unmarshal(raw, &out); err != nil || out.LookupKey != lk || out.InvocationKey != in.InvocationKey {
		return nil, &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_PROTOCOL_INVALID, Message: "tool output schema violation"}
	}
	sum := sha256.Sum256(raw)
	out.OutputSHA256 = "sha256:" + hex.EncodeToString(sum[:])
	out.RawOutput = raw
	return &out, nil
}

func verifyExactCatalog(raw json.RawMessage) error {
	var list struct {
		Tools []struct {
			Name        string `json:"name"`
			InputSchema struct {
				AdditionalProperties *bool `json:"additionalProperties"`
				Properties           map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
			} `json:"inputSchema"`
			Annotations struct {
				ReadOnlyHint    bool `json:"readOnlyHint"`
				DestructiveHint bool `json:"destructiveHint"`
				IdempotentHint  bool `json:"idempotentHint"`
				OpenWorldHint   bool `json:"openWorldHint"`
			} `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_CATALOG_MISMATCH, Message: "unparseable tools/list"}
	}
	if len(list.Tools) != 1 || list.Tools[0].Name != PinnedToolName {
		return &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_CATALOG_MISMATCH, Message: "tool catalog count or name mismatch"}
	}
	tl := list.Tools[0]
	if tl.InputSchema.AdditionalProperties == nil || *tl.InputSchema.AdditionalProperties {
		return &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_CATALOG_MISMATCH, Message: "additionalProperties must be false"}
	}
	enum := tl.InputSchema.Properties["lookup_key"].Enum
	if strings.Join(enum, ",") != "baseline,counterevidence,limitations" {
		return &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_CATALOG_MISMATCH, Message: "lookup_key enum drift"}
	}
	if !tl.Annotations.ReadOnlyHint || tl.Annotations.DestructiveHint || !tl.Annotations.IdempotentHint || tl.Annotations.OpenWorldHint {
		return &HostError{ReasonCode: toolsv1.ReasonCode_REASON_CODE_MCP_CATALOG_MISMATCH, Message: "tool safety annotations drift"}
	}
	return nil
}

var errLineTooLong = errors.New("line exceeds max bytes")

func readBoundedLine(r *bufio.Reader, limit int) ([]byte, error) {
	var buf []byte
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			return nil, err
		}
		buf = append(buf, chunk...)
		if len(buf) > limit {
			return nil, errLineTooLong
		}
		if !isPrefix {
			return buf, nil
		}
	}
}

type limitedWriter struct {
	w     *bytes.Buffer
	limit int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	rem := l.limit - l.w.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = l.w.Write(p)
		} else {
			_, _ = l.w.Write(p[:rem])
		}
	}
	return len(p), nil
}
