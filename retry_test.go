package chatqus

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// testSendKey is a UUID idempotency key, the form the server accepts as a
// client_message_id.
const testSendKey = "5f0c8a52-9a1e-4d63-8f1b-2c4d6e8fa0b1"

// sentMessageJSON is a stored message as a send answers it.
const sentMessageJSON = `{"conversation_id":"c1","direction":"outbound","type":"text","content":{"text":"hi"},"status":"pending","created_at":"2026-08-03T07:00:00Z"}`

func TestGetRetriesOnServerError(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	if err := c.Get(context.Background(), "/api/thing", nil, nil); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
}

func TestPostWithoutIdempotencyKeyDoesNotRetry(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})

	err := c.Post(context.Background(), "/api/thing", map[string]string{"a": "b"}, nil)
	if !IsServerError(err) {
		t.Fatalf("err = %v, want a 5xx APIError", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1 — an unkeyed POST must not be retried", got)
	}
}

// The server deduplicates nothing but a message send, so a key does not make
// any other POST safe to repeat after a 5xx (it may have been carried out).
func TestPostWithIdempotencyKeyIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})

	err := c.Post(context.Background(), "/api/thing", map[string]string{"a": "b"}, nil,
		WithIdempotencyKey(testSendKey))
	if !IsServerError(err) {
		t.Fatalf("err = %v, want a 5xx APIError", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
}

func TestKeyedSendRetriesAndReplaysBody(t *testing.T) {
	var calls atomic.Int32
	bodies := make(chan string, 4)
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
			return
		}
		bodies <- string(raw)
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(sentMessageJSON))
	})

	_, err := c.Conversations.SendMessage(context.Background(), "c1", TextMessage("hi"),
		WithIdempotencyKey(testSendKey))
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
	close(bodies)
	want := `{"type":"text","content":{"text":"hi"},"client_message_id":"` + testSendKey + `"}`
	for body := range bodies {
		if body != want {
			t.Errorf("attempt body = %q, want %q replayed", body, want)
		}
	}
}

// A send's own ClientMessageID wins over the key, and makes the send retryable
// without one.
func TestSendWithOwnClientMessageIDRetries(t *testing.T) {
	const own = "0b7e2d4c-6a8f-4e1d-9c3b-5a7f9e1d3c2b"
	var calls atomic.Int32
	var lastBody string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(sentMessageJSON))
	})

	req := TextMessage("hi")
	req.ClientMessageID = own
	if _, err := c.Conversations.SendMessage(context.Background(), "c1", req, WithIdempotencyKey(testSendKey)); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
	if !strings.Contains(lastBody, `"client_message_id":"`+own+`"`) {
		t.Errorf("body = %s, want the send's own client_message_id", lastBody)
	}
}

// A key the server would refuse (not a UUID, or the nil one) is not sent, and
// the send is then not retried after a 5xx.
func TestSendWithUnusableKeyIsNotRetried(t *testing.T) {
	for _, key := range []string{"key-1", "00000000-0000-0000-0000-000000000000"} {
		var calls atomic.Int32
		var body string
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			body = string(raw)
			calls.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		})

		_, err := c.Conversations.SendMessage(context.Background(), "c1", TextMessage("hi"), WithIdempotencyKey(key))
		if !IsServerError(err) {
			t.Fatalf("key %q: err = %v, want a 5xx APIError", key, err)
		}
		if got := calls.Load(); got != 1 {
			t.Errorf("key %q: calls = %d, want 1", key, got)
		}
		if strings.Contains(body, "client_message_id") {
			t.Errorf("key %q: body = %s, want no client_message_id", key, body)
		}
	}
}

// SendMessage must not write into the caller's option slice when it appends
// its own option.
func TestSendMessageLeavesCallerOptionsAlone(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sentMessageJSON))
	})

	opts := make([]RequestOption, 1, 4)
	opts[0] = WithIdempotencyKey(testSendKey)
	sentinel := WithRequestRetries(7)
	spare := append(opts, sentinel)[1:2]
	if _, err := c.Conversations.SendMessage(context.Background(), "c1", TextMessage("hi"), opts...); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	cfg := newRequestConfig(spare)
	if cfg.maxRetries == nil || *cfg.maxRetries != 7 || cfg.repeatable {
		t.Error("SendMessage overwrote the spare capacity of the caller's option slice")
	}
}

func TestKeyedSendWaitsOutSendInProgress(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"message":"This message is still being sent. Try again in a moment.","code":409,"reason":"send_in_progress"}}`))
			return
		}
		_, _ = w.Write([]byte(sentMessageJSON))
	})

	if _, err := c.Conversations.SendMessage(context.Background(), "c1", TextMessage("hi"), WithIdempotencyKey(testSendKey)); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
}

// Another 409 (a key reused for a different message), or one with no body, is
// final even on a keyed send.
func TestKeyedSendDoesNotRetryOtherConflicts(t *testing.T) {
	for _, body := range []string{`{"error":{"message":"client_message_id was used for another message","code":409}}`, ""} {
		var calls atomic.Int32
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(body))
		})

		_, err := c.Conversations.SendMessage(context.Background(), "c1", TextMessage("hi"), WithIdempotencyKey(testSendKey))
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusConflict {
			t.Fatalf("body %q: err = %v, want the 409", body, err)
		}
		if got := calls.Load(); got != 1 {
			t.Errorf("body %q: calls = %d, want 1", body, got)
		}
	}
}

// A send_in_progress on a request that is not a deduplicated send stays final.
func TestUnkeyedSendInProgressIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"message":"busy","code":409,"reason":"send_in_progress"}}`))
	})

	if err := c.Post(context.Background(), "/api/thing", map[string]string{}, nil); err == nil {
		t.Fatal("Post: nil error, want the 409")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
}

