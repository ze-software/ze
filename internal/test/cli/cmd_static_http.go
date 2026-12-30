// Design: docs/architecture/testing/runner-architecture.md -- le mock httpd static HTTP fixture server

package cli

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// CmdStaticHTTP is the harness command `le mock httpd`, registered by
// internal/le/mock/httpd. It answers the process exit code.
func CmdStaticHTTP(args []string) int {
	flags := flag.NewFlagSet("httpd", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	bind := flags.String("bind", "127.0.0.1:8080", "listen address")
	directory := flags.String("directory", ".", "directory to serve")
	peerLog := flags.String("peer-log", "", "append '<remote-ip> <path>' for every request to this file")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "httpd: unexpected positional arguments")
		return 2
	}
	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(context.Background(), "tcp", *bind)
	if err != nil {
		fmt.Fprintf(os.Stderr, "httpd: listen: %v\n", err)
		return 1
	}
	var ready textbuf.Buffer
	ready.WriteString("httpd: listening on ")
	ready.WriteString(listener.Addr().String())
	ready.WriteByte('\n')
	_, _ = os.Stderr.Write(ready.Bytes())
	handler := http.FileServer(http.Dir(*directory))
	if *peerLog != "" {
		handler = wrapStaticHTTPPeerLog(handler, *peerLog)
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "httpd: serve: %v\n", err)
		return 1
	}
	return 0
}

func wrapStaticHTTPPeerLog(next http.Handler, path string) http.Handler {
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		var line textbuf.Buffer
		line.WriteString(host)
		line.WriteByte(' ')
		line.WriteString(r.URL.Path)
		line.WriteByte('\n')
		mu.Lock()
		if f, openErr := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); openErr == nil { //nolint:gosec // test harness -peer-log path; cliio:allow test harness appends peer requests to a file path, never stdout
			_, _ = f.Write(line.Bytes())
			_ = f.Close()
		}
		mu.Unlock()
		next.ServeHTTP(w, r)
	})
}
