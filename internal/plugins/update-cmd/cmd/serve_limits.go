// Design: docs/architecture/appliance/self-update.md -- the update server
// Related: serve.go -- the standalone server
// Related: serve_daemon.go -- the server a daemon runs

package cmd

import (
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// What a client of the update server may hold. The server needs no login, and the
// one a daemon runs shares its file descriptors with BGP and the CLI. A download has
// no time limit, because an archive is large and a device can be far away.
const (
	updateServeHeaderMax = 5 * time.Second
	updateServeReadMax   = 10 * time.Second
	updateServeIdleMax   = 60 * time.Second
)

// newUpdateServer answers the HTTP server of handler. Its stop does not wait for a
// client that sent no request.
func newUpdateServer(handler http.Handler) *http.Server {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: updateServeHeaderMax,
		ReadTimeout:       updateServeReadMax,
		IdleTimeout:       updateServeIdleMax,
	}
	network.CloseUnreadOnShutdown(srv)
	return srv
}

// limitUpdateListener bounds the connections socket holds open, in all and for each
// source.
func limitUpdateListener(socket net.Listener) net.Listener {
	return sourceaccess.LimitListener(socket, sourceaccess.ServiceLimits(), func() {
		slog.Debug("update server: connection refused, too many are open")
	})
}
