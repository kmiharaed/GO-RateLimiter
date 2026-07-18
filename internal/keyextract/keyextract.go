// Package keyextract turns an incoming request into the string key a
// limiter buckets it under.
package keyextract

import (
	"fmt"
	"net"
	"net/http"
	"strings"
)

// Extractor derives a rate-limit key from a request. Extractors prefix
// their keys ("ip:", "key:") so an API key that happens to look like an
// IP can never collide with a real IP bucket.
type Extractor func(r *http.Request) string

// FromSpec builds an extractor from a config spec: "ip" or
// "header:<Name>". Header extraction falls back to the client IP when
// the header is absent, so anonymous clients still get limited instead
// of sharing one unlimited bucket.
func FromSpec(spec string, trustProxyHeader bool) (Extractor, error) {
	ip := IP(trustProxyHeader)
	switch {
	case spec == "ip":
		return ip, nil
	case strings.HasPrefix(spec, "header:"):
		name := strings.TrimPrefix(spec, "header:")
		if name == "" {
			return nil, fmt.Errorf("key spec %q is missing the header name", spec)
		}
		return Header(name, ip), nil
	default:
		return nil, fmt.Errorf("unknown key spec %q", spec)
	}
}

// IP keys clients by IP address. When trustProxyHeader is set, the
// first entry of X-Forwarded-For wins — only safe behind a proxy that
// overwrites the header.
func IP(trustProxyHeader bool) Extractor {
	return func(r *http.Request) string {
		if trustProxyHeader {
			if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
				if i := strings.IndexByte(xff, ','); i >= 0 {
					xff = xff[:i]
				}
				return "ip:" + strings.TrimSpace(xff)
			}
		}
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		return "ip:" + host
	}
}

// Header keys clients by a request header (e.g. X-API-Key), using
// fallback for requests without it.
func Header(name string, fallback Extractor) Extractor {
	return func(r *http.Request) string {
		if v := r.Header.Get(name); v != "" {
			return "key:" + v
		}
		return fallback(r)
	}
}
