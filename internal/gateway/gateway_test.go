package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kmiharaed/GO-RateLimiter/internal/config"
)

// TestEndToEnd runs a real upstream behind a real gateway: burst
// requests through, expect exactly `burst` forwarded and the rest 429.
func TestEndToEnd(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "upstream saw %s", r.URL.Path)
	}))
	defer upstream.Close()

	cfg, err := config.Parse([]byte(fmt.Sprintf(`
routes:
  - name: api
    path_prefix: /api/
    upstream: %s
    key: ip
    rate_per_sec: 0.001
    burst: 3
`, upstream.URL)))
	if err != nil {
		t.Fatalf("config: %v", err)
	}

	gw, err := New(cfg)
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	defer gw.Close()

	gwSrv := httptest.NewServer(gw)
	defer gwSrv.Close()

	var statuses []int
	for i := 0; i < 5; i++ {
		resp, err := http.Get(gwSrv.URL + "/api/things")
		if err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		statuses = append(statuses, resp.StatusCode)

		if i == 0 {
			if string(body) != "upstream saw /api/things" {
				t.Errorf("body = %q, want proxied upstream response", body)
			}
			if got := resp.Header.Get("X-RateLimit-Limit"); got != "3" {
				t.Errorf("X-RateLimit-Limit = %q, want 3", got)
			}
		}
	}

	want := []int{200, 200, 200, 429, 429}
	for i, s := range statuses {
		if s != want[i] {
			t.Fatalf("statuses = %v, want %v", statuses, want)
		}
	}
}

func TestUnknownRouteIs404(t *testing.T) {
	cfg, err := config.Parse([]byte(`
routes:
  - path_prefix: /api/
    upstream: http://localhost:9
    rate_per_sec: 1
    burst: 1
`))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	gw, err := New(cfg)
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	defer gw.Close()

	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest("GET", "/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for unrouted path", rec.Code)
	}
}

func TestHealthz(t *testing.T) {
	cfg, err := config.Parse([]byte(`
routes:
  - path_prefix: /api/
    upstream: http://localhost:9
    rate_per_sec: 1
    burst: 1
`))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	gw, err := New(cfg)
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	defer gw.Close()

	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest("GET", "/__rategate/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", rec.Code)
	}
}
