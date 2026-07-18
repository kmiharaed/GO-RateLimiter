package limiter

import (
	"context"
	"sync"
	"time"
)

// ShardedTokenBucket is a token-bucket limiter that spreads client
// buckets over N independently locked shards, so goroutines hitting
// different clients rarely contend on the same mutex.
type ShardedTokenBucket struct {
	rate     float64
	capacity float64
	now      func() time.Time

	shards []*tbShard
	mask   uint64

	janitor *janitor
}

type tbShard struct {
	mu      sync.Mutex
	buckets map[string]*bucket
}

// NewShardedTokenBucket creates a limiter with the given shard count,
// rounded up to a power of two (default 64 if shards <= 0). Rate,
// burst, and idleTTL behave as in NewMutexTokenBucket.
func NewShardedTokenBucket(ratePerSec float64, burst int, shards int, idleTTL time.Duration) *ShardedTokenBucket {
	if shards <= 0 {
		shards = 64
	}
	n := 1
	for n < shards {
		n <<= 1
	}

	l := &ShardedTokenBucket{
		rate:     ratePerSec,
		capacity: float64(burst),
		now:      time.Now,
		shards:   make([]*tbShard, n),
		mask:     uint64(n - 1),
	}
	for i := range l.shards {
		l.shards[i] = &tbShard{buckets: make(map[string]*bucket)}
	}
	l.janitor = startJanitor(idleTTL, l.evict)
	return l
}

// Allow implements Limiter. It never returns an error.
func (l *ShardedTokenBucket) Allow(_ context.Context, key string) (Decision, error) {
	now := l.now()
	s := l.shards[fnv1a(key)&l.mask]

	s.mu.Lock()
	defer s.mu.Unlock()

	b, ok := s.buckets[key]
	if !ok {
		b = &bucket{tokens: l.capacity, last: now}
		s.buckets[key] = b
	}
	return b.take(now, l.rate, l.capacity), nil
}

// Len reports the number of tracked client buckets across all shards.
func (l *ShardedTokenBucket) Len() int {
	total := 0
	for _, s := range l.shards {
		s.mu.Lock()
		total += len(s.buckets)
		s.mu.Unlock()
	}
	return total
}

// Close stops the eviction janitor, if any.
func (l *ShardedTokenBucket) Close() { l.janitor.stop() }

func (l *ShardedTokenBucket) evict(olderThan time.Time) {
	for _, s := range l.shards {
		s.mu.Lock()
		for key, b := range s.buckets {
			if b.last.Before(olderThan) {
				delete(s.buckets, key)
			}
		}
		s.mu.Unlock()
	}
}

// fnv1a is an inlined FNV-1a 64-bit hash; hash/fnv would allocate a
// hasher per call.
func fnv1a(key string) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	h := uint64(offset64)
	for i := 0; i < len(key); i++ {
		h ^= uint64(key[i])
		h *= prime64
	}
	return h
}
