// Design: docs/architecture/appliance/self-update.md -- the update server
// Related: serve_limits.go -- what a client may hold

package cmd

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: the update server closes a connection whose request body never ends.
// PREVENTS: clients that need no login holding the daemon's file descriptors.
func TestUpdateServerEndsAStalledRequest(t *testing.T) {
	socket, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // test listener
	if err != nil {
		t.Fatal(err)
	}
	server := newUpdateServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err == nil {
			t.Error("a body that never ended was read to its end")
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	if server.IdleTimeout == 0 || server.ReadTimeout == 0 {
		t.Fatal("a silent client has no time limit")
	}
	server.ReadTimeout = 100 * time.Millisecond
	t.Cleanup(func() { _ = server.Close() })
	go server.Serve(limitUpdateListener(socket)) //nolint:errcheck,goroutine // ends with Close

	conn, err := net.Dial("tcp", socket.Addr().String()) //nolint:noctx // test client
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := io.Copy(conn, strings.NewReader("POST / HTTP/1.1\r\nHost: ze\r\nContent-Length: 10\r\n\r\nabc")); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(conn); err != nil {
		t.Errorf("the server kept the stalled connection: %v", err)
	}
}

// VALIDATES: a stop of the update server closes a connection that sent nothing.
// PREVENTS: one silent client making the stop of the daemon fail.
func TestUpdateServerStopsWithASilentConnection(t *testing.T) {
	socket, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // test listener
	if err != nil {
		t.Fatal(err)
	}
	server := newUpdateServer(http.NotFoundHandler())
	taken := make(chan struct{})
	observe := server.ConnState
	server.ConnState = func(conn net.Conn, state http.ConnState) {
		if observe != nil {
			observe(conn, state)
		}
		if state == http.StateNew {
			close(taken)
		}
	}
	t.Cleanup(func() { _ = server.Close() })
	go server.Serve(limitUpdateListener(socket)) //nolint:errcheck,goroutine // ends with Close

	conn, err := net.Dial("tcp", socket.Addr().String()) //nolint:noctx // test client
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	<-taken

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		t.Errorf("the stop waits for a client that sent nothing: %v", err)
	}
}

// VALIDATES: a connection past the limit is closed, and the server goes on.
// PREVENTS: a refused connection ending the daemon.
func TestUpdateServerRefusesPastItsLimit(t *testing.T) {
	arrived := make(chan net.Conn)
	accepted := make(chan net.Conn)
	limited := limitUpdateListener(&queuedListener{arrived: arrived})
	go func() { //nolint:goroutine // ends when arrived closes
		defer close(accepted)
		for {
			conn, err := limited.Accept()
			if err != nil {
				return
			}
			accepted <- conn
		}
	}()
	limit := sourceaccess.ServiceLimits().PerSource
	for range limit {
		arrived <- &sourcedConn{from: "192.0.2.1:1"}
		<-accepted
	}
	refused := &sourcedConn{from: "192.0.2.1:2"}
	arrived <- refused
	arrived <- &sourcedConn{from: "192.0.2.2:1"}
	if next := <-accepted; next.RemoteAddr().String() != "192.0.2.2:1" {
		t.Errorf("accepted %s past the limit", next.RemoteAddr())
	}
	if !refused.closed {
		t.Error("the refused connection stays open")
	}
	close(arrived)
}

type queuedListener struct {
	net.Listener
	arrived chan net.Conn
}

func (l *queuedListener) Accept() (net.Conn, error) {
	conn, more := <-l.arrived
	if !more {
		return nil, net.ErrClosed
	}
	return conn, nil
}

type sourcedConn struct {
	net.Conn
	from   string
	closed bool
}

func (c *sourcedConn) RemoteAddr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.MustParseAddrPort(c.from))
}

func (c *sourcedConn) Close() error {
	c.closed = true
	return nil
}
