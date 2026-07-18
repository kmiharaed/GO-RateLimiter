// Command echoserver is a trivial upstream for local gateway testing.
// It reports what it received, and can simulate slow upstreams.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"
)

func main() {
	listen := flag.String("listen", ":9000", "listen address")
	delay := flag.Duration("delay", 0, "artificial handling delay, e.g. 50ms")
	flag.Parse()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if *delay > 0 {
			time.Sleep(*delay)
		}
		fmt.Fprintf(w, "echo %s %s (from %s, forwarded-for %q)\n",
			r.Method, r.URL.Path, r.RemoteAddr, r.Header.Get("X-Forwarded-For"))
	})

	log.Printf("echoserver listening on %s (delay=%s)", *listen, *delay)
	log.Fatal(http.ListenAndServe(*listen, handler))
}
