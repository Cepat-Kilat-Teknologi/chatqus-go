// Package omnistream is the official Go client for the OmniStream
// omnichannel CRM REST API.
package omnistream

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
)

// maxErrorMessageLen caps how much of a non-JSON error body is promoted into
// APIError.Message. Gateways and proxies return HTML pages on failure; the
// full body stays available in APIError.Body.
const maxErrorMessageLen = 512

// APIError is returned when the API responds with a non-2xx status.
type APIError struct {
	// StatusCode is the HTTP status code of the response.
	StatusCode int
	// Code is the application error code from the {"error":{"code":N}} body
	// shape. Zero when the response did not carry one.
	Code int
	// Message is a human-readable description of the failure.
	Message string
	// Body is the raw response body, preserved because not every endpoint
	// honours the documented error shape.
	Body []byte
}

// Error implements the error interface.
func (e *APIError) Error() string {
	return fmt.Sprintf("omnistream: %s (status %d, code %d)", e.Message, e.StatusCode, e.Code)
}

// NetworkError is returned when a request never produced an HTTP response —
// a dial failure, a timeout, or a cancelled context.
type NetworkError struct {
	// Op describes the request that failed, e.g. "GET /api/contacts".
	Op string
	// TimedOut reports whether the failure was a deadline expiry rather than
	// a transport error.
	TimedOut bool
	// Err is the underlying cause.
	Err error
}

// Error implements the error interface.
func (e *NetworkError) Error() string {
	if e.TimedOut {
		return fmt.Sprintf("omnistream: %s: timed out: %v", e.Op, e.Err)
	}
	return fmt.Sprintf("omnistream: %s: %v", e.Op, e.Err)
}

// Unwrap exposes the underlying cause to errors.Is and errors.As.
func (e *NetworkError) Unwrap() error { return e.Err }

// errorEnvelope matches the documented error body: {"error":{"message","code"}}.
type errorEnvelope struct {
	Error struct {
		Message string `json:"message"`
		Code    int    `json:"code"`
	} `json:"error"`
	Message string `json:"message"`
}

// parseAPIError builds an APIError from a response status and body, tolerating
// the three shapes seen in practice: the documented envelope, a flat
// {"message":...} object, and a plain-text body.
func parseAPIError(status int, body []byte) *APIError {
	apiErr := &APIError{StatusCode: status, Body: body}

	var env errorEnvelope
	if err := json.Unmarshal(body, &env); err == nil {
		switch {
		case env.Error.Message != "":
			apiErr.Message = env.Error.Message
			apiErr.Code = env.Error.Code
			return apiErr
		case env.Message != "":
			apiErr.Message = env.Message
			return apiErr
		}
	}

	if text := strings.TrimSpace(string(body)); text != "" {
		if len(text) > maxErrorMessageLen {
			text = text[:maxErrorMessageLen]
		}
		apiErr.Message = text
		return apiErr
	}

	apiErr.Message = fmt.Sprintf("HTTP %d", status)
	return apiErr
}

// isTimeoutError reports whether err is a deadline expiry rather than some
// other transport failure.
//
// The per-attempt context is not the only clock: http.Client.Timeout is
// enforced by net/http itself, and a caller who supplies their own client via
// WithHTTPClient keeps that timeout. Reading only the context would report
// those expiries as ordinary transport errors, and NetworkError.TimedOut —
// which the README tells callers to branch on — would be false for a timeout.
func isTimeoutError(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return os.IsTimeout(err)
}

// hasStatus reports whether err is an *APIError whose status satisfies match.
func hasStatus(err error, match func(int) bool) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return match(apiErr.StatusCode)
}

// IsAuthError reports whether err is a 401 Unauthorized response.
func IsAuthError(err error) bool {
	return hasStatus(err, func(s int) bool { return s == 401 })
}

// IsForbidden reports whether err is a 403 Forbidden response.
func IsForbidden(err error) bool {
	return hasStatus(err, func(s int) bool { return s == 403 })
}

// IsNotFound reports whether err is a 404 Not Found response.
func IsNotFound(err error) bool {
	return hasStatus(err, func(s int) bool { return s == 404 })
}

// IsValidationError reports whether err is a 422 Unprocessable Entity response.
func IsValidationError(err error) bool {
	return hasStatus(err, func(s int) bool { return s == 422 })
}

// IsRateLimited reports whether err is a 429 Too Many Requests response.
func IsRateLimited(err error) bool {
	return hasStatus(err, func(s int) bool { return s == 429 })
}

// IsServerError reports whether err is a 5xx response.
func IsServerError(err error) bool {
	return hasStatus(err, func(s int) bool { return s >= 500 && s < 600 })
}
