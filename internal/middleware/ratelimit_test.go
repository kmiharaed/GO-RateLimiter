package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/kmiharaed/GO-RateLimiter/internal/keyextract"
	"github.com/kmiharaed/GO-RateLimiter/internal/limiter"
)

// stubLimiter returns a scripted decision or error for every call.
type stubLimiter struct {
	d   limiter.Decision
	err error
}

func (s stubLimiter) Allow(context.Context, string) (limiter.Decision, error) {
	return s.d, s.err
}

func keyByIP(r *http.Request) string { return keyextract.IP(false)(r) }

func serve(t *testing.T, l limiter.Limiter, failClosed bool) (*httptest.ResponseRecorder, bool) {
	t.Helper()
	upstreamCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalled = true
		w.WriteHeader(http.StatusOK)
	})

	h := RateLimit(l, keyByIP, failClosed, next)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	return rec, upstreamCalled
}

func TestAllowedSetsHeaders(t *testing.T) {
	reset := time.Date(2026, 7, 18, 12, 0, 0, 0, time.UTC)
	rec, upstreamCalled := serve(t, stubLimiter{d: limiter.Decision{
		Allowed: true, Limit: 40, Remaining: 39, ResetAt: reset,
	}}, false)

	if rec.Code != http.StatusOK || !upstreamCalled {
		t.Fatalf("status = %d, upstreamCalled = %v; want 200 and true", rec.Code, upstreamCalled)
	}
	for header, want := range map[string]string{
		"X-RateLimit-Limit":     "40",
		"X-RateLimit-Remaining": "39",
		"X-RateLimit-Reset":     strconv.FormatInt(reset.Unix(), 10),
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestDeniedReturns429(t *testing.T) {
	rec, upstreamCalled := serve(t, stubLimiter{d: limiter.Decision{
		Allowed: false, Limit: 5, Remaining: 0, RetryAfter: 1500 * time.Millisecond,
	}}, false)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
	if upstreamCalled {
		t.Fatal("upstream was called for a denied request")
	}
	// 1.5s must round *up*: telling the client 1s invites a retry that
	// will still be limited.
	if got := rec.Header().Get("Retry-After"); got != "2" {
		t.Errorf("Retry-After = %q, want 2", got)
	}
}

func TestLimiterErrorFailOpen(t *testing.T) {
	rec, upstreamCalled := serve(t, stubLimiter{err: errors.New("redis down")}, false)

	if rec.Code != http.StatusOK || !upstreamCalled {
		t.Fatalf("fail-open: status = %d, upstreamCalled = %v; want 200 and true", rec.Code, upstreamCalled)
	}
	if rec.Header().Get("X-RateLimit-Degraded") != "true" {
		t.Error("fail-open response should be marked degraded")
	}
}

func TestLimiterErrorFailClosed(t *testing.T) {
	rec, upstreamCalled := serve(t, stubLimiter{err: errors.New("redis down")}, true)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("fail-closed: status = %d, want 503", rec.Code)
	}
	if upstreamCalled {
		t.Fatal("fail-closed: upstream was called")
	}
}
