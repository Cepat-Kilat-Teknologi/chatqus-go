package omnistream

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestParseAPIErrorSpecShape(t *testing.T) {
	err := parseAPIError(422, []byte(`{"error":{"message":"name is required","code":1042}}`))
	if err.StatusCode != 422 {
		t.Errorf("StatusCode = %d, want 422", err.StatusCode)
	}
	if err.Code != 1042 {
		t.Errorf("Code = %d, want 1042", err.Code)
	}
	if err.Message != "name is required" {
		t.Errorf("Message = %q, want %q", err.Message, "name is required")
	}
}

func TestParseAPIErrorFlatMessage(t *testing.T) {
	err := parseAPIError(404, []byte(`{"message":"conversation not found"}`))
	if err.Message != "conversation not found" {
		t.Errorf("Message = %q, want %q", err.Message, "conversation not found")
	}
	if err.Code != 0 {
		t.Errorf("Code = %d, want 0", err.Code)
	}
}

func TestParseAPIErrorPlainTextBody(t *testing.T) {
	err := parseAPIError(502, []byte("  Bad Gateway  "))
	if err.Message != "Bad Gateway" {
		t.Errorf("Message = %q, want %q", err.Message, "Bad Gateway")
	}
}

func TestParseAPIErrorEmptyBody(t *testing.T) {
	err := parseAPIError(500, nil)
	if err.Message != "HTTP 500" {
		t.Errorf("Message = %q, want %q", err.Message, "HTTP 500")
	}
}

// A gateway HTML page must not become a multi-kilobyte error message.
func TestParseAPIErrorTruncatesLongBody(t *testing.T) {
	err := parseAPIError(500, []byte(strings.Repeat("x", 2000)))
	if len(err.Message) > maxErrorMessageLen {
		t.Errorf("len(Message) = %d, want <= %d", len(err.Message), maxErrorMessageLen)
	}
	if len(err.Body) != 2000 {
		t.Errorf("len(Body) = %d, want 2000 — the raw body must be preserved in full", len(err.Body))
	}
}

func TestPredicates(t *testing.T) {
	cases := []struct {
		status int
		pred   func(error) bool
		name   string
	}{
		{401, IsAuthError, "IsAuthError"},
		{403, IsForbidden, "IsForbidden"},
		{404, IsNotFound, "IsNotFound"},
		{422, IsValidationError, "IsValidationError"},
		{429, IsRateLimited, "IsRateLimited"},
		{503, IsServerError, "IsServerError"},
	}
	for _, tc := range cases {
		var err error = &APIError{StatusCode: tc.status}
		if !tc.pred(err) {
			t.Errorf("%s(status %d) = false, want true", tc.name, tc.status)
		}
		if tc.pred(errors.New("unrelated")) {
			t.Errorf("%s(non-API error) = true, want false", tc.name)
		}
	}
}

func TestNetworkErrorUnwraps(t *testing.T) {
	err := &NetworkError{Op: "GET /api/contacts", TimedOut: true, Err: context.DeadlineExceeded}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Error("errors.Is(err, context.DeadlineExceeded) = false, want true")
	}
}

// The Error() string methods aren't exercised by the tests above; cover them
// directly to keep the CI coverage gate meaningful from the first commit.
func TestAPIErrorString(t *testing.T) {
	err := &APIError{StatusCode: 422, Code: 1042, Message: "name is required"}
	want := "omnistream: name is required (status 422, code 1042)"
	if got := err.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestNetworkErrorString(t *testing.T) {
	cases := []struct {
		name    string
		err     *NetworkError
		wantSub string
	}{
		{
			name:    "timed out",
			err:     &NetworkError{Op: "GET /api/contacts", TimedOut: true, Err: context.DeadlineExceeded},
			wantSub: "timed out",
		},
		{
			name:    "not timed out",
			err:     &NetworkError{Op: "GET /api/contacts", TimedOut: false, Err: errors.New("connection refused")},
			wantSub: "connection refused",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.err.Error(); !strings.Contains(got, tc.wantSub) {
				t.Errorf("Error() = %q, want substring %q", got, tc.wantSub)
			}
		})
	}
}
