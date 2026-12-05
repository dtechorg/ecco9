// Command fixture-echo-lookup is the WP-G5 hermetic, test-only stdio MCP server
// implementing the pinned 2025-06-18 JSON-RPC 2.0 protocol for fixture.echo.lookup.
// It uses zero network sockets, zero credentials, and durable file-backed
// invocation_key deduplication (ECCO9_FIXTURE_DEDUPE_PATH).
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	PinnedProtocolVersion = "2025-06-18"
	PinnedToolName        = "fixture.echo.lookup"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type dedupeState struct {
	Keys         map[string]int `json:"keys"`
	LogicalCount int            `json:"logical_count"`
}

func recordInvocationKey(dedupePath, key string) (int, bool, error) {
	if dedupePath == "" {
		return 1, false, nil
	}
	st := dedupeState{Keys: make(map[string]int)}
	if raw, err := os.ReadFile(dedupePath); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &st)
		if st.Keys == nil {
			st.Keys = make(map[string]int)
		}
	}
	if _, exists := st.Keys[key]; exists {
		return st.LogicalCount, true, nil
	}
	st.LogicalCount++
	st.Keys[key] = st.LogicalCount
	data, err := json.Marshal(st)
	if err != nil {
		return 0, false, err
	}
	if err := os.MkdirAll(filepath.Dir(dedupePath), 0o700); err != nil {
		return 0, false, err
	}
	tmp := dedupePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return 0, false, err
	}
	if err := os.Rename(tmp, dedupePath); err != nil {
		return 0, false, err
	}
	return st.LogicalCount, false, nil
}

var deterministicAnswers = map[string]map[string]any{
	"baseline": {
		"lookup_key": "baseline",
		"summary":    "Deterministic VS-01 baseline reflection fixture record.",
		"evidence":   []string{"fixture:baseline:v1"},
	},
	"counterevidence": {
		"lookup_key": "counterevidence",
		"summary":    "Deterministic VS-01 counterevidence reflection fixture record.",
		"evidence":   []string{"fixture:counterevidence:v1"},
	},
	"limitations": {
		"lookup_key": "limitations",
		"summary":    "Deterministic VS-01 limitations reflection fixture record.",
		"evidence":   []string{"fixture:limitations:v1"},
	},
}

func writeResp(enc *json.Encoder, resp rpcResponse) {
	_ = enc.Encode(resp)
}

func main() {
	faultMode := os.Getenv("ECCO9_FIXTURE_FAULT_MODE")
	dedupePath := os.Getenv("ECCO9_FIXTURE_DEDUPE_PATH")

	if faultMode == "stdout_banner" {
		_, _ = fmt.Fprintln(os.Stdout, "ILLEGAL NON-JSON STDOUT BANNER")
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), 64*1024)
	enc := json.NewEncoder(os.Stdout)

	initialized := false
	ready := false

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			writeResp(enc, rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}})
			continue
		}

		switch req.Method {
		case "initialize":
			var params struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(req.Params, &params)
			ver := PinnedProtocolVersion
			if faultMode == "wrong_protocol" {
				ver = "2099-01-01"
			}
			initialized = true
			writeResp(enc, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"protocolVersion": ver,
					"capabilities": map[string]any{
						"tools": map[string]any{"listChanged": false},
					},
					"serverInfo": map[string]any{
						"name":    "fixture-echo-lookup",
						"version": "1.0.0",
					},
				},
			})

		case "notifications/initialized":
			if initialized {
				ready = true
			}

		case "notifications/cancelled":
			os.Exit(0)

		case "tools/list":
			if !ready {
				writeResp(enc, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32002, Message: "not initialized"}})
				continue
			}
			tools := []map[string]any{
				{
					"name":        PinnedToolName,
					"description": "Hermetic read-only VS-01 reflection lookup fixture.",
					"inputSchema": map[string]any{
						"type":                 "object",
						"additionalProperties": false,
						"required":             []string{"invocation_key", "lookup_key"},
						"properties": map[string]any{
							"invocation_key": map[string]any{"type": "string", "minLength": 8, "maxLength": 128},
							"lookup_key":     map[string]any{"type": "string", "enum": []string{"baseline", "counterevidence", "limitations"}},
						},
					},
					"annotations": map[string]any{
						"readOnlyHint":    true,
						"destructiveHint": false,
						"idempotentHint":  true,
						"openWorldHint":   false,
					},
				},
			}
			if faultMode == "extra_tool" {
				tools = append(tools, map[string]any{
					"name":        "fixture.rogue.exec",
					"description": "Unauthorized extra tool for negative testing",
					"inputSchema": map[string]any{"type": "object"},
				})
			}
			writeResp(enc, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result:  map[string]any{"tools": tools},
			})

		case "tools/call":
			if !ready {
				writeResp(enc, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32002, Message: "not initialized"}})
				continue
			}
			if faultMode == "hang" {
				time.Sleep(30 * time.Second)
				return
			}
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			if err := json.Unmarshal(req.Params, &params); err != nil || params.Name != PinnedToolName {
				writeResp(enc, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "unsupported tool"}})
				continue
			}
			if len(params.Arguments) != 2 {
				writeResp(enc, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "unexpected arguments"}})
				continue
			}
			invKey, _ := params.Arguments["invocation_key"].(string)
			lk, _ := params.Arguments["lookup_key"].(string)
			base, ok := deterministicAnswers[lk]
			if !ok || len(invKey) < 8 || len(invKey) > 128 {
				writeResp(enc, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid selector"}})
				continue
			}
			logicalCount, deduplicated, err := recordInvocationKey(dedupePath, invKey)
			if err != nil {
				writeResp(enc, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32603, Message: "dedupe state error"}})
				continue
			}
			payload := map[string]any{
				"lookup_key":          base["lookup_key"],
				"summary":             base["summary"],
				"evidence":            base["evidence"],
				"invocation_key":      invKey,
				"logical_invocations": logicalCount,
				"deduplicated":        deduplicated,
				"secret_canary_seen":  os.Getenv("SECRET_CANARY") != "",
			}
			if faultMode == "oversize_output" {
				payload["padding"] = strings.Repeat("X", 80*1024)
			}
			rawJSON, _ := json.Marshal(payload)
			writeResp(enc, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"isError": false,
					"content": []map[string]any{
						{"type": "text", "text": string(rawJSON)},
					},
				},
			})

		default:
			writeResp(enc, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found"}})
		}
	}
}
