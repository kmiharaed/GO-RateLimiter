// Package middleware wires limiter decisions into HTTP semantics:
// X-RateLimit-* headers, 429 + Retry-After, and fail-open/fail-closed
// degradation when the limiter itself is broken.
package middleware

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"

	"github.com/kmiharaed/GO-RateLimiter/internal/keyextract"
	"github.com/kmiharaed/GO-RateLimiter/internal/limiter"
)

// RateLimit wraps next with a rate-limit check. failClosed decides what
// happens when the limiter returns an error (shared state unreachable):
// reject with 503 (protect the upstream) or forward unmetered (protect
// availability).
func RateLimit(l limiter.Limiter, extract keyextract.Extractor, failClosed bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := extract(r)

		d, err := l.Allow(r.Context(), key)
		if err != nil {
			if failClosed {
				slog.Warn("limiter unavailable, failing closed", "path", r.URL.Path, "error", err)
				w.Header().Set("Retry-After", "1")
				http.Error(w, "rate limiter unavailable", http.StatusServiceUnavailable)
				return
			}
			slog.Warn("limiter unavailable, failing open", "path", r.URL.Path, "error", err)
			w.Header().Set("X-RateLimit-Degraded", "true")
			next.ServeHTTP(w, r)
			return
		}

		h := w.Header()
		h.Set("X-RateLimit-Limit", strconv.FormatInt(d.Limit, 10))
		h.Set("X-RateLimit-Remaining", strconv.FormatInt(d.Remaining, 10))
		h.Set("X-RateLimit-Reset", strconv.FormatInt(d.ResetAt.Unix(), 10))

		if !d.Allowed {
			h.Set("Retry-After", strconv.Itoa(retryAfterSeconds(d)))
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// retryAfterSeconds rounds the wait up to whole seconds, minimum 1 —
// "Retry-After: 0" would invite an immediate, still-limited retry.
func retryAfterSeconds(d limiter.Decision) int {
	s := int(math.Ceil(d.RetryAfter.Seconds()))
	if s < 1 {
		s = 1
	}
	return s
}
