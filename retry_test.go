package omnistream

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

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

func TestPostWithIdempotencyKeyRetriesAndReplaysBody(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	err := c.Post(context.Background(), "/api/thing", map[string]string{"a": "b"}, nil,
		WithIdempotencyKey("key-1"))
	if err != nil {
		t.Fatalf("Post: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
	close(bodies)
	for body := range bodies {
		if body != `{"a":"b"}` {
			t.Errorf("attempt body = %q, want the original payload replayed", body)
		}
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
