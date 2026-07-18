// Package proxy builds the reverse-proxy handlers that forward allowed
// requests to upstreams.
package proxy

import (
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
)

// New returns a reverse proxy for target. The request keeps its path;
// scheme/host are rewritten to the upstream, and standard X-Forwarded-*
// headers are set. Upstream failures surface as 502 instead of the
// default stack-trace-in-the-log behavior.
func New(target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.SetXForwarded()
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.Error("upstream request failed", "upstream", target.String(), "path", r.URL.Path, "error", err)
			http.Error(w, "upstream unavailable", http.StatusBadGateway)
		},
	}
}
