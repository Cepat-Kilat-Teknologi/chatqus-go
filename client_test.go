package chatqus

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// newTestClient points a client at a test server and disables backoff delays.
func newTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c, err := NewClient("os_test_key", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	c.backoff = func(int) time.Duration { return 0 }
	return c, srv
}

func TestNewClientRejectsEmptyKey(t *testing.T) {
	if _, err := NewClient(""); err == nil {
		t.Error("NewClient(\"\") returned nil error, want an error")
	}
}

func TestNewClientDefaults(t *testing.T) {
	c, err := NewClient("os_test_key")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if c.baseURL != DefaultBaseURL {
		t.Errorf("baseURL = %q, want %q", c.baseURL, DefaultBaseURL)
	}
	if c.timeout != DefaultTimeout {
		t.Errorf("timeout = %v, want %v", c.timeout, DefaultTimeout)
	}
	if c.maxRetries != DefaultMaxRetries {
		t.Errorf("maxRetries = %d, want %d", c.maxRetries, DefaultMaxRetries)
	}
}

func TestNewClientTrimsTrailingSlash(t *testing.T) {
	c, err := NewClient("os_test_key", WithBaseURL("https://example.test///"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if c.baseURL != "https://example.test" {
		t.Errorf("baseURL = %q, want %q", c.baseURL, "https://example.test")
	}
}

func TestNewClientRejectsBadBaseURL(t *testing.T) {
	if _, err := NewClient("os_test_key", WithBaseURL("://nope")); err == nil {
		t.Error("WithBaseURL(\"://nope\") returned nil error, want an error")
	}
}

func TestNewClientRejectsNegativeRetries(t *testing.T) {
	if _, err := NewClient("os_test_key", WithMaxRetries(-1)); err == nil {
		t.Error("WithMaxRetries(-1) returned nil error, want an error")
	}
}

func TestGetSendsAuthAndDecodes(t *testing.T) {
	var gotKey, gotAccept, gotUA, gotPath, gotQuery string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-API-Key")
		gotAccept = r.Header.Get("Accept")
		gotUA = r.Header.Get("User-Agent")
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":"abc","contact_id":"def","status":"open","contact_channel":"whatsapp"}]`))
	})

	var out []Conversation
	err := c.Get(context.Background(), "/api/conversations", url.Values{"status": {"open"}}, &out)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if gotKey != "os_test_key" {
		t.Errorf("X-API-Key = %q, want %q", gotKey, "os_test_key")
	}
	if gotAccept != "application/json" {
		t.Errorf("Accept = %q, want application/json", gotAccept)
	}
	if !strings.HasPrefix(gotUA, "chatqus-go/") {
		t.Errorf("User-Agent = %q, want a chatqus-go/ prefix", gotUA)
	}
	if gotPath != "/api/conversations" {
		t.Errorf("path = %q, want /api/conversations", gotPath)
	}
	if gotQuery != "status=open" {
		t.Errorf("query = %q, want status=open", gotQuery)
	}
	if len(out) != 1 || out[0].ID != "abc" {
		t.Errorf("out = %+v, want one conversation with ID abc", out)
	}
}

func TestWithUserAgentAppends(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient("os_test_key", WithBaseURL(srv.URL), WithUserAgent("billing-sync/1.4"))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if err := c.Get(context.Background(), "/api/ping", nil, nil); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !strings.HasPrefix(gotUA, "chatqus-go/") || !strings.HasSuffix(gotUA, "billing-sync/1.4") {
		t.Errorf("User-Agent = %q, want the SDK agent followed by the custom one", gotUA)
	}
}

