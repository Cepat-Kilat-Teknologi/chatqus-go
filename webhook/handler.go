package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// DefaultMaxBodyBytes bounds how much of a delivery body is read.
const DefaultMaxBodyBytes int64 = 1 << 20 // 1 MiB

// HandlerFunc processes one event. Returning an error makes the handler reply
// 500, which asks the dispatcher to retry the delivery later.
type HandlerFunc func(ctx context.Context, e Event) error

// Handler verifies and dispatches inbound webhook deliveries. It implements
// http.Handler.
//
// Register callbacks with On and OnAny before serving; Handler is not safe for
// concurrent registration once it is in use.
type Handler struct {
	secret       string
	maxBodyBytes int64
	byType       map[EventType]HandlerFunc
	anyHandler   HandlerFunc
}

// HandlerOption configures a Handler.
type HandlerOption func(*Handler)

// WithMaxBodyBytes caps the delivery body size. Bodies above the cap are
// rejected with 413.
func WithMaxBodyBytes(n int64) HandlerOption {
	return func(h *Handler) {
		if n > 0 {
			h.maxBodyBytes = n
		}
	}
}

// NewHandler builds a webhook handler that verifies deliveries against secret.
//
// The handler checks both the primary and previous-secret signature headers,
// so a server-side secret rotation needs no change here.
//
// An empty secret is an error, not a handler that rejects everything: Verify
// fails closed on an unset secret, and the dispatcher suspends a webhook after
// ten consecutive failures, so a typo in an environment variable would take the
// integration down with no diagnostic anywhere.
func NewHandler(secret string, opts ...HandlerOption) (*Handler, error) {
	if secret == "" {
		return nil, errors.New("webhook: secret must not be empty")
	}
	h := &Handler{
		secret:       secret,
		maxBodyBytes: DefaultMaxBodyBytes,
		byType:       make(map[EventType]HandlerFunc),
	}
	for _, opt := range opts {
		opt(h)
	}
	return h, nil
}

// On registers a callback for one event type, replacing any previous callback
// for that type.
func (h *Handler) On(t EventType, fn HandlerFunc) { h.byType[t] = fn }

// OnAny registers a fallback callback for event types with no specific
// handler, including types this SDK version does not know about.
func (h *Handler) OnAny(fn HandlerFunc) { h.anyHandler = fn }

// ServeHTTP verifies the signature, decodes the event, and dispatches it.
//
// The order matters: the body is read and verified before any parsing, because
// an unverified body is untrusted input.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "cannot read body", http.StatusBadRequest)
		return
	}

	if !VerifyWithRotation(body, h.secret,
		r.Header.Get(SignatureHeader),
		r.Header.Get(SignaturePreviousHeader)) {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}

	var event Event
	if err := json.Unmarshal(body, &event); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	event.Raw = json.RawMessage(body)

	fn, ok := h.byType[event.Type]
	if !ok {
		fn = h.anyHandler
	}
	// An unregistered event type is acknowledged, not rejected: the
	// dispatcher suspends a webhook after ten consecutive failures, and a new
	// server-side event type must not trigger that.
	if fn == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if err := fn(r.Context(), event); err != nil {
		http.Error(w, "handler error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
