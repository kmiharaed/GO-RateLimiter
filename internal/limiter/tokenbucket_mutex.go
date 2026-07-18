package limiter

import (
	"context"
	"sync"
	"time"
)

// MutexTokenBucket is a token-bucket limiter that guards all client
// buckets with a single mutex. It is the deliberately naive baseline:
// correct, simple, and a contention bottleneck under parallel load.
// Benchmark it against ShardedTokenBucket.
type MutexTokenBucket struct {
	rate     float64 // tokens added per second
	capacity float64 // burst size
	now      func() time.Time

	mu      sync.Mutex
	buckets map[string]*bucket

	janitor *janitor
}

// NewMutexTokenBucket creates a limiter that refills ratePerSec tokens
// per second up to burst. If idleTTL > 0, buckets untouched for that
// long are evicted by a background janitor; call Close to stop it.
func NewMutexTokenBucket(ratePerSec float64, burst int, idleTTL time.Duration) *MutexTokenBucket {
	l := &MutexTokenBucket{
		rate:     ratePerSec,
		capacity: float64(burst),
		now:      time.Now,
		buckets:  make(map[string]*bucket),
	}
	l.janitor = startJanitor(idleTTL, l.evict)
	return l
}

// Allow implements Limiter. It never returns an error.
func (l *MutexTokenBucket) Allow(_ context.Context, key string) (Decision, error) {
	now := l.now()

	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.capacity, last: now}
		l.buckets[key] = b
	}
	return b.take(now, l.rate, l.capacity), nil
}

// Len reports the number of tracked client buckets.
func (l *MutexTokenBucket) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}

// Close stops the eviction janitor, if any.
func (l *MutexTokenBucket) Close() { l.janitor.stop() }

func (l *MutexTokenBucket) evict(olderThan time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, b := range l.buckets {
		if b.last.Before(olderThan) {
			delete(l.buckets, key)
		}
	}
}
