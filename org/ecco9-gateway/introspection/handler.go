// Package introspection implements the WP-G4 closed VS-01 HTTP gateway surface.
// It exposes ONLY session preparation, read-only reflection submission, session
// withdrawal, bounded session views, and redacted operation status/receipt views.
// Generic tool invocation (/tools/:name:invoke), MCP passthrough (/mcp), and
// checkpoint restore (/restore) routes are explicitly excluded.
package introspection

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	MaxRequestBodyBytes = 16 * 1024
	PurposeReadOnly     = "vs01_readonly_reflection"
	EffectReadOnly      = "read_only"
	FixedDescriptorID   = "fixture.echo.lookup@1.0.0"
)

var (
	allowedClassifications = map[string]bool{
		"restricted_internal":  true,
		"confidential_subject": true,
	}
	allowedLookupKeys = map[string]bool{
		"baseline":        true,
		"counterevidence": true,
		"limitations":     true,
	}
	safeRefRe     = regexp.MustCompile(`^[A-Za-z0-9:._/-]{3,160}$`)
	idempotencyRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{8,128}$`)
)

// Principal is server-resolved authentication identity; NEVER parsed from JSON body.
type Principal struct {
	TenantRef  string
	SubjectRef string
}

// PrincipalResolver resolves authenticated tenant/subject identity from server-verified credentials.
type PrincipalResolver interface {
	ResolvePrincipal(r *http.Request) (Principal, error)
}

// StaticTokenResolver maps bearer/header tokens to server-side tenant/subject principals.
type StaticTokenResolver struct {
	Header string
	Tokens map[string]Principal
}

func (s StaticTokenResolver) ResolvePrincipal(r *http.Request) (Principal, error) {
	hdr := s.Header
	if hdr == "" {
		hdr = "X-Ecco9-Principal-Token"
	}
	tok := strings.TrimSpace(r.Header.Get(hdr))
	if tok == "" {
		return Principal{}, errors.New("missing principal credential")
	}
	p, ok := s.Tokens[tok]
	if !ok || p.TenantRef == "" || p.SubjectRef == "" {
		return Principal{}, errors.New("invalid principal credential")
	}
	return p, nil
}

// PrepareSessionRequest is the strictly closed JSON contract for POST /v1/introspection/sessions.
// Caller-supplied tenant_ref, subject_ref, effect_ceiling, or tool fields are rejected.
type PrepareSessionRequest struct {
	Purpose            string `json:"purpose"`
	Classification     string `json:"classification"`
	RetentionPolicyRef string `json:"retention_policy_ref"`
	ConsentReceiptRef  string `json:"consent_receipt_ref"`
}

// SubmitReflectionRequest is the strictly closed JSON contract for POST /v1/introspection/sessions/{id}/reflect.
type SubmitReflectionRequest struct {
	FocusArtifactRef string `json:"focus_artifact_ref"`
	IdempotencyKey   string `json:"idempotency_key"`
	LookupKey        string `json:"lookup_key"`
}

// SessionView is a bounded, non-narrative session view.
type SessionView struct {
	SessionID          string `json:"session_id"`
	Purpose            string `json:"purpose"`
	Classification     string `json:"classification"`
	RetentionPolicyRef string `json:"retention_policy_ref"`
	EffectCeiling      string `json:"effect_ceiling"`
	State              string `json:"state"`
	StateVersion       uint64 `json:"state_version"`
	ConsentVersion     uint32 `json:"consent_version"`
	ConsentExpiresAt   string `json:"consent_expires_at"`
}

// ReflectAcceptedResponse is returned synchronously (202 Accepted) after durable admission.
type ReflectAcceptedResponse struct {
	OperationID  string `json:"operation_id"`
	SessionID    string `json:"session_id"`
	State        string `json:"state"`
	Deduplicated bool   `json:"deduplicated"`
}

// OperationStatusView is a redacted-only operation status / receipt projection.
type OperationStatusView struct {
	OperationID      string `json:"operation_id"`
	SessionRef       string `json:"session_ref"`
	DescriptorID     string `json:"descriptor_id"`
	State            string `json:"state"`
	Outcome          string `json:"outcome,omitempty"`
	ReasonCode       string `json:"reason_code"`
	ArtifactRef      string `json:"artifact_ref,omitempty"`
	RetentionRef     string `json:"retention_ref"`
	RedactionVersion string `json:"redaction_version"`
}

type DomainError struct {
	HTTPStatus int
	ReasonCode string
	Message    string
}

func (e *DomainError) Error() string { return fmt.Sprintf("%s: %s", e.ReasonCode, e.Message) }

// Service defines the backend contract invoked by the WP-G4 gateway adapter.
type Service interface {
	PrepareSession(ctx context.Context, p Principal, req PrepareSessionRequest) (SessionView, error)
	GetSession(ctx context.Context, p Principal, sessionID string) (SessionView, error)
	WithdrawSession(ctx context.Context, p Principal, sessionID string) (SessionView, error)
	SubmitReflection(ctx context.Context, p Principal, sessionID string, req SubmitReflectionRequest) (ReflectAcceptedResponse, error)
	GetOperation(ctx context.Context, p Principal, operationID string) (OperationStatusView, error)
}

// Handler serves the closed WP-G4 /v1/introspection/* surface.
type Handler struct {
	resolver PrincipalResolver
	svc      Service
}

func NewHandler(resolver PrincipalResolver, svc Service) *Handler {
	return &Handler{resolver: resolver, svc: svc}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	// Explicitly fail-closed on prohibited generic surfaces.
	if strings.HasPrefix(path, "/tools/") || path == "/tools" ||
		strings.HasPrefix(path, "/mcp/") || path == "/mcp" ||
		strings.HasPrefix(path, "/restore/") || path == "/restore" {
		writeErr(w, http.StatusNotFound, "ROUTE_NOT_FOUND", "route not available")
		return
	}

	if !strings.HasPrefix(path, "/v1/introspection/") {
		writeErr(w, http.StatusNotFound, "ROUTE_NOT_FOUND", "route not available")
		return
	}

	principal, err := h.resolver.ResolvePrincipal(r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	sub := strings.TrimPrefix(path, "/v1/introspection/")
	parts := strings.Split(strings.Trim(sub, "/"), "/")

	switch {
	case len(parts) == 1 && parts[0] == "sessions" && r.Method == http.MethodPost:
		h.handlePrepareSession(w, r, principal)
	case len(parts) == 2 && parts[0] == "sessions" && r.Method == http.MethodGet:
		h.handleGetSession(w, r, principal, parts[1])
	case len(parts) == 3 && parts[0] == "sessions" && parts[2] == "withdraw" && r.Method == http.MethodPost:
		h.handleWithdrawSession(w, r, principal, parts[1])
	case len(parts) == 3 && parts[0] == "sessions" && parts[2] == "reflect" && r.Method == http.MethodPost:
		h.handleSubmitReflection(w, r, principal, parts[1])
	case len(parts) == 2 && parts[0] == "operations" && r.Method == http.MethodGet:
		h.handleGetOperation(w, r, principal, parts[1])
	default:
		writeErr(w, http.StatusNotFound, "ROUTE_NOT_FOUND", "route not available")
	}
}

func decodeClosedJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return &DomainError{HTTPStatus: http.StatusBadRequest, ReasonCode: "UNSUPPORTED_SELECTOR", Message: "empty request body"}
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, MaxRequestBodyBytes+1))
	if err != nil {
		return &DomainError{HTTPStatus: http.StatusBadRequest, ReasonCode: "UNSUPPORTED_SELECTOR", Message: "unreadable body"}
	}
	if len(raw) > MaxRequestBodyBytes {
		return &DomainError{HTTPStatus: http.StatusRequestEntityTooLarge, ReasonCode: "UNSUPPORTED_SELECTOR", Message: "payload too large"}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return &DomainError{HTTPStatus: http.StatusBadRequest, ReasonCode: "UNSUPPORTED_SELECTOR", Message: "unknown or invalid field"}
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return &DomainError{HTTPStatus: http.StatusBadRequest, ReasonCode: "UNSUPPORTED_SELECTOR", Message: "trailing payload disallowed"}
	}
	return nil
}

func (h *Handler) handlePrepareSession(w http.ResponseWriter, r *http.Request, p Principal) {
	var req PrepareSessionRequest
	if err := decodeClosedJSON(r, &req); err != nil {
		handleError(w, err)
		return
	}
	if req.Purpose != PurposeReadOnly || !allowedClassifications[req.Classification] ||
		!safeRefRe.MatchString(req.RetentionPolicyRef) || !safeRefRe.MatchString(req.ConsentReceiptRef) {
		writeErr(w, http.StatusBadRequest, "UNSUPPORTED_SELECTOR", "invalid session preparation parameters")
		return
	}
	view, err := h.svc.PrepareSession(r.Context(), p, req)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleGetSession(w http.ResponseWriter, r *http.Request, p Principal, sessionID string) {
	view, err := h.svc.GetSession(r.Context(), p, sessionID)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleWithdrawSession(w http.ResponseWriter, r *http.Request, p Principal, sessionID string) {
	view, err := h.svc.WithdrawSession(r.Context(), p, sessionID)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleSubmitReflection(w http.ResponseWriter, r *http.Request, p Principal, sessionID string) {
	var req SubmitReflectionRequest
	if err := decodeClosedJSON(r, &req); err != nil {
		handleError(w, err)
		return
	}
	if !allowedLookupKeys[req.LookupKey] || !idempotencyRe.MatchString(req.IdempotencyKey) ||
		!strings.HasPrefix(req.FocusArtifactRef, "artifact:") || !safeRefRe.MatchString(req.FocusArtifactRef) {
		writeErr(w, http.StatusBadRequest, "UNSUPPORTED_SELECTOR", "invalid reflection request parameters")
		return
	}
	resp, err := h.svc.SubmitReflection(r.Context(), p, sessionID, req)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, resp)
}

func (h *Handler) handleGetOperation(w http.ResponseWriter, r *http.Request, p Principal, opID string) {
	view, err := h.svc.GetOperation(r.Context(), p, opID)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func handleError(w http.ResponseWriter, err error) {
	var de *DomainError
	if errors.As(err, &de) {
		writeErr(w, de.HTTPStatus, de.ReasonCode, de.Message)
		return
	}
	writeErr(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal error")
}

func writeErr(w http.ResponseWriter, status int, reasonCode, msg string) {
	writeJSON(w, status, map[string]string{
		"reason_code": reasonCode,
		"error":       msg,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// MemoryService is a concurrency-safe, tenant-isolated reference Service implementation
// for gateway unit tests and local dry runs.
type MemoryService struct {
	mu       sync.Mutex
	sessions map[string]memSession
	ops      map[string]memOp
	idem     map[string]string
}

type memSession struct {
	owner Principal
	view  SessionView
}

type memOp struct {
	owner Principal
	view  OperationStatusView
}

func NewMemoryService() *MemoryService {
	return &MemoryService{
		sessions: make(map[string]memSession),
		ops:      make(map[string]memOp),
		idem:     make(map[string]string),
	}
}

func randUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (m *MemoryService) PrepareSession(_ context.Context, p Principal, req PrepareSessionRequest) (SessionView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sid := randUUID()
	v := SessionView{
		SessionID:          sid,
		Purpose:            req.Purpose,
		Classification:     req.Classification,
		RetentionPolicyRef: req.RetentionPolicyRef,
		EffectCeiling:      EffectReadOnly,
		State:              "PREPARED",
		StateVersion:       1,
		ConsentVersion:     1,
		ConsentExpiresAt:   time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339),
	}
	m.sessions[sid] = memSession{owner: p, view: v}
	return v, nil
}

func (m *MemoryService) GetSession(_ context.Context, p Principal, sessionID string) (SessionView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	if !ok || s.owner != p {
		// Non-enumerating 404 for both missing and foreign-tenant sessions.
		return SessionView{}, &DomainError{HTTPStatus: http.StatusNotFound, ReasonCode: "NOT_FOUND", Message: "resource unavailable"}
	}
	return s.view, nil
}

func (m *MemoryService) WithdrawSession(_ context.Context, p Principal, sessionID string) (SessionView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	if !ok || s.owner != p {
		return SessionView{}, &DomainError{HTTPStatus: http.StatusNotFound, ReasonCode: "NOT_FOUND", Message: "resource unavailable"}
	}
	s.view.State = "PAUSED_WITHDRAWN"
	s.view.StateVersion++
	m.sessions[sessionID] = s
	return s.view, nil
}

func (m *MemoryService) SubmitReflection(_ context.Context, p Principal, sessionID string, req SubmitReflectionRequest) (ReflectAcceptedResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	if !ok || s.owner != p {
		return ReflectAcceptedResponse{}, &DomainError{HTTPStatus: http.StatusNotFound, ReasonCode: "NOT_FOUND", Message: "resource unavailable"}
	}
	if s.view.State == "PAUSED_WITHDRAWN" || s.view.State == "DISPOSED_WITHDRAWN" {
		return ReflectAcceptedResponse{}, &DomainError{HTTPStatus: http.StatusConflict, ReasonCode: "CONSENT_WITHDRAWN", Message: "session consent withdrawn"}
	}
	ik := p.TenantRef + "|" + sessionID + "|" + req.IdempotencyKey
	if existingID, dup := m.idem[ik]; dup {
		return ReflectAcceptedResponse{
			OperationID:  existingID,
			SessionID:    sessionID,
			State:        m.ops[existingID].view.State,
			Deduplicated: true,
		}, nil
	}
	opID := randUUID()
	m.ops[opID] = memOp{
		owner: p,
		view: OperationStatusView{
			OperationID:      opID,
			SessionRef:       "session:" + sessionID,
			DescriptorID:     FixedDescriptorID,
			State:            "ADMITTED",
			ReasonCode:       "OK",
			RetentionRef:     s.view.RetentionPolicyRef,
			RedactionVersion: "v1",
		},
	}
	m.idem[ik] = opID
	return ReflectAcceptedResponse{
		OperationID:  opID,
		SessionID:    sessionID,
		State:        "ADMITTED",
		Deduplicated: false,
	}, nil
}

func (m *MemoryService) GetOperation(_ context.Context, p Principal, operationID string) (OperationStatusView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	op, ok := m.ops[operationID]
	if !ok || op.owner != p {
		return OperationStatusView{}, &DomainError{HTTPStatus: http.StatusNotFound, ReasonCode: "NOT_FOUND", Message: "resource unavailable"}
	}
	return op.view, nil
}
