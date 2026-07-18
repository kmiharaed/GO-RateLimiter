// Package limiter provides rate-limiting algorithms behind a single
// interface so the gateway can swap them per route.
package limiter

import (
	"context"
	"time"
)

// Decision is the outcome of a rate-limit check for a single request.
type Decision struct {
	// Allowed reports whether the request may proceed.
	Allowed bool
	// Limit is the maximum burst size the client is granted
	// (bucket capacity for token bucket).
	Limit int64
	// Remaining is how many requests the client may still make right now.
	Remaining int64
	// RetryAfter is how long the client should wait before retrying.
	// Only meaningful when Allowed is false.
	RetryAfter time.Duration
	// ResetAt is when the client's allowance is fully restored.
	ResetAt time.Time
}

// Limiter decides whether a request identified by key may proceed.
// Implementations must be safe for concurrent use. An error means the
// limiter could not decide (e.g. shared state unreachable); callers
// choose fail-open or fail-closed behavior.
type Limiter interface {
	Allow(ctx context.Context, key string) (Decision, error)
}