func TestPostSendsJSONBody(t *testing.T) {
	var gotBody, gotContentType, gotMethod string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotContentType = r.Header.Get("Content-Type")
		buf := new(strings.Builder)
		_, _ = io.Copy(buf, r.Body)
		gotBody = buf.String()
		_, _ = w.Write([]byte(`{"conversation_id":"c1","direction":"outbound","type":"text","content":{"text":"halo"},"status":"pending","created_at":"2026-08-03T07:00:00Z"}`))
	})

	var out Message
	err := c.Post(context.Background(), "/api/conversations/c1/messages", TextMessage("halo"), &out)
	if err != nil {
		t.Fatalf("Post: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}
	if gotBody != `{"type":"text","content":{"text":"halo"}}` {
		t.Errorf("body = %s, want the marshalled send request", gotBody)
	}
	if out.Status != StatusPending {
		t.Errorf("out.Status = %q, want pending", out.Status)
	}
}

// The API has many PATCH endpoints and no typed helper reaches them; the named
// verbs cover only GET, POST, and DELETE.
func TestRequestSendsArbitraryMethodWithQueryAndBody(t *testing.T) {
	var gotMethod, gotPath, gotQuery, gotBody string
	var keyHeaderSent bool
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.RawQuery
		_, keyHeaderSent = r.Header["Idempotency-Key"]
		buf := new(strings.Builder)
		_, _ = io.Copy(buf, r.Body)
		gotBody = buf.String()
		_, _ = w.Write([]byte(`{"id":"cmp-1","name":"renewals"}`))
	})

	var out struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	err := c.Request(context.Background(), http.MethodPatch, "/api/campaigns/cmp-1",
		url.Values{"notify": {"true"}},
		map[string]string{"name": "renewals"},
		&out,
		WithIdempotencyKey("patch-1"),
	)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if gotMethod != http.MethodPatch {
		t.Errorf("method = %q, want PATCH", gotMethod)
	}
	if gotPath != "/api/campaigns/cmp-1" || gotQuery != "notify=true" {
		t.Errorf("request = %s?%s, want /api/campaigns/cmp-1?notify=true", gotPath, gotQuery)
	}
	if gotBody != `{"name":"renewals"}` {
		t.Errorf("body = %s, want the marshalled map", gotBody)
	}
	if keyHeaderSent {
		t.Error("Idempotency-Key header sent; the server reads none")
	}
	if out.Name != "renewals" {
		t.Errorf("out = %+v, want the decoded response", out)
	}
}

// Request runs the full pipeline, retries included, not just a bare round trip:
// a PATCH is retried on a rate limit, as the named verbs are.
func TestRequestRetriesLikeTheNamedVerbs(t *testing.T) {
	var attempts int
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	err := c.Request(context.Background(), http.MethodPatch, "/api/campaigns/cmp-1", nil, nil, nil)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if attempts != 2 {
		t.Errorf("attempts = %d, want 2 — a rate-limited PATCH must be retried after Retry-After", attempts)
	}
}

// An idempotency key no longer makes a non-GET retryable: the server
// deduplicates nothing but a message send, so a 503 PATCH may have been done.
func TestRequestWithIdempotencyKeyIsNotRetriedOnServerError(t *testing.T) {
	var attempts int
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusServiceUnavailable)
	})

	err := c.Request(context.Background(), http.MethodPatch, "/api/campaigns/cmp-1", nil, nil, nil,
		WithIdempotencyKey("5f0c8a52-9a1e-4d63-8f1b-2c4d6e8fa0b1"))
	if !IsServerError(err) {
		t.Fatalf("err = %v, want the 503", err)
	}
	if attempts != 1 {
		t.Errorf("attempts = %d, want 1", attempts)
	}
}

func TestRequestPropagatesAPIError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"message":"campaign not found","code":404}}`))
	})
	err := c.Request(context.Background(), http.MethodPatch, "/api/campaigns/nope", nil, nil, nil)
	if !IsNotFound(err) {
		t.Errorf("err = %v, want a 404 APIError", err)
	}
}

// Do needs an absolute URL, which callers cannot build without the base URL.
func TestBaseURLIsReadable(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("raw"))
	})
	if c.BaseURL() != srv.URL {
		t.Errorf("BaseURL() = %q, want %q", c.BaseURL(), srv.URL)
	}

	req, err := http.NewRequest(http.MethodGet, c.BaseURL()+"/api/media/x", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := c.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

func TestBaseURLReportsTheDefault(t *testing.T) {
	c, err := NewClient("os_test_key")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if c.BaseURL() != DefaultBaseURL {
		t.Errorf("BaseURL() = %q, want %q", c.BaseURL(), DefaultBaseURL)
	}
}

func TestNon2xxReturnsAPIError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":{"message":"not found","code":404}}`))
	})

	err := c.Get(context.Background(), "/api/conversations/missing", nil, nil)
	if !IsNotFound(err) {
		t.Fatalf("err = %v, want a 404 APIError", err)
	}
}

func TestNoContentSkipsDecode(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	var out map[string]any
	if err := c.Get(context.Background(), "/api/thing", nil, &out); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if out != nil {
		t.Errorf("out = %v, want nil for a 204", out)
	}
}

