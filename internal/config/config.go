// Package config loads and validates the gateway's YAML configuration.
package config

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Duration wraps time.Duration so YAML values like "3m" parse.
type Duration time.Duration

func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var s string
	if err := node.Decode(&s); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

// Config is the top-level gateway configuration.
type Config struct {
	// Listen is the address the gateway binds to, e.g. ":8080".
	Listen string `yaml:"listen"`
	// IdleTTL is how long an inactive client's limiter state is kept.
	IdleTTL Duration `yaml:"idle_ttl"`
	// Shards is the shard count for sharded limiters.
	Shards int `yaml:"shards"`
	// TrustProxyHeader enables using X-Forwarded-For for client IPs.
	// Only enable when RateGate sits behind a trusted proxy, otherwise
	// clients can spoof their identity and dodge limits.
	TrustProxyHeader bool `yaml:"trust_proxy_header"`
	// Routes maps path prefixes to upstreams with limit rules.
	Routes []Route `yaml:"routes"`
}

// Route is one proxied path prefix and its rate-limit rule.
type Route struct {
	Name       string `yaml:"name"`
	PathPrefix string `yaml:"path_prefix"`
	Upstream   string `yaml:"upstream"`
	// Key selects how clients are identified: "ip" or "header:<Name>"
	// (e.g. "header:X-API-Key"; falls back to IP when the header is
	// missing).
	Key string `yaml:"key"`
	// Algorithm selects the rate-limit algorithm. Week 1: token_bucket.
	Algorithm  string  `yaml:"algorithm"`
	RatePerSec float64 `yaml:"rate_per_sec"`
	Burst      int     `yaml:"burst"`
	// FailMode decides what happens when the limiter itself errors
	// (e.g. Redis down, in later weeks): "open" forwards the request,
	// "closed" rejects it.
	FailMode string `yaml:"fail_mode"`
	// Implementation selects the in-process limiter variant:
	// "sharded" (default) or "mutex" (the benchmark baseline).
	Implementation string `yaml:"implementation"`
}

const (
	AlgorithmTokenBucket = "token_bucket"

	FailOpen   = "open"
	FailClosed = "closed"

	ImplSharded = "sharded"
	ImplMutex   = "mutex"
)

// Load reads, defaults, and validates the config at path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Parse decodes raw YAML, applies defaults, and validates. Unknown
// fields are rejected so typos fail loudly at startup instead of
// silently disabling a limit.
func Parse(data []byte) (*Config, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}

	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.IdleTTL == 0 {
		c.IdleTTL = Duration(3 * time.Minute)
	}
	if c.Shards == 0 {
		c.Shards = 64
	}
	for i := range c.Routes {
		r := &c.Routes[i]
		if r.Name == "" {
			r.Name = strings.Trim(r.PathPrefix, "/")
		}
		if r.Key == "" {
			r.Key = "ip"
		}
		if r.Algorithm == "" {
			r.Algorithm = AlgorithmTokenBucket
		}
		if r.FailMode == "" {
			r.FailMode = FailOpen
		}
		if r.Implementation == "" {
			r.Implementation = ImplSharded
		}
	}
}

func (c *Config) validate() error {
	if len(c.Routes) == 0 {
		return fmt.Errorf("config has no routes")
	}
	if c.Shards < 0 {
		return fmt.Errorf("shards must be positive, got %d", c.Shards)
	}
	seen := make(map[string]bool)
	for i := range c.Routes {
		r := &c.Routes[i]
		if err := r.validate(); err != nil {
			return fmt.Errorf("route %q: %w", r.Name, err)
		}
		if seen[r.PathPrefix] {
			return fmt.Errorf("route %q: duplicate path_prefix %q", r.Name, r.PathPrefix)
		}
		seen[r.PathPrefix] = true
	}
	return nil
}

func (r *Route) validate() error {
	if !strings.HasPrefix(r.PathPrefix, "/") {
		return fmt.Errorf("path_prefix %q must start with /", r.PathPrefix)
	}
	u, err := url.Parse(r.Upstream)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("upstream %q must be an absolute http(s) URL", r.Upstream)
	}
	if r.Algorithm != AlgorithmTokenBucket {
		return fmt.Errorf("unknown algorithm %q (supported: %s)", r.Algorithm, AlgorithmTokenBucket)
	}
	if r.RatePerSec <= 0 {
		return fmt.Errorf("rate_per_sec must be > 0, got %v", r.RatePerSec)
	}
	if r.Burst < 1 {
		return fmt.Errorf("burst must be >= 1, got %d", r.Burst)
	}
	if r.FailMode != FailOpen && r.FailMode != FailClosed {
		return fmt.Errorf("fail_mode must be %q or %q, got %q", FailOpen, FailClosed, r.FailMode)
	}
	if r.Implementation != ImplSharded && r.Implementation != ImplMutex {
		return fmt.Errorf("implementation must be %q or %q, got %q", ImplSharded, ImplMutex, r.Implementation)
	}
	if r.Key != "ip" && !strings.HasPrefix(r.Key, "header:") {
		return fmt.Errorf(`key must be "ip" or "header:<Name>", got %q`, r.Key)
	}
	if strings.HasPrefix(r.Key, "header:") && strings.TrimPrefix(r.Key, "header:") == "" {
		return fmt.Errorf("key %q is missing the header name", r.Key)
	}
	return nil
}
