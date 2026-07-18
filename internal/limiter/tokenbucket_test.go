package limiter

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// testClock is a manually advanced clock so refill behavior is
// deterministic in tests.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func newTestClock() *testClock {
	return &testClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// closableLimiter is what both token-bucket implementations look like
// from the tests' point of view.
type closableLimiter interface {
	Limiter
	Len() int
	Close()
}

// eachImpl runs a subtest against both implementations so they are held
// to identical behavior.
func eachImpl(t *testing.T, rate float64, burst int, fn func(t *testing.T, l closableLimiter, clock *testClock)) {
	t.Helper()
	t.Run("mutex", func(t *testing.T) {
		clock := newTestClock()
		l := NewMutexTokenBucket(rate, burst, 0)
		l.now = clock.Now
		defer l.Close()
		fn(t, l, clock)
	})
	t.Run("sharded", func(t *testing.T) {
		clock := newTestClock()
		l := NewShardedTokenBucket(rate, burst, 8, 0)
		l.now = clock.Now
		defer l.Close()
		fn(t, l, clock)
	})
}

func mustAllow(t *testing.T, l Limiter, key string) Decision {
	t.Helper()
	d, err := l.Allow(context.Background(), key)
	if err != nil {
		t.Fatalf("Allow(%q) returned error: %v", key, err)
	}
	return d
}

func TestBurstThenDeny(t *testing.T) {
	eachImpl(t, 1, 5, func(t *testing.T, l closableLimiter, clock *testClock) {
		for i := 0; i < 5; i++ {
			d := mustAllow(t, l, "client")
			if !d.Allowed {
				t.Fatalf("request %d: denied, want allowed", i+1)
			}
			if want := int64(4 - i); d.Remaining != want {
				t.Errorf("request %d: Remaining = %d, want %d", i+1, d.Remaining, want)
			}
		}

		d := mustAllow(t, l, "client")
		if d.Allowed {
			t.Fatal("request 6: allowed, want denied")
		}
		if d.Remaining != 0 {
			t.Errorf("denied request: Remaining = %d, want 0", d.Remaining)
		}
		// Bucket is empty and refills at 1 token/s, so the client
		// should be told to wait one second.
		if d.RetryAfter != time.Second {
			t.Errorf("RetryAfter = %v, want %v", d.RetryAfter, time.Second)
		}
		if want := clock.Now().Add(5 * time.Second); !d.ResetAt.Equal(want) {
			t.Errorf("ResetAt = %v, want %v", d.ResetAt, want)
		}
	})
}

func TestRefill(t *testing.T) {
	eachImpl(t, 2, 4, func(t *testing.T, l closableLimiter, clock *testClock) {
		for i := 0; i < 4; i++ {
			mustAllow(t, l, "client")
		}
		if d := mustAllow(t, l, "client"); d.Allowed {
			t.Fatal("empty bucket allowed a request")
		}

		// 2 tokens/s for 1.5s = 3 tokens back.
		clock.Advance(1500 * time.Millisecond)
		for i := 0; i < 3; i++ {
			if d := mustAllow(t, l, "client"); !d.Allowed {
				t.Fatalf("request %d after refill: denied, want allowed", i+1)
			}
		}
		if d := mustAllow(t, l, "client"); d.Allowed {
			t.Fatal("4th request after 3-token refill: allowed, want denied")
		}
	})
}

func TestRefillCapsAtBurst(t *testing.T) {
	eachImpl(t, 100, 10, func(t *testing.T, l closableLimiter, clock *testClock) {
		mustAllow(t, l, "client")
		clock.Advance(time.Hour)

		allowed := 0
		for i := 0; i < 20; i++ {
			if d := mustAllow(t, l, "client"); d.Allowed {
				allowed++
			}
		}
		if allowed != 10 {
			t.Fatalf("allowed %d requests after long idle, want burst of 10", allowed)
		}
	})
}

func TestKeysAreIndependent(t *testing.T) {
	eachImpl(t, 1, 2, func(t *testing.T, l closableLimiter, clock *testClock) {
		mustAllow(t, l, "a")
		mustAllow(t, l, "a")
		if d := mustAllow(t, l, "a"); d.Allowed {
			t.Fatal("client a should be exhausted")
		}
		if d := mustAllow(t, l, "b"); !d.Allowed {
			t.Fatal("client b should be unaffected by client a")
		}
	})
}

// TestConcurrentExactness hammers one key from many goroutines with the
// clock frozen: exactly burst requests must get through, no matter the
// interleaving. Run with -race, this is the test that catches lost
// updates.
func TestConcurrentExactness(t *testing.T) {
	eachImpl(t, 1, 100, func(t *testing.T, l closableLimiter, clock *testClock) {
		const goroutines = 8
		const perGoroutine = 50 // 400 attempts against a burst of 100

		var wg sync.WaitGroup
		var mu sync.Mutex
		var allowed int64
		var firstErr error

		for g := 0; g < goroutines; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				local := int64(0)
				for i := 0; i < perGoroutine; i++ {
					d, err := l.Allow(context.Background(), "hot-key")
					if err != nil {
						mu.Lock()
						if firstErr == nil {
							firstErr = err
						}
						mu.Unlock()
						return
					}
					if d.Allowed {
						local++
					}
				}
				mu.Lock()
				allowed += local
				mu.Unlock()
			}()
		}
		wg.Wait()

		if firstErr != nil {
			t.Fatalf("Allow returned error: %v", firstErr)
		}

		if allowed != 100 {
			t.Fatalf("allowed %d concurrent requests, want exactly 100", allowed)
		}
	})
}

func TestEviction(t *testing.T) {
	eachImpl(t, 1, 1, func(t *testing.T, l closableLimiter, clock *testClock) {
		for i := 0; i < 10; i++ {
			mustAllow(t, l, fmt.Sprintf("client-%d", i))
		}
		clock.Advance(10 * time.Minute)
		mustAllow(t, l, "survivor")

		if got := l.Len(); got != 11 {
			t.Fatalf("Len() = %d before eviction, want 11", got)
		}

		olderThan := clock.Now().Add(-time.Minute)
		switch v := l.(type) {
		case *MutexTokenBucket:
			v.evict(olderThan)
		case *ShardedTokenBucket:
			v.evict(olderThan)
		}

		if got := l.Len(); got != 1 {
			t.Fatalf("Len() = %d after eviction, want 1 (only the survivor)", got)
		}
	})
}

func TestShardedMatchesMutex(t *testing.T) {
	clockA, clockB := newTestClock(), newTestClock()
	a := NewMutexTokenBucket(3, 7, 0)
	a.now = clockA.Now
	defer a.Close()
	b := NewShardedTokenBucket(3, 7, 16, 0)
	b.now = clockB.Now
	defer b.Close()

	keys := []string{"k1", "k2", "k3"}
	for step := 0; step < 200; step++ {
		key := keys[step%len(keys)]
		da := mustAllow(t, a, key)
		db := mustAllow(t, b, key)
		if da != db {
			t.Fatalf("step %d key %s: mutex %+v != sharded %+v", step, key, da, db)
		}
		if step%7 == 0 {
			clockA.Advance(333 * time.Millisecond)
			clockB.Advance(333 * time.Millisecond)
		}
	}
}