func TestDeleteUsesDeleteMethod(t *testing.T) {
	var gotMethod string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		w.WriteHeader(http.StatusNoContent)
	})
	if err := c.Delete(context.Background(), "/api/api-keys/k1", nil); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if gotMethod != http.MethodDelete {
		t.Errorf("method = %q, want DELETE", gotMethod)
	}
}

func TestTimeoutProducesNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient("os_test_key", WithBaseURL(srv.URL), WithTimeout(50*time.Millisecond), WithMaxRetries(0))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	err = c.Get(context.Background(), "/api/slow", nil, nil)

	var netErr *NetworkError
	if !errors.As(err, &netErr) {
		t.Fatalf("err = %v, want a *NetworkError", err)
	}
	if !netErr.TimedOut {
		t.Error("NetworkError.TimedOut = false, want true")
	}
}

// TestCancelledParentContextProducesNetworkError distinguishes a caller
// cancellation from a per-attempt deadline expiry (TestTimeoutProducesNetworkError
// above): attempt sets TimedOut only when the parent context is still live but
// the per-attempt deadline fired. A caller-driven cancellation must report
// TimedOut == false.
func TestCancelledParentContextProducesNetworkError(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient("os_test_key", WithBaseURL(srv.URL), WithMaxRetries(0))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()

	err = c.Get(ctx, "/api/slow", nil, nil)

	var netErr *NetworkError
	if !errors.As(err, &netErr) {
		t.Fatalf("err = %v, want a *NetworkError", err)
	}
	if netErr.TimedOut {
		t.Error("NetworkError.TimedOut = true, want false for caller cancellation")
	}
}

// http.Client.Timeout is enforced by net/http, not by the per-attempt context,
// so classifying the failure from the context alone reported a plain timeout
// as TimedOut == false — the flag the README tells callers to branch on.
func TestSuppliedHTTPClientTimeoutIsReportedAsTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient("os_test_key",
		WithBaseURL(srv.URL),
		WithHTTPClient(&http.Client{Timeout: 50 * time.Millisecond}),
		WithTimeout(30*time.Second), // deliberately far longer: the client's own clock must win
		WithMaxRetries(0),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	err = c.Get(context.Background(), "/api/slow", nil, nil)

	var netErr *NetworkError
	if !errors.As(err, &netErr) {
		t.Fatalf("err = %v, want a *NetworkError", err)
	}
	if !netErr.TimedOut {
		t.Error("NetworkError.TimedOut = false, want true for an http.Client.Timeout expiry")
	}
}

// Do bypasses the retry pipeline, so it classifies timeouts on its own.
func TestDoReportsSuppliedClientTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient("os_test_key",
		WithBaseURL(srv.URL),
		WithHTTPClient(&http.Client{Timeout: 50 * time.Millisecond}),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/slow", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	_, err = c.Do(context.Background(), req)

	var netErr *NetworkError
	if !errors.As(err, &netErr) {
		t.Fatalf("err = %v, want a *NetworkError", err)
	}
	if !netErr.TimedOut {
		t.Error("NetworkError.TimedOut = false, want true for an http.Client.Timeout expiry")
	}
}

// timeoutOnlyError reports a timeout but is not a net.Error: it lacks
// Temporary(). os.IsTimeout still recognises it, which is why isTimeoutError
// checks both.
type timeoutOnlyError struct{}

func (timeoutOnlyError) Error() string { return "deadline exceeded" }
func (timeoutOnlyError) Timeout() bool { return true }

