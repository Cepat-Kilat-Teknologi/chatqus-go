package webhook

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const samplePayload = `{
	"event_type": "message.received",
	"timestamp": "2026-08-03T07:00:00Z",
	"data": {
		"conversation_id": "11111111-1111-1111-1111-111111111111",
		"contact_id": "22222222-2222-2222-2222-222222222222",
		"assigned_agent_id": null,
		"message": {
			"id": "68a0000000000000000000aa",
			"direction": "inbound",
			"msg_type": "text",
			"content_preview": "halo",
			"created_at": "2026-08-03T07:00:00Z"
		}
	}
}`

// newTestHandler builds a handler, failing the test if construction errors.
func newTestHandler(t *testing.T, secret string, opts ...HandlerOption) *Handler {
	t.Helper()
	h, err := NewHandler(secret, opts...)
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	return h
}

// signedRequest builds a POST carrying a correctly signed body.
func signedRequest(t *testing.T, body, secret string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/chatqus", strings.NewReader(body))
	req.Header.Set(SignatureHeader, computeSignature([]byte(body), secret))
	return req
}

func TestHandlerDispatchesTypedEvent(t *testing.T) {
	var got Event
	h := newTestHandler(t, testSecret)
	h.On(EventMessageReceived, func(ctx context.Context, e Event) error {
		got = e
		return nil
	})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, signedRequest(t, samplePayload, testSecret))

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if got.Type != EventMessageReceived {
		t.Errorf("Type = %q, want message.received", got.Type)
	}
	if got.Data.ConversationID != "11111111-1111-1111-1111-111111111111" {
		t.Errorf("ConversationID = %q, want the payload value", got.Data.ConversationID)
	}
	if got.Data.AssignedAgentID != nil {
		t.Errorf("AssignedAgentID = %v, want nil", got.Data.AssignedAgentID)
	}
	if got.Data.Message == nil {
		t.Fatal("Message = nil, want a preview")
	}
	if got.Data.Message.Type != "text" {
		t.Errorf("Message.Type = %q, want text — check the msg_type JSON tag", got.Data.Message.Type)
	}
	if got.Data.Message.ContentPreview != "halo" {
		t.Errorf("Message.ContentPreview = %q, want halo", got.Data.Message.ContentPreview)
	}
	if got.Timestamp.Year() != 2026 {
		t.Errorf("Timestamp = %v, want a 2026 timestamp", got.Timestamp)
	}
	if len(got.Raw) == 0 {
		t.Error("Raw is empty, want the full request body")
	}
}

// An unset secret env var used to build a handler that 401s every delivery.
// The dispatcher suspends a webhook after ten consecutive failures, so the typo
// became an outage with nothing to diagnose it by. Fail at construction instead.
func TestNewHandlerRejectsEmptySecret(t *testing.T) {
	h, err := NewHandler("")
	if err == nil {
		t.Fatal("NewHandler(\"\") returned nil error, want an error")
	}
	if h != nil {
		t.Errorf("handler = %+v, want nil", h)
	}
	if !strings.Contains(err.Error(), "secret") {
		t.Errorf("error = %q, want it to name the missing secret", err)
	}
}

func TestNewHandlerAppliesOptions(t *testing.T) {
	h := newTestHandler(t, testSecret, WithMaxBodyBytes(64))
	if h.maxBodyBytes != 64 {
		t.Errorf("maxBodyBytes = %d, want 64", h.maxBodyBytes)
	}
	// A non-positive cap is ignored, leaving the default in place.
	def := newTestHandler(t, testSecret, WithMaxBodyBytes(0))
	if def.maxBodyBytes != DefaultMaxBodyBytes {
		t.Errorf("maxBodyBytes = %d, want the %d default", def.maxBodyBytes, DefaultMaxBodyBytes)
	}
}

func TestHandlerRejectsNonPost(t *testing.T) {
	h := newTestHandler(t, testSecret)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/webhooks/chatqus", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", rec.Code)
	}
}

func TestHandlerRejectsBadSignatureWithoutParsing(t *testing.T) {
	called := false
	h := newTestHandler(t, testSecret)
	h.OnAny(func(ctx context.Context, e Event) error {
		called = true
		return nil
	})

	req := httptest.NewRequest(http.MethodPost, "/webhooks/chatqus", strings.NewReader(samplePayload))
	req.Header.Set(SignatureHeader, "sha256=deadbeef")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if called {
		t.Error("a callback ran for an unverified payload")
	}
}