// A 429 without Retry-After is a quota or a lockout (an hourly new-chat limit,
// an OTP cooldown), which an early retry cannot pass.
func TestRateLimitWithoutRetryAfterIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"This WhatsApp QR number can start 30 new chats per hour","code":429}}`))
	})

	err := c.Get(context.Background(), "/api/thing", nil, nil)
	if !IsRateLimited(err) {
		t.Fatalf("err = %v, want the 429", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
}

// A Retry-After over a minute is returned to the caller instead of waited out,
// on a 429 and on a 5xx alike.
func TestLongRetryAfterIsNotWaitedOut(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		var calls atomic.Int32
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Retry-After", "61")
			w.WriteHeader(status)
		})

		start := time.Now()
		if err := c.Get(context.Background(), "/api/thing", nil, nil); err == nil {
			t.Fatalf("status %d: nil error, want it returned", status)
		}
		if got := calls.Load(); got != 1 {
			t.Errorf("status %d: calls = %d, want 1", status, got)
		}
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Errorf("status %d: took %v, want an immediate return", status, elapsed)
		}
	}
}

// A Retry-After too large for time.Duration must not overflow into a negative
// wait, which would retry at once.
func TestHugeRetryAfterIsReturnedNotRetried(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "9223372037")
		w.WriteHeader(http.StatusTooManyRequests)
	})

	if err := c.Get(context.Background(), "/api/thing", nil, nil); !IsRateLimited(err) {
		t.Fatalf("err = %v, want the 429 returned", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
	if d, ok := retryAfter(http.Header{"Retry-After": {"9223372037"}}); !ok || d <= maxRetryAfter {
		t.Errorf("retryAfter = (%v, %v), want more than %v", d, ok, maxRetryAfter)
	}
}

func TestRetryableStatusHonoursAMinuteOfRetryAfter(t *testing.T) {
	header := http.Header{"Retry-After": {"60"}}
	if !retryableStatus(http.StatusServiceUnavailable, http.MethodGet, &requestConfig{}, header, nil) {
		t.Error("a GET 503 with Retry-After: 60 must be retried")
	}
	if !retryableStatus(http.StatusTooManyRequests, http.MethodPost, &requestConfig{}, header, nil) {
		t.Error("a POST 429 with Retry-After: 60 must be retried")
	}
}

func TestRateLimitRetriesEvenWithoutKey(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	if err := c.Post(context.Background(), "/api/thing", map[string]string{}, nil); err != nil {
		t.Fatalf("Post: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("calls = %d, want 2 — 429 retries for every method", got)
	}
}

func TestRetriesExhaustAndReturnLastError(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	})

	err := c.Get(context.Background(), "/api/thing", nil, nil)
	if !IsServerError(err) {
		t.Fatalf("err = %v, want a 5xx APIError", err)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("calls = %d, want 3 (1 attempt + 2 retries)", got)
	}
}

func TestCancelledContextStopsRetries(t *testing.T) {
	var calls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		cancel()
		w.WriteHeader(http.StatusServiceUnavailable)
	})

	if err := c.Get(ctx, "/api/thing", nil, nil); err == nil {
		t.Fatal("Get returned nil error, want an error")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1 — a cancelled context must stop retries", got)
	}
}

func TestTransportErrorRetriesOnGet(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			// Close the connection without a response. t.Error, not t.Fatal:
			// this runs on the server's goroutine, where Fatal is illegal.
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Error("ResponseWriter is not a Hijacker")
				return
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				t.Errorf("Hijack: %v", err)
				return
			}
			_ = conn.Close()
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient("os_test_key", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	c.backoff = func(int) time.Duration { return 0 }

	if err := c.Get(context.Background(), "/api/thing", nil, nil); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
}

func TestDefaultBackoffBounds(t *testing.T) {
	for attempt := range 8 {
		ceiling := min(retryMaxDelay, retryBaseDelay<<uint(attempt))
		for range 50 {
			d := defaultBackoff(attempt)
			if d < 0 || d > ceiling {
				t.Fatalf("defaultBackoff(%d) = %v, want within [0, %v]", attempt, d, ceiling)
			}
		}
	}
}

func TestRetryAfterParsing(t *testing.T) {
	cases := []struct {
		header string
		want   time.Duration
		ok     bool
	}{
		{"2", 2 * time.Second, true},
		{"0", 0, true},
		{"-1", 0, false},
		{"soon", 0, false},
		{"", 0, false},
	}
	for _, tc := range cases {
		h := http.Header{}
		if tc.header != "" {
			h.Set("Retry-After", tc.header)
		}
		got, ok := retryAfter(h)
		if ok != tc.ok || got != tc.want {
			t.Errorf("retryAfter(%q) = (%v, %v), want (%v, %v)", tc.header, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSleepCtxReturnsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepCtx(ctx, time.Hour); err == nil {
		t.Error("sleepCtx on a cancelled context returned nil, want an error")
	}
}
