# RateGate — Distributed Rate Limiter & API Gateway in Go

A reverse-proxy API gateway that enforces per-client rate limits, built to compare
rate-limiting algorithms and distributed enforcement strategies — with measured
numbers, not blog-post folklore.

```
Clients ─▶ RateGate (Go, httputil.ReverseProxy)
              │  per-route config: algorithm, rate/burst,
              │  key extractor (IP / API key), fail-open|closed
              ▼
         Upstream services

Response headers: X-RateLimit-Limit / -Remaining / -Reset
Denied:           429 + Retry-After
```

## Roadmap

- [x] **Week 1 — single-node gateway**: reverse proxy, per-route YAML config,
  token bucket in two implementations (global mutex vs sharded), benchmarked
- [ ] **Week 2 — the algorithm comparison**: fixed window (and its boundary-burst
  flaw, demonstrated by a test), sliding window log (exact, memory-hungry),
  sliding window counter (approximate, cheap) — one table: accuracy × memory ×
  ns/decision
- [ ] **Week 3 — distributed correctness**: Redis + Lua atomic path vs local
  buckets with async sync (quantified overshoot), kill Redis mid-test and verify
  fail-open/fail-closed per route
- [ ] **Week 4 — polish**: pprof pass, load generator, Grafana dashboard

## Quickstart

```sh
go run ./cmd/echoserver                            # toy upstream on :9000
go run ./cmd/rategate -config config.example.yaml  # gateway on :8080

curl -i localhost:8080/login   # burst of 5, then 429 + Retry-After
```

## Configuration

Per-route rules in YAML (see [config.example.yaml](config.example.yaml)):

```yaml
routes:
  - name: login
    path_prefix: /login          # ServeMux pattern; trailing / matches the subtree
    upstream: http://localhost:9000
    key: ip                      # or header:X-API-Key (falls back to IP)
    algorithm: token_bucket
    implementation: sharded      # or mutex (the benchmark baseline)
    rate_per_sec: 1
    burst: 5
    fail_mode: closed            # what to do if the limiter itself breaks
```

**fail_mode** is per route because the right answer differs: a search endpoint
should *fail open* (availability beats strict limiting), a login endpoint should
*fail closed* (an unmetered login endpoint is a credential-stuffing target).

## Benchmark: global mutex vs sharded buckets

Two implementations of the same token bucket behind one interface. `mutex` guards
all client buckets with a single lock; `sharded64` spreads them over 64
independently locked shards keyed by FNV-1a of the client key.

`go test ./internal/limiter -bench BenchmarkTokenBucket -benchmem -cpu 1,8`
(i7-13650HX, Go 1.26, Windows):

| workload | mutex | sharded64 |
|---|---|---|
| 1 CPU, 1 hot key | **53.6 ns/op** | 71.0 ns/op |
| 1 CPU, 10k keys | **82.0 ns/op** | 105.7 ns/op |
| 8 CPUs, 1 hot key | 114.7 ns/op | 123.1 ns/op |
| 8 CPUs, 10k keys | 173.5 ns/op | **49.2 ns/op** |

0 B/op, 0 allocs/op on the hot path in every case.

The table tells the whole story:

- **Uncontended, the global mutex wins.** Sharding pays a hash + extra indirection
  for contention that isn't there.
- **One hot key can't be helped by sharding** — every request lands on the same
  shard, so both degrade the same way.
- **Contended with many keys is the production shape**, and there sharding is
  ~3.5× faster than the mutex — and faster than its own single-threaded number,
  because the work actually parallelizes instead of convoying behind one lock.

## Design notes

- **`Limiter` is one method**: `Allow(ctx, key) (Decision, error)`. The error
  path exists for the distributed backends (week 3); the middleware maps it to
  fail-open or fail-closed per route.
- **Exactness under concurrency is tested**: 8 goroutines × 50 requests against
  a burst of 100 with a frozen clock must allow *exactly* 100. CI runs the whole
  suite under `go test -race`.
- **Idle eviction**: buckets untouched for `idle_ttl` are removed by a
  background janitor, so a long-running gateway doesn't retain every client
  it has ever seen.
- **Key extractors are prefixed** (`ip:…`, `key:…`) so an API key that happens
  to look like an IP can never collide with a real IP bucket. `X-Forwarded-For`
  is only honored when `trust_proxy_header` is explicitly enabled — it is
  client-controlled otherwise.

## Development

```sh
go test ./...                        # unit + end-to-end tests
go test -race ./...                  # what CI runs (needs cgo)
go test ./internal/limiter -bench .  # the comparison table
```
