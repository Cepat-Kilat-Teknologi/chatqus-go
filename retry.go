package omnistream

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

const (
	retryBaseDelay = 200 * time.Millisecond
	retryMaxDelay  = 5 * time.Second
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

// retryableMethod reports whether a failed attempt of this method may be
// repeated. GET is always safe; anything else needs an idempotency key so the
// server can collapse the duplicate.
func retryableMethod(method string, cfg *requestConfig) bool {
	return method == http.MethodGet || cfg.idempotencyKey != ""
}

// retryableStatus reports whether a response status warrants another attempt.
// 429 always does; 5xx does only for methods that are safe to repeat.
func retryableStatus(status int, method string, cfg *requestConfig) bool {
	if status == http.StatusTooManyRequests {
		return true
	}
	return status >= 500 && status < 600 && retryableMethod(method, cfg)
}

// retryAfter parses a Retry-After header expressed in seconds.
func retryAfter(h http.Header) (time.Duration, bool) {
	raw := h.Get("Retry-After")
	if raw == "" {
		return 0, false
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < 0 {
		return 0, false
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
