// Design: docs/architecture/api/architecture.md -- a stop does not wait for a connection with no request

package network

import (
	"net"
	"net/http"
	"sync"
)

// unreadConnections holds the connections of one HTTP server that have not
// sent a whole request header yet. Safe for concurrent use.
type unreadConnections struct {
	mu       sync.Mutex
	stopping bool
	open     map[net.Conn]struct{}
}

// CloseUnreadOnShutdown makes srv.Shutdown close the connections that have not
// sent a request. net/http waits for such a connection until it is more than
// five seconds old, which is longer than the time a stopping ze allows, so one
// client that connects and says nothing would turn a clean stop into a failed
// one. A connection with a request in hand is still waited for.
//
// It takes srv.ConnState, which MUST be unset, and MUST be called before srv
// serves.
func CloseUnreadOnShutdown(srv *http.Server) {
	if srv.ConnState != nil {
		panic("BUG: network: CloseUnreadOnShutdown on a server that has a ConnState hook")
	}
	unread := &unreadConnections{open: make(map[net.Conn]struct{})}
	srv.ConnState = unread.observe
	srv.RegisterOnShutdown(unread.closeAll)
}

// observe follows one connection. net/http reports StateNew once, before it
// reads, and another state when the first request header is read or the
// connection ends.
func (u *unreadConnections) observe(conn net.Conn, state http.ConnState) {
	if state != http.StateNew {
		u.mu.Lock()
		delete(u.open, conn)
		u.mu.Unlock()
		return
	}
	u.mu.Lock()
	stopping := u.stopping
	if !stopping {
		u.open[conn] = struct{}{}
	}
	u.mu.Unlock()
	if stopping {
		conn.Close() //nolint:errcheck // the server is stopping and the client sent nothing to answer
	}
}

// closeAll closes every connection still unread, and makes observe close the
// ones the listener had already accepted.
func (u *unreadConnections) closeAll() {
	u.mu.Lock()
	u.stopping = true
	unread := u.open
	u.open = make(map[net.Conn]struct{})
	u.mu.Unlock()
	for conn := range unread {
		conn.Close() //nolint:errcheck // the server is stopping and the client sent nothing to answer
	}
}
