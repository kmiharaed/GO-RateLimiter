package limiter

import "time"

// janitor periodically evicts idle buckets so long-running gateways do
// not grow memory with every client ever seen.
type janitor struct {
	done chan struct{}
}

// startJanitor runs evict(now - ttl) every ttl/2. It returns nil when
// ttl <= 0; stop is safe to call on a nil janitor.
func startJanitor(ttl time.Duration, evict func(olderThan time.Time)) *janitor {
	if ttl <= 0 {
		return nil
	}
	j := &janitor{done: make(chan struct{})}
	go func() {
		ticker := time.NewTicker(ttl / 2)
		defer ticker.Stop()
		for {
			select {
			case now := <-ticker.C:
				evict(now.Add(-ttl))
			case <-j.done:
				return
			}
		}
	}()
	return j
}

func (j *janitor) stop() {
	if j != nil {
		close(j.done)
	}
}
