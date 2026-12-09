package chatqus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Version is the SDK version, reported in the User-Agent header.
const Version = "0.3.0"

// Client defaults.
const (
	// DefaultBaseURL is the API gateway address used when none is supplied.
	DefaultBaseURL = "http://localhost:3000"
	// DefaultTimeout bounds a single HTTP attempt.
	DefaultTimeout = 30 * time.Second
	// DefaultMaxRetries is the number of retries after the first attempt.
	DefaultMaxRetries = 2
)

// Client is an Chatqus API client. It is safe for concurrent use.
type Client struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
	timeout    time.Duration
	maxRetries int
	userAgent  string
	// backoff computes the delay before retry number attempt (0-based). It is
	// a field so tests can make retries instant.
	backoff func(attempt int) time.Duration

	// Conversations accesses the conversation endpoints.
	Conversations *ConversationsService
	// Contacts accesses the contact endpoints.
	Contacts *ContactsService
	// Messages accesses cross-conversation message endpoints.
	Messages *MessagesService
	// Templates accesses the WhatsApp template endpoints.
	Templates *TemplatesService
	// APIKeys accesses the API key endpoints.
	APIKeys *APIKeysService
}

// Option configures a Client during construction.
type Option func(*Client) error

// WithBaseURL sets the API gateway address. Trailing slashes are trimmed.
func WithBaseURL(raw string) Option {
	return func(c *Client) error {
		trimmed := strings.TrimRight(raw, "/")
		parsed, err := url.Parse(trimmed)
		if err != nil {
			return fmt.Errorf("chatqus: invalid base URL %q: %w", raw, err)
		}
		if parsed.Scheme == "" || parsed.Host == "" {
			return fmt.Errorf("chatqus: base URL %q needs a scheme and host", raw)
		}
		c.baseURL = trimmed
		return nil
	}
}

// WithTimeout bounds each individual HTTP attempt. It is not a budget for the
// whole call: a retried request gets a fresh timeout per attempt. Use a
// context deadline to bound the total.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) error {
		if d <= 0 {
			return errors.New("chatqus: timeout must be positive")
		}
		c.timeout = d
		return nil
	}
}

// WithMaxRetries sets how many retries follow a failed attempt. Zero disables
// retries.
func WithMaxRetries(n int) Option {
	return func(c *Client) error {
		if n < 0 {
			return errors.New("chatqus: maxRetries must not be negative")
		}
		c.maxRetries = n
		return nil
	}
}

// WithHTTPClient supplies the underlying HTTP client, for custom transports,
// proxies, or tracing.
//
// A Timeout set on the supplied client stays in force: net/http enforces it
// itself, per attempt, alongside the deadline from WithTimeout, and whichever
// is shorter ends the attempt. Either way the failure surfaces as a
// *NetworkError with TimedOut set.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) error {
		if hc == nil {
			return errors.New("chatqus: http client must not be nil")
		}
		c.httpClient = hc
		return nil
	}
}

// WithUserAgent appends an application identifier to the SDK's own User-Agent.
func WithUserAgent(ua string) Option {
	return func(c *Client) error {
		if ua == "" {
			return errors.New("chatqus: user agent must not be empty")
		}
		c.userAgent = defaultUserAgent() + " " + ua
		return nil
	}
}

func defaultUserAgent() string { return "chatqus-go/" + Version }

// NewClient builds a client authenticated with a REST API key. Create keys in
// the Chatqus dashboard under Developer, API Keys.
func NewClient(apiKey string, opts ...Option) (*Client, error) {
	if apiKey == "" {
		return nil, errors.New("chatqus: apiKey is required")
	}
	c := &Client{
		apiKey:     apiKey,
		baseURL:    DefaultBaseURL,
		httpClient: &http.Client{},
		timeout:    DefaultTimeout,
		maxRetries: DefaultMaxRetries,
		userAgent:  defaultUserAgent(),
		backoff:    defaultBackoff,
	}
	for _, opt := range opts {
		if err := opt(c); err != nil {
			return nil, err
		}
	}
	c.Conversations = &ConversationsService{client: c}
	c.Contacts = &ContactsService{client: c}
	c.Messages = &MessagesService{client: c}
	c.Templates = &TemplatesService{client: c}
	c.APIKeys = &APIKeysService{client: c}
	return c, nil
}

// RequestOption customises a single request.
type RequestOption func(*requestConfig)

type requestConfig struct {
	idempotencyKey string
	maxRetries     *int
	// repeatable marks a request the server deduplicates, so a network error,
	// a 5xx or a 409 send_in_progress may be retried. Only SendMessage sets
	// it, for a send that carries a client_message_id.
	repeatable bool
}

func newRequestConfig(opts []RequestOption) *requestConfig {
	cfg := &requestConfig{}
	for _, opt := range opts {
		opt(cfg)
	}
	return cfg
}

// WithIdempotencyKey makes Conversations.SendMessage safe to retry. key must
// be a UUID, as NewIdempotencyKey returns: the send carries it as the body's
// client_message_id, the key the server deduplicates sends on, unless the
// request already sets ClientMessageID. A key that is not a UUID is not sent,
// and that send is not retried.
//
// The server reads no Idempotency-Key header and deduplicates no other
// request, so every other call ignores this option, and a non-GET request is
// never retried after a network error or a 5xx: the server may have done it.
// Before v0.3.0 the key went out as an Idempotency-Key header and made any
// request retryable, which could send a message twice.
func WithIdempotencyKey(key string) RequestOption {
	return func(cfg *requestConfig) { cfg.idempotencyKey = key }
}

// repeatableSend marks the request as one the server deduplicates (see
// requestConfig.repeatable). It is unexported: only SendMessage knows when a
// repeat is safe.
func repeatableSend() RequestOption {
	return func(cfg *requestConfig) { cfg.repeatable = true }
}

