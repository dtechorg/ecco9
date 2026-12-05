package introspection

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestHandler() http.Handler {
	resolver := StaticTokenResolver{
		Tokens: map[string]Principal{
			"tok-alpha": {TenantRef: "tenant:alpha_0001", SubjectRef: "subject:alice_0001"},
			"tok-bravo": {TenantRef: "tenant:bravo_0002", SubjectRef: "subject:bob_0002"},
		},
	}
	return NewHandler(resolver, NewMemoryService())
}

func doReq(t *testing.T, h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("X-Ecco9-Principal-Token", token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestClosedRoutesLifecycleIdempotencyAndCrossTenantIsolation(t *testing.T) {
	h := newTestHandler()

	// Unauthenticated request rejected
	rec := doReq(t, h, http.MethodPost, "/v1/introspection/sessions", "", `{}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// Prepare session under Tenant A
	prepBody := `{"purpose":"vs01_readonly_reflection","classification":"restricted_internal","retention_policy_ref":"retention:vs01_7d","consent_receipt_ref":"consent:rcpt_001"}`
	rec = doReq(t, h, http.MethodPost, "/v1/introspection/sessions", "tok-alpha", prepBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on session prepare, got %d body=%s", rec.Code, rec.Body.String())
	}
	var sv SessionView
	if err := json.Unmarshal(rec.Body.Bytes(), &sv); err != nil {
		t.Fatalf("unmarshal SessionView: %v", err)
	}
	if sv.EffectCeiling != "read_only" || sv.State != "PREPARED" {
		t.Fatalf("unexpected SessionView: %+v", sv)
	}

	// Cross-tenant GET session returns non-enumerating 404 identical to unknown session ID
	recForeign := doReq(t, h, http.MethodGet, "/v1/introspection/sessions/"+sv.SessionID, "tok-bravo", "")
	recMissing := doReq(t, h, http.MethodGet, "/v1/introspection/sessions/00000000-0000-0000-0000-000000000000", "tok-bravo", "")
	if recForeign.Code != http.StatusNotFound || recForeign.Body.String() != recMissing.Body.String() {
		t.Fatalf("expected non-enumerating 404, foreign=(%d %s) missing=(%d %s)",
			recForeign.Code, recForeign.Body.String(), recMissing.Code, recMissing.Body.String())
	}

	// Submit reflection -> 202 Accepted + idempotent replay
	refBody := `{"focus_artifact_ref":"artifact:focus/alpha_001","idempotency_key":"idem_gateway_0001","lookup_key":"baseline"}`
	r1 := doReq(t, h, http.MethodPost, "/v1/introspection/sessions/"+sv.SessionID+"/reflect", "tok-alpha", refBody)
	if r1.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on reflect, got %d body=%s", r1.Code, r1.Body.String())
	}
	var a1 ReflectAcceptedResponse
	_ = json.Unmarshal(r1.Body.Bytes(), &a1)
	if a1.OperationID == "" || a1.Deduplicated {
		t.Fatalf("unexpected first reflect response: %+v", a1)
	}
	r2 := doReq(t, h, http.MethodPost, "/v1/introspection/sessions/"+sv.SessionID+"/reflect", "tok-alpha", refBody)
	var a2 ReflectAcceptedResponse
	_ = json.Unmarshal(r2.Body.Bytes(), &a2)
	if r2.Code != http.StatusAccepted || !a2.Deduplicated || a2.OperationID != a1.OperationID {
		t.Fatalf("expected deduplicated 202 with same op id, got %+v", a2)
	}

	// Operation status visible to owner, non-enumerating 404 to Tenant B
	opOwn := doReq(t, h, http.MethodGet, "/v1/introspection/operations/"+a1.OperationID, "tok-alpha", "")
	if opOwn.Code != http.StatusOK {
		t.Fatalf("expected 200 on owner operation GET, got %d", opOwn.Code)
	}
	if bytes.Contains(opOwn.Body.Bytes(), []byte("tenant:alpha_0001")) || bytes.Contains(opOwn.Body.Bytes(), []byte("subject:alice_0001")) {
		t.Fatalf("raw tenant/subject leaked in operation status response: %s", opOwn.Body.String())
	}
	opForeign := doReq(t, h, http.MethodGet, "/v1/introspection/operations/"+a1.OperationID, "tok-bravo", "")
	if opForeign.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on foreign operation GET, got %d", opForeign.Code)
	}

	// Withdraw session -> subsequent reflection denied with 409 CONSENT_WITHDRAWN
	wd := doReq(t, h, http.MethodPost, "/v1/introspection/sessions/"+sv.SessionID+"/withdraw", "tok-alpha", "")
	if wd.Code != http.StatusOK {
		t.Fatalf("expected 200 on withdraw, got %d", wd.Code)
	}
	afterWd := doReq(t, h, http.MethodPost, "/v1/introspection/sessions/"+sv.SessionID+"/reflect", "tok-alpha",
		`{"focus_artifact_ref":"artifact:focus/alpha_002","idempotency_key":"idem_gateway_0002","lookup_key":"limitations"}`)
	if afterWd.Code != http.StatusConflict || !strings.Contains(afterWd.Body.String(), "CONSENT_WITHDRAWN") {
		t.Fatalf("expected 409 CONSENT_WITHDRAWN after withdraw, got %d %s", afterWd.Code, afterWd.Body.String())
	}
}

func TestForbiddenFieldsAndProhibitedGenericRoutesRejected(t *testing.T) {
	h := newTestHandler()

	// Caller-supplied tenant_ref / subject_ref / effect_ceiling / tool_id MUST fail closed
	badPayloads := []struct {
		path string
		body string
	}{
		{"/v1/introspection/sessions", `{"purpose":"vs01_readonly_reflection","classification":"restricted_internal","retention_policy_ref":"retention:vs01_7d","consent_receipt_ref":"consent:1","tenant_ref":"tenant:evil"}`},
		{"/v1/introspection/sessions", `{"purpose":"vs01_readonly_reflection","classification":"restricted_internal","retention_policy_ref":"retention:vs01_7d","consent_receipt_ref":"consent:1","effect_ceiling":"write"}`},
		{"/v1/introspection/sessions/fake/reflect", `{"focus_artifact_ref":"artifact:focus/1","idempotency_key":"idem_bad_0001","lookup_key":"baseline","tool_id":"shell.exec"}`},
		{"/v1/introspection/sessions/fake/reflect", `{"focus_artifact_ref":"artifact:focus/1","idempotency_key":"idem_bad_0002","lookup_key":"arbitrary_prompt"}`},
	}
	for _, tc := range badPayloads {
		rec := doReq(t, h, http.MethodPost, tc.path, "tok-alpha", tc.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "UNSUPPORTED_SELECTOR") {
			t.Fatalf("expected 400 UNSUPPORTED_SELECTOR for %s body=%s, got %d %s", tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}

	// Prohibited generic endpoints MUST return 404
	for _, p := range []string{"/tools/fixture:invoke", "/mcp", "/mcp/sse", "/restore", "/restore/chk1"} {
		rec := doReq(t, h, http.MethodPost, p, "tok-alpha", `{}`)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for prohibited route %s, got %d", p, rec.Code)
		}
	}
}
