package keyextract

import (
	"net/http/httptest"
	"testing"
)

func TestIP(t *testing.T) {
	extract := IP(false)

	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "203.0.113.7:51234"
	if got := extract(r); got != "ip:203.0.113.7" {
		t.Errorf("IP = %q, want ip:203.0.113.7", got)
	}

	// X-Forwarded-For must be ignored when the proxy header is not
	// trusted — it is client-controlled.
	r.Header.Set("X-Forwarded-For", "198.51.100.1")
	if got := extract(r); got != "ip:203.0.113.7" {
		t.Errorf("untrusted XFF: got %q, want ip:203.0.113.7", got)
	}
}

func TestIPTrustedForwarded(t *testing.T) {
	extract := IP(true)

	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.1:1234"
	r.Header.Set("X-Forwarded-For", "198.51.100.1, 10.0.0.1")
	if got := extract(r); got != "ip:198.51.100.1" {
		t.Errorf("trusted XFF: got %q, want ip:198.51.100.1", got)
	}

	// Without the header, fall back to RemoteAddr.
	r.Header.Del("X-Forwarded-For")
	if got := extract(r); got != "ip:10.0.0.1" {
		t.Errorf("no XFF: got %q, want ip:10.0.0.1", got)
	}
}

func TestHeaderWithFallback(t *testing.T) {
	extract, err := FromSpec("header:X-API-Key", false)
	if err != nil {
		t.Fatalf("FromSpec: %v", err)
	}

	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "203.0.113.7:51234"
	r.Header.Set("X-API-Key", "secret-123")
	if got := extract(r); got != "key:secret-123" {
		t.Errorf("with header: got %q, want key:secret-123", got)
	}

	r.Header.Del("X-API-Key")
	if got := extract(r); got != "ip:203.0.113.7" {
		t.Errorf("without header: got %q, want IP fallback", got)
	}
}

func TestFromSpecErrors(t *testing.T) {
	for _, spec := range []string{"", "jwt", "header:"} {
		if _, err := FromSpec(spec, false); err == nil {
			t.Errorf("FromSpec(%q) succeeded, want error", spec)
		}
	}
}
