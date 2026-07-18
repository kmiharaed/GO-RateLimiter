package config

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const validYAML = `
listen: ":8081"
idle_ttl: 5m
routes:
  - name: api
    path_prefix: /api/
    upstream: http://localhost:9000
    key: header:X-API-Key
    rate_per_sec: 20
    burst: 40
    fail_mode: closed
    implementation: mutex
`

func TestParseValid(t *testing.T) {
	cfg, err := Parse([]byte(validYAML))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Listen != ":8081" {
		t.Errorf("Listen = %q, want :8081", cfg.Listen)
	}
	if time.Duration(cfg.IdleTTL) != 5*time.Minute {
		t.Errorf("IdleTTL = %v, want 5m", time.Duration(cfg.IdleTTL))
	}
	if cfg.Shards != 64 {
		t.Errorf("Shards = %d, want default 64", cfg.Shards)
	}
	r := cfg.Routes[0]
	if r.Algorithm != AlgorithmTokenBucket {
		t.Errorf("Algorithm = %q, want default %q", r.Algorithm, AlgorithmTokenBucket)
	}
	if r.FailMode != FailClosed {
		t.Errorf("FailMode = %q, want closed", r.FailMode)
	}
	if r.Implementation != ImplMutex {
		t.Errorf("Implementation = %q, want mutex", r.Implementation)
	}
}

func TestParseDefaults(t *testing.T) {
	cfg, err := Parse([]byte(`
routes:
  - path_prefix: /api/
    upstream: http://localhost:9000
    rate_per_sec: 1
    burst: 1
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Listen != ":8080" {
		t.Errorf("Listen = %q, want default :8080", cfg.Listen)
	}
	r := cfg.Routes[0]
	if r.Name != "api" {
		t.Errorf("Name = %q, want derived name api", r.Name)
	}
	if r.Key != "ip" {
		t.Errorf("Key = %q, want default ip", r.Key)
	}
	if r.FailMode != FailOpen {
		t.Errorf("FailMode = %q, want default open", r.FailMode)
	}
	if r.Implementation != ImplSharded {
		t.Errorf("Implementation = %q, want default sharded", r.Implementation)
	}
}

func TestParseErrors(t *testing.T) {
	base := `
routes:
  - path_prefix: %s
    upstream: %s
    algorithm: %s
    rate_per_sec: %s
    burst: %s
`
	cases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{"no routes", `listen: ":8080"`, "no routes"},
		{"unknown field", "unknown_knob: true\n" + validYAML, "field unknown_knob not found"},
		{"bad prefix", yamlRoute(base, "api", "http://x", AlgorithmTokenBucket, "1", "1"), "must start with /"},
		{"relative upstream", yamlRoute(base, "/api/", "localhost:9000", AlgorithmTokenBucket, "1", "1"), "absolute http(s) URL"},
		{"unknown algorithm", yamlRoute(base, "/api/", "http://x", "leaky_bucket", "1", "1"), "unknown algorithm"},
		{"zero rate", yamlRoute(base, "/api/", "http://x", AlgorithmTokenBucket, "0", "1"), "rate_per_sec"},
		{"zero burst", yamlRoute(base, "/api/", "http://x", AlgorithmTokenBucket, "1", "0"), "burst"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.yaml))
			if err == nil {
				t.Fatal("Parse succeeded, want error")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestDuplicatePrefixRejected(t *testing.T) {
	_, err := Parse([]byte(`
routes:
  - path_prefix: /api/
    upstream: http://a
    rate_per_sec: 1
    burst: 1
  - path_prefix: /api/
    upstream: http://b
    rate_per_sec: 1
    burst: 1
`))
	if err == nil || !strings.Contains(err.Error(), "duplicate path_prefix") {
		t.Fatalf("err = %v, want duplicate path_prefix error", err)
	}
}

func yamlRoute(format, prefix, upstream, algo, rate, burst string) string {
	return fmt.Sprintf(format, prefix, upstream, algo, rate, burst)
}
