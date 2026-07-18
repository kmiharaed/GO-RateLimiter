package limiter

import (
	"math"
	"time"
)

// bucket holds the mutable state of one client's token bucket.
// Callers must hold the lock of the owning map/shard.
type bucket struct {
	tokens float64
	// last is the time of the previous refill; it doubles as the
	// last-access timestamp for idle eviction.
	last time.Time
}

// take refills the bucket for the time elapsed since the last call and
// attempts to remove one token.
func (b *bucket) take(now time.Time, rate, capacity float64) Decision {
	if elapsed := now.Sub(b.last); elapsed > 0 {
		b.tokens = math.Min(capacity, b.tokens+elapsed.Seconds()*rate)
		b.last = now
	}

	d := Decision{Limit: int64(capacity)}
	if b.tokens >= 1 {
		b.tokens--
		d.Allowed = true
	} else {
		d.RetryAfter = durationFor(1-b.tokens, rate)
	}
	d.Remaining = int64(b.tokens)
	d.ResetAt = now.Add(durationFor(capacity-b.tokens, rate))
	return d
}

// durationFor is the time needed to accrue the given number of tokens.
func durationFor(tokens, rate float64) time.Duration {
	return time.Duration(tokens / rate * float64(time.Second))
}
