// Design: docs/architecture/testing/interop.md -- minimal runnable hello container fixture

// Command hello is the minimal HTTP greeting server used by container
// registry interop tests. It is static, imports only the Go standard library,
// listens on PORT (default 8080), answers HTTP 200 "hello\n" on GET /, and
// shuts down cleanly on SIGINT or SIGTERM.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const (
	defaultPort       = "8080"
	greeting          = "hello\n"
	readHeaderTimeout = 5 * time.Second
	shutdownTimeout   = 5 * time.Second
)

func reportError(prefix string, err error) {
	_, _ = os.Stderr.WriteString(prefix + err.Error() + "\n")
}

func waitForShutdown(ctx context.Context, srv *http.Server, done chan<- struct{}) {
	defer close(done)
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.Canceled) {
		reportError("hello server shutdown error: ", err)
	}
}

func run() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if _, err := w.Write([]byte(greeting)); err != nil {
			reportError("hello server write error: ", err)
		}
	})
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: readHeaderTimeout,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	done := make(chan struct{})
	go waitForShutdown(ctx, srv, done)

	err := srv.ListenAndServe()
	stop()
	<-done
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		reportError("hello server failed: ", err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(run())
}