// WithRequestRetries overrides the client's retry count for one request. Zero
// disables retries for that request.
//
// A negative n is clamped to zero rather than rejected, as WithMaxRetries
// rejects it: a RequestOption has no way to report an error, and silently
// treating a negative count as "no retries" is the reading a caller expects.
func WithRequestRetries(n int) RequestOption {
	return func(cfg *requestConfig) {
		if n < 0 {
			n = 0
		}
		cfg.maxRetries = &n
	}
}

// BaseURL returns the API gateway address requests are sent to, without a
// trailing slash. Use it to build the absolute URL that Do requires.
func (c *Client) BaseURL() string { return c.baseURL }

// Request performs an arbitrary HTTP request against the API and decodes a
// JSON response into out. It is the general escape hatch for the endpoints the
// typed services do not cover, including the API's many PATCH routes; Get,
// Post, and Delete are thin wrappers over it.
//
// path is appended to the client's base URL and must begin with a slash. Pass
// a nil query, a nil body, or a nil out to omit any of them. Retries follow the
// same rules as the named verbs (see retry.go): every method on a 429 with a
// Retry-After, and only GET after a network error or a 5xx.
func (c *Client) Request(ctx context.Context, method, path string, query url.Values, body, out any, opts ...RequestOption) error {
	return c.do(ctx, method, path, query, body, out, newRequestConfig(opts))
}

// Get performs a GET request and decodes a JSON response into out. Pass a nil
// out to discard the body.
func (c *Client) Get(ctx context.Context, path string, query url.Values, out any, opts ...RequestOption) error {
	return c.Request(ctx, http.MethodGet, path, query, nil, out, opts...)
}

// Post performs a POST request with a JSON body and decodes the response into
// out. It is not retried after a network error or a 5xx; to send a message
// that is, use Conversations.SendMessage with WithIdempotencyKey.
func (c *Client) Post(ctx context.Context, path string, body, out any, opts ...RequestOption) error {
	return c.Request(ctx, http.MethodPost, path, nil, body, out, opts...)
}

// Delete performs a DELETE request and decodes any response into out.
func (c *Client) Delete(ctx context.Context, path string, out any, opts ...RequestOption) error {
	return c.Request(ctx, http.MethodDelete, path, nil, nil, out, opts...)
}

// Do sends a caller-built request with authentication attached and returns the
// raw response, for streaming or non-JSON endpoints. The caller must close the
// response body. Do never retries: the request body may not be replayable.
func (c *Client) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	req = req.WithContext(ctx)
	req.Header.Set("X-API-Key", c.apiKey)
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, &NetworkError{
			Op:       req.Method + " " + req.URL.Path,
			TimedOut: errors.Is(err, context.DeadlineExceeded) || isTimeoutError(err),
			Err:      err,
		}
	}
	return resp, nil
}

// do runs a request, retrying on transient failures per the rules in
// retry.go, and decodes a JSON response into out.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any, cfg *requestConfig) error {
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("chatqus: marshal request body: %w", err)
		}
		payload = encoded
	}

	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	maxRetries := c.maxRetries
	if cfg.maxRetries != nil {
		maxRetries = *cfg.maxRetries
	}

	for attempt := 0; ; attempt++ {
		status, header, respBody, err := c.attempt(ctx, method, endpoint, payload, cfg)

		if err != nil {
			if attempt < maxRetries &&
				retryableMethod(method, cfg) &&
				isRetryableTransportError(ctx, err) {
				if sleepErr := sleepCtx(ctx, c.backoff(attempt)); sleepErr == nil {
					continue
				}
			}
			return err
		}

		if attempt < maxRetries && retryableStatus(status, method, cfg, header, respBody) && ctx.Err() == nil {
			delay, ok := retryAfter(header)
			if !ok {
				delay = c.backoff(attempt)
			}
			if sleepErr := sleepCtx(ctx, delay); sleepErr == nil {
				continue
			}
		}

		return decodeResponse(status, respBody, out)
	}
}

// attempt performs one HTTP round trip, fully reading and closing the response
// body so the connection is reusable and nothing leaks across retries.
func (c *Client) attempt(ctx context.Context, method, endpoint string, payload []byte, cfg *requestConfig) (int, http.Header, []byte, error) {
	attemptCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	var bodyReader io.Reader
	if payload != nil {
		bodyReader = bytes.NewReader(payload)
	}

	req, err := http.NewRequestWithContext(attemptCtx, method, endpoint, bodyReader)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("chatqus: build request: %w", err)
	}
	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, nil, &NetworkError{
			Op:       method + " " + endpoint,
			TimedOut: attemptTimedOut(ctx, attemptCtx, err),
			Err:      err,
		}
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, nil, &NetworkError{
			Op:       method + " " + endpoint,
			TimedOut: attemptTimedOut(ctx, attemptCtx, err),
			Err:      err,
		}
	}
	return resp.StatusCode, resp.Header, respBody, nil
}

// attemptTimedOut classifies a failed attempt as a deadline expiry or not.
//
// A parent-context cancellation is the caller's doing, never a timeout. An
// expiry of the per-attempt deadline is one — and so is an http.Client.Timeout
// firing, which net/http enforces outside our contexts entirely.
func attemptTimedOut(parent, attempt context.Context, err error) bool {
	if parent.Err() != nil {
		return false
	}
	return attempt.Err() != nil || isTimeoutError(err)
}

// decodeResponse turns a status and body into either an error or a decoded value.
func decodeResponse(status int, body []byte, out any) error {
	if status < 200 || status >= 300 {
		return parseAPIError(status, body)
	}
	if out == nil || len(body) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("chatqus: decode response: %w", err)
	}
	return nil
}
