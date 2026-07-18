// Package gateway assembles config, limiters, key extractors, and
// reverse proxies into one http.Handler.
package gateway

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/kmiharaed/GO-RateLimiter/internal/config"
	"github.com/kmiharaed/GO-RateLimiter/internal/keyextract"
	"github.com/kmiharaed/GO-RateLimiter/internal/limiter"
	"github.com/kmiharaed/GO-RateLimiter/internal/middleware"
	"github.com/kmiharaed/GO-RateLimiter/internal/proxy"
)

// Gateway is the assembled rate-limiting reverse proxy.
type Gateway struct {
	mux      *http.ServeMux
	limiters []interface{ Close() }
}

// New builds a Gateway from cfg. Call Close when done to stop the
// limiters' background eviction.
func New(cfg *config.Config) (*Gateway, error) {
	g := &Gateway{mux: http.NewServeMux()}

	g.mux.HandleFunc("/__rategate/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	for i := range cfg.Routes {
		r := &cfg.Routes[i]

		target, err := url.Parse(r.Upstream)
		if err != nil {
			return nil, fmt.Errorf("route %q: parsing upstream: %w", r.Name, err)
		}

		l, err := buildLimiter(r, cfg)
		if err != nil {
			return nil, fmt.Errorf("route %q: %w", r.Name, err)
		}
		g.limiters = append(g.limiters, l)

		extract, err := keyextract.FromSpec(r.Key, cfg.TrustProxyHeader)
		if err != nil {
			return nil, fmt.Errorf("route %q: %w", r.Name, err)
		}

		handler := middleware.RateLimit(l, extract, r.FailMode == config.FailClosed, proxy.New(target))
		g.mux.Handle(r.PathPrefix, handler)

		slog.Info("route registered",
			"name", r.Name,
			"prefix", r.PathPrefix,
			"upstream", r.Upstream,
			"algorithm", r.Algorithm,
			"implementation", r.Implementation,
			"rate_per_sec", r.RatePerSec,
			"burst", r.Burst,
			"key", r.Key,
			"fail_mode", r.FailMode,
		)
	}

	return g, nil
}

type closableLimiter interface {
	limiter.Limiter
	Close()
}

func buildLimiter(r *config.Route, cfg *config.Config) (closableLimiter, error) {
	ttl := time.Duration(cfg.IdleTTL)
	switch r.Implementation {
	case config.ImplMutex:
		return limiter.NewMutexTokenBucket(r.RatePerSec, r.Burst, ttl), nil
	case config.ImplSharded:
		return limiter.NewShardedTokenBucket(r.RatePerSec, r.Burst, cfg.Shards, ttl), nil
	default:
		return nil, fmt.Errorf("unknown implementation %q", r.Implementation)
	}
}

// ServeHTTP implements http.Handler.
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mux.ServeHTTP(w, r)
}

// Close stops background work owned by the gateway's limiters.
func (g *Gateway) Close() {
	for _, l := range g.limiters {
		l.Close()
	}
}
