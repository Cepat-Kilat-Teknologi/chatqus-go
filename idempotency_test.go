package omnistream

import (
	"context"
	"net/http"
	"regexp"
	"testing"
)

var uuidV4Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestNewIdempotencyKeyFormat(t *testing.T) {
	key, err := NewIdempotencyKey()
	if err != nil {
		t.Fatalf("NewIdempotencyKey: %v", err)
	}
	if !uuidV4Pattern.MatchString(key) {
		t.Errorf("key = %q, want an RFC 4122 version 4 UUID", key)
	}
}

func TestNewIdempotencyKeyIsRandom(t *testing.T) {
	seen := make(map[string]bool, 100)
	for range 100 {
		key, err := NewIdempotencyKey()
		if err != nil {
			t.Fatalf("NewIdempotencyKey: %v", err)
		}
		if seen[key] {
			t.Fatalf("duplicate key %q within 100 draws", key)
		}
		seen[key] = true
	}
}

func TestWithIdempotencyKeySetsHeader(t *testing.T) {
	var got string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Idempotency-Key")
		_, _ = w.Write([]byte(`{}`))
	})

	err := c.Post(context.Background(), "/api/thing", map[string]string{"a": "b"}, nil,
		WithIdempotencyKey("key-123"))
	if err != nil {
		t.Fatalf("Post: %v", err)
	}
	if got != "key-123" {
		t.Errorf("Idempotency-Key = %q, want key-123", got)
	}
}

func TestNoIdempotencyHeaderWhenUnset(t *testing.T) {
	var present bool
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, present = r.Header["Idempotency-Key"]
		_, _ = w.Write([]byte(`{}`))
	})

	if err := c.Post(context.Background(), "/api/thing", map[string]string{}, nil); err != nil {
		t.Fatalf("Post: %v", err)
	}
	if present {
		t.Error("Idempotency-Key header was sent without the option")
	}
}

func TestWithRequestRetriesOverridesClient(t *testing.T) {
	cfg := newRequestConfig([]RequestOption{WithRequestRetries(5)})
	if cfg.maxRetries == nil || *cfg.maxRetries != 5 {
		t.Errorf("cfg.maxRetries = %v, want 5", cfg.maxRetries)
	}
}

// WithMaxRetries rejects a negative count; a RequestOption cannot report an
// error, so the negative is normalised to the zero it already behaved as
// rather than stored as-is.
func TestWithRequestRetriesClampsNegative(t *testing.T) {
	cfg := newRequestConfig([]RequestOption{WithRequestRetries(-3)})
	if cfg.maxRetries == nil || *cfg.maxRetries != 0 {
		t.Errorf("cfg.maxRetries = %v, want 0", cfg.maxRetries)
	}
}

func TestWithRequestRetriesNegativeDisablesRetries(t *testing.T) {
	var calls int
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusServiceUnavailable)
	})

	err := c.Get(context.Background(), "/api/thing", nil, nil, WithRequestRetries(-3))
	if !IsServerError(err) {
		t.Fatalf("err = %v, want a 5xx APIError", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1 — a negative retry count means no retries", calls)
	}
}
