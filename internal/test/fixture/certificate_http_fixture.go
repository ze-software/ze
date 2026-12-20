// Design: docs/functional-tests.md -- IPsec tests, the HTTP server a Hash and URL certificate is fetched from
// Related: register_certificate_http.go -- the registration of this server

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	certificateHTTPUsage = "usage: ipsec/certificate-http <address:port> <log> <file> [<file>...]"
	// certificateHTTPHeaderTimeout bounds how long a client may hold a
	// connection without sending its request.
	certificateHTTPHeaderTimeout = 10 * time.Second
)

// certificateHTTP serves each file under its own name and records every GET.
// Safe for concurrent use.
type certificateHTTP struct {
	files map[string][]byte

	mu     sync.Mutex
	log    io.Writer
	logErr error
}

func (s *certificateHTTP) record(target string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := io.WriteString(s.log, "GET "+target+"\n"); err != nil {
		s.logErr = errors.Join(s.logErr, err)
		return err
	}
	return nil
}

func (s *certificateHTTP) logFailure() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.logErr
}

func (s *certificateHTTP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusNotImplemented)
		return
	}
	// The log is written before the answer, so a client that has its
	// certificate is already in it.
	if err := s.record(r.RequestURI); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	body, served := s.files[r.RequestURI]
	if !served {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/pkix-cert")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body) //nolint:errcheck // a client that left has no verdict here; the log holds its request
}

// certificateHTTPDriver implements `le test fixture ipsec/certificate-http`. It
// prints CERT_HTTP_READY once its port is bound, and serves until it is stopped.
func certificateHTTPDriver(ctx context.Context, args []string) error {
	if len(args) < 3 {
		return errors.New(certificateHTTPUsage)
	}
	address, logPath := args[0], args[1]
	server := &certificateHTTP{files: make(map[string][]byte)}
	for _, file := range args[2:] {
		body, err := os.ReadFile(file) //nolint:gosec // the .ci names a file of its own work directory
		if err != nil {
			return fmt.Errorf("read a certificate to serve: %w", err)
		}
		if len(body) == 0 {
			return fmt.Errorf("%s is empty", file)
		}
		server.files["/"+filepath.Base(file)] = body
	}
	log, err := os.Create(logPath) //nolint:gosec // the .ci names a file of its own work directory
	if err != nil {
		return fmt.Errorf("create the request log: %w", err)
	}
	server.log = log
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return errors.Join(fmt.Errorf("listen on %s: %w", address, err), log.Close())
	}
	httpServer := &http.Server{Handler: server, ReadHeaderTimeout: certificateHTTPHeaderTimeout}
	stop := context.AfterFunc(ctx, func() {
		httpServer.Close() //nolint:errcheck // Serve answers the end of the listener below
	})
	defer stop()

	var tb textbuf.Buffer
	if err := tb.Str("CERT_HTTP_READY ").Str(address).Byte('\n').StdOut(); err != nil {
		return errors.Join(err, listener.Close(), log.Close())
	}
	serveErr := httpServer.Serve(listener)
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	return errors.Join(serveErr, server.logFailure(), log.Close())
}
