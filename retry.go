package chatqus

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

const (
	retryBaseDelay = 200 * time.Millisecond
	retryMaxDelay  = 5 * time.Second
	// maxRetryAfter is the longest Retry-After a request waits out. A longer
	// one (a quota, an outage) is returned to the caller at once instead of
	// holding the call for that long.
	maxRetryAfter = 60 * time.Second
)

// defaultBackoff returns an exponentially growing delay with full jitter,
// capped at retryMaxDelay. attempt is zero-based.
func defaultBackoff(attempt int) time.Duration {
	ceiling := retryBaseDelay << uint(min(attempt, 16))
	if ceiling > retryMaxDelay {
		ceiling = retryMaxDelay
	}
	return time.Duration(rand.Int64N(int64(ceiling) + 1))
}

// retryableMethod reports whether a request may be repeated after a network
// error, a 5xx or a 409 send_in_progress: a GET, or a send the server
// deduplicates by its client_message_id. Nothing else can be told apart from
// a request the server already carried out.
func retryableMethod(method string, cfg *requestConfig) bool {
	return method == http.MethodGet || cfg.repeatable
}

// retryableStatus reports whether an error response warrants another attempt.
//
// A Retry-After longer than maxRetryAfter is never waited out. A 429 is
// retried, for every method, only with a Retry-After: the rate limiter sends
// one, while a quota or a lockout answers without one and an early retry
// cannot pass it. A 5xx or a 409 send_in_progress is retried only for a
// request retryableMethod allows.
func retryableStatus(status int, method string, cfg *requestConfig, header http.Header, body []byte) bool {
	wait, hasWait := retryAfter(header)
	if hasWait && wait > maxRetryAfter {
		return false
	}
	if status == http.StatusTooManyRequests {
		return hasWait
	}
	if !retryableMethod(method, cfg) {
		return false
	}
	return (status >= 500 && status < 600) || isSendInProgress(status, body)
}

// isSendInProgress reports the server's 409 with error.reason
// "send_in_progress": a send with the same client_message_id is still being
// stored, and asking again after Retry-After gets its result.
func isSendInProgress(status int, body []byte) bool {
	if status != http.StatusConflict {
		return false
	}
	var envelope struct {
		Error struct {
			Reason string `json:"reason"`
		} `json:"error"`
	}
	return json.Unmarshal(body, &envelope) == nil && envelope.Error.Reason == "send_in_progress"
}

// retryAfter parses a Retry-After header expressed in seconds.
//
// A value past maxRetryAfter is reported as maxRetryAfter plus a second, not
// converted: seconds this large overflow time.Duration into a negative wait,
// which would read as "retry at once".
func retryAfter(h http.Header) (time.Duration, bool) {
	raw := h.Get("Retry-After")
	if raw == "" {
		return 0, false
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < 0 {
		return 0, false
	}
	if seconds > int(maxRetryAfter/time.Second) {
		return maxRetryAfter + time.Second, true
	}
	return time.Duration(seconds) * time.Second, true
}

// sleepCtx waits for d, returning early with the context's error if it is done.
func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// isRetryableTransportError reports whether a transport failure may be retried.
// A caller-cancelled context never is.
func isRetryableTransportError(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	var netErr *NetworkError
	return errors.As(err, &netErr)
}