func TestIsTimeoutError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"plain", errors.New("connection reset"), false},
		{"net.Error timeout", &net.DNSError{IsTimeout: true}, true},
		{"net.Error non-timeout", &net.DNSError{}, false},
		{"wrapped net.Error", fmt.Errorf("get: %w", &net.DNSError{IsTimeout: true}), true},
		{"os.IsTimeout only", timeoutOnlyError{}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isTimeoutError(tc.err); got != tc.want {
				t.Errorf("isTimeoutError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestMalformedJSONResponseIsAnError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id": `))
	})
	var out Conversation
	if err := c.Get(context.Background(), "/api/conversations/x", nil, &out); err == nil {
		t.Error("Get on a truncated JSON body returned nil error, want an error")
	}
}

// roundTripFunc adapts a function to http.RoundTripper, letting tests fake
// transport-level behaviour (a broken response body, a custom transport)
// without spinning up a real listener.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// errorReadCloser is an io.ReadCloser whose Read always fails, simulating a
// connection that drops mid-body.
type errorReadCloser struct{}

func (errorReadCloser) Read([]byte) (int, error) { return 0, errors.New("boom: connection reset") }
func (errorReadCloser) Close() error             { return nil }

func TestNewClientRejectsNonPositiveTimeout(t *testing.T) {
	if _, err := NewClient("os_test_key", WithTimeout(0)); err == nil {
		t.Error("WithTimeout(0) returned nil error, want an error")
	}
}

func TestNewClientRejectsBaseURLWithoutScheme(t *testing.T) {
	if _, err := NewClient("os_test_key", WithBaseURL("example.test")); err == nil {
		t.Error("WithBaseURL(\"example.test\") returned nil error, want an error")
	}
}

func TestNewClientRejectsEmptyUserAgent(t *testing.T) {
	if _, err := NewClient("os_test_key", WithUserAgent("")); err == nil {
		t.Error("WithUserAgent(\"\") returned nil error, want an error")
	}
}

func TestWithHTTPClientRejectsNil(t *testing.T) {
	if _, err := NewClient("os_test_key", WithHTTPClient(nil)); err == nil {
		t.Error("WithHTTPClient(nil) returned nil error, want an error")
	}
}

func TestWithHTTPClientUsesSuppliedTransport(t *testing.T) {
	var gotMethod string
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotMethod = r.Method
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{}`)),
			Header:     make(http.Header),
		}, nil
	})
	c, err := NewClient("os_test_key", WithHTTPClient(&http.Client{Transport: transport}))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if err := c.Get(context.Background(), "/api/ping", nil, nil); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("method = %q, want GET", gotMethod)
	}
}

func TestRequestOptionIsAppliedToAttempt(t *testing.T) {
	var attempts int
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// A locally built RequestOption, so this exercises only that
	// newRequestConfig applies whatever options it is given, independently of
	// what any particular exported option does.
	markRepeatable := func(cfg *requestConfig) { cfg.repeatable = true }
	if err := c.Post(context.Background(), "/api/conversations/c1/messages", nil, nil, markRepeatable); err != nil {
		t.Fatalf("Post: %v", err)
	}
	if attempts != 2 {
		t.Errorf("attempts = %d, want 2 — the option must have marked the POST repeatable", attempts)
	}
}

func TestPostMarshalErrorIsWrapped(t *testing.T) {
	c, err := NewClient("os_test_key")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	// A channel cannot be marshalled to JSON; do must surface that failure
	// rather than attempt a request with a malformed body.
	err = c.Post(context.Background(), "/api/conversations/c1/messages", make(chan int), nil)
	if err == nil {
		t.Error("Post with an unmarshallable body returned nil error, want an error")
	}
}

func TestAttemptRejectsInvalidMethod(t *testing.T) {
	c, err := NewClient("os_test_key")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	// attempt is unexported; called directly here (same package) to reach the
	// http.NewRequestWithContext failure branch, which no exported verb can
	// trigger since Get/Post/Delete fix their own valid methods.
	_, _, _, err = c.attempt(context.Background(), "BAD METHOD", "http://example.test/x", nil, &requestConfig{})
	if err == nil {
		t.Error("attempt with an invalid method returned nil error, want an error")
	}
}

func TestDoSurfacesNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	addr := srv.URL
	srv.Close() // closed before use: the connection is refused

	c, err := NewClient("os_test_key", WithBaseURL(addr))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	req, err := http.NewRequest(http.MethodGet, addr+"/api/x", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	_, err = c.Do(context.Background(), req)

	var netErr *NetworkError
	if !errors.As(err, &netErr) {
		t.Fatalf("err = %v, want a *NetworkError", err)
	}
}

func TestAttemptSurfacesReadBodyError(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       errorReadCloser{},
			Header:     make(http.Header),
		}, nil
	})
	c, err := NewClient("os_test_key", WithHTTPClient(&http.Client{Transport: transport}))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	err = c.Get(context.Background(), "/api/x", nil, nil)

	var netErr *NetworkError
	if !errors.As(err, &netErr) {
		t.Fatalf("err = %v, want a *NetworkError", err)
	}
}

func TestDoReturnsRawResponse(t *testing.T) {
	c, srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") == "" {
			t.Error("Do did not attach the API key")
		}
		_, _ = w.Write([]byte("raw bytes"))
	})

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/media/x", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := c.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	buf := new(strings.Builder)
	if _, err := io.Copy(buf, resp.Body); err != nil {
		t.Fatalf("read body: %v", err)
	}
	if buf.String() != "raw bytes" {
		t.Errorf("body = %q, want %q", buf.String(), "raw bytes")
	}
}
