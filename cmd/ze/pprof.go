//go:build !tinygo && ze_core

// Design: docs/architecture/diagnostics/production-diagnostics.md -- localhost pprof profiling server (--pprof)

package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	_ "net/http/pprof" //nolint:gosec // pprof server only starts when --pprof flag is set
	"os"
	"time"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// startPprof validates the address and starts a pprof HTTP server through Ze's
// shared network listener so localhost binds 127.0.0.1 without consulting Go's
// resolver. Uses DefaultServeMux which net/http/pprof registers handlers on.
func startPprof(addr string) {
	if !isLocalhostPprof(addr) {
		fmt.Fprintf(os.Stderr, "error: --pprof must bind to localhost (e.g. 127.0.0.1:6060 or [::1]:6060), got %q\n", addr)
		os.Exit(1)
	}
	ln, err := listenPprof(context.Background(), addr)
	if err != nil {
		msg := opererr.Wrap(err, "pprof server could not listen on "+addr, "the --pprof HTTP listener failed to bind", "ze --pprof 127.0.0.1:6060 start")
		_, _ = os.Stderr.WriteString("error: " + msg.Error() + "\n")
		return
	}
	fmt.Fprintf(os.Stderr, "pprof server listening on %s\n", ln.Addr()) //nolint:gosec // stderr, not HTTP response
	srv := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != nil {
			msg := opererr.Wrap(err, "pprof server failed", "the pprof HTTP listener stopped serving", "ze doctor")
			_, _ = os.Stderr.WriteString("error: " + msg.Error() + "\n")
		}
	}()
}

// listenPprof opens the pprof listener through Ze's shared network.Listen so
// "localhost:<port>" binds 127.0.0.1:<port> without consulting Go's resolver.
func listenPprof(ctx context.Context, addr string) (net.Listener, error) {
	return network.Listen(ctx, "tcp", addr)
}

// isLocalhostPprof returns true if addr binds to a loopback address only.
// Rejects empty host (binds all interfaces), 0.0.0.0, and non-loopback addresses.
func isLocalhostPprof(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	// refuse-by-default: guards startPprof -- an unparsable host:port is refused as non-localhost
	if err != nil {
		return false
	}
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}