func TestHandlerRejectsMissingSignature(t *testing.T) {
	h := newTestHandler(t, testSecret)
	req := httptest.NewRequest(http.MethodPost, "/webhooks/chatqus", strings.NewReader(samplePayload))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestHandlerAcceptsPreviousSignatureDuringRotation(t *testing.T) {
	called := false
	h := newTestHandler(t, "old-secret")
	h.OnAny(func(ctx context.Context, e Event) error {
		called = true
		return nil
	})

	req := httptest.NewRequest(http.MethodPost, "/webhooks/chatqus", strings.NewReader(samplePayload))
	req.Header.Set(SignatureHeader, computeSignature([]byte(samplePayload), "new-secret"))
	req.Header.Set(SignaturePreviousHeader, computeSignature([]byte(samplePayload), "old-secret"))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rec.Code)
	}
	if !called {
		t.Error("callback did not run for a payload signed with the old secret")
	}
}

// A server from before the rename signs only the X-Omnistream-* headers.
func TestHandlerAcceptsLegacySignatureHeader(t *testing.T) {
	called := false
	h := newTestHandler(t, testSecret)
	h.OnAny(func(ctx context.Context, e Event) error {
		called = true
		return nil
	})

	req := httptest.NewRequest(http.MethodPost, "/webhooks/chatqus", strings.NewReader(samplePayload))
	req.Header.Set(LegacySignatureHeader, computeSignature([]byte(samplePayload), testSecret))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rec.Code)
	}
	if !called {
		t.Error("callback did not run for a delivery signed only in the legacy header")
	}
}

func TestHandlerRejectsOversizedBody(t *testing.T) {
	big := strings.Repeat("x", 200)
	h := newTestHandler(t, testSecret, WithMaxBodyBytes(64))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, signedRequest(t, big, testSecret))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413", rec.Code)
	}
}

func TestHandlerRejectsInvalidJSON(t *testing.T) {
	body := `{"event_type": `
	h := newTestHandler(t, testSecret)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, signedRequest(t, body, testSecret))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestHandlerReturns500OnCallbackError(t *testing.T) {
	h := newTestHandler(t, testSecret)
	h.On(EventMessageReceived, func(ctx context.Context, e Event) error {
		return errors.New("downstream unavailable")
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, signedRequest(t, samplePayload, testSecret))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}

// A new server-side event type must not fail the delivery, or the dispatcher
// will auto-suspend the webhook after ten of them.
func TestHandlerAcceptsUnknownEventType(t *testing.T) {
	body := `{"event_type":"conversation.snoozed","timestamp":"2026-08-03T07:00:00Z","data":{"conversation_id":"c1","contact_id":"k1"}}`
	h := newTestHandler(t, testSecret)
	h.On(EventMessageReceived, func(ctx context.Context, e Event) error {
		t.Error("the message.received callback ran for a different event type")
		return nil
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, signedRequest(t, body, testSecret))
	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rec.Code)
	}
}

func TestHandlerOnAnyReceivesUnregisteredTypes(t *testing.T) {
	var seen EventType
	h := newTestHandler(t, testSecret)
	h.OnAny(func(ctx context.Context, e Event) error {
		seen = e.Type
		return nil
	})
	body := `{"event_type":"conversation.resolved","timestamp":"2026-08-03T07:00:00Z","data":{"conversation_id":"c1","contact_id":"k1"}}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, signedRequest(t, body, testSecret))
	if seen != EventConversationResolved {
		t.Errorf("OnAny saw %q, want conversation.resolved", seen)
	}
}

// A registered type-specific handler takes precedence over OnAny.
func TestHandlerPrefersSpecificOverAny(t *testing.T) {
	specific, fallback := false, false
	h := newTestHandler(t, testSecret)
	h.On(EventMessageReceived, func(ctx context.Context, e Event) error {
		specific = true
		return nil
	})
	h.OnAny(func(ctx context.Context, e Event) error {
		fallback = true
		return nil
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, signedRequest(t, samplePayload, testSecret))
	if !specific || fallback {
		t.Errorf("specific = %v, fallback = %v; want the specific handler only", specific, fallback)
	}
}

// Compile-time assertion that Handler satisfies http.Handler. Package scope,
// not a test function: a test body that asserts nothing at runtime is noise.
var _ http.Handler = (*Handler)(nil)
