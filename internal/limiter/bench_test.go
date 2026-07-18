package limiter

import (
	"context"
	"fmt"
	"testing"
)

// Benchmarks compare the global-mutex and sharded implementations under
// two workloads: every goroutine hammering one hot key (sharding cannot
// help — same shard, same lock) and goroutines spread over many keys
// (sharding should win by roughly the parallelism factor).
//
//	go test ./internal/limiter -bench . -benchmem -cpu 1,4,8

func benchKeys(n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf("api-key-%08d", i)
	}
	return keys
}

func runLimiterBench(b *testing.B, l Limiter, keys []string) {
	b.Helper()
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			// Rate and burst are huge so the benchmark measures
			// decision cost, not the deny path.
			if _, err := l.Allow(ctx, keys[i%len(keys)]); err != nil {
				b.Fatal(err)
			}
			i++
		}
	})
}

func BenchmarkTokenBucket(b *testing.B) {
	for _, impl := range []struct {
		name string
		make func() Limiter
	}{
		{"mutex", func() Limiter { return NewMutexTokenBucket(1e9, 1e9, 0) }},
		{"sharded64", func() Limiter { return NewShardedTokenBucket(1e9, 1e9, 64, 0) }},
	} {
		for _, kc := range []int{1, 10000} {
			b.Run(fmt.Sprintf("%s/keys=%d", impl.name, kc), func(b *testing.B) {
				runLimiterBench(b, impl.make(), benchKeys(kc))
			})
		}
	}
}
