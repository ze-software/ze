// Design: docs/architecture/core-design.md -- TCP listener management and the outbound dial
// Related: rfc4271_test.go -- the port a peer is keyed on
// Related: session_connection.go -- Session.Connect, the dial
// Related: reactor_peers.go -- listenPortFor, the listen port
// RFC: standards/rfc/short/rfc4271.md -- Section 8.2.1, TCP port 179

package reactor

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
)

// tcpPortWait bounds the wait for the started reactor to dial.
const tcpPortWait = 10 * time.Second

// socketRequest is one dial or listen the reactor asked its network seam for.
type socketRequest struct {
	network string
	address string
}

// requestedDialer reports each requested dial and then holds it until the peer
// stops, so it opens no socket.
type requestedDialer struct{ requests chan socketRequest }

func (d requestedDialer) DialContext(ctx context.Context, transport, address string) (net.Conn, error) {
	select {
	case d.requests <- socketRequest{network: transport, address: address}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// requestedListeners records each requested listen and binds a spare loopback
// port in its place, so the test needs no privilege. The reactor calls it only
// inside StartWithContext, so a test MUST read requests after that call returned.
type requestedListeners struct{ requests []socketRequest }

func (f *requestedListeners) Listen(ctx context.Context, transport, address string) (net.Listener, error) {
	f.requests = append(f.requests, socketRequest{network: transport, address: address})
	return (network.RealListenerFactory{}).Listen(ctx, "tcp", "127.0.0.1:0")
}

// startWithoutPorts starts a reactor holding one peer read from a configuration
// that names no port, on a reactor configuration that names none either.
func startWithoutPorts(t *testing.T, remote, local map[string]any, dialer network.Dialer, listeners network.ListenerFactory) {
	t.Helper()
	settings, err := parsePeerFromTree("edge", map[string]any{
		"connection": map[string]any{"remote": remote, "local": local},
		"session":    map[string]any{"asn": map[string]any{"remote": "65001"}},
	}, 65000, 0x01020304)
	require.NoError(t, err)

	r := New(&Config{LocalAS: 65000, RouterID: 0x01020304, Standalone: true})
	r.SetDialer(dialer)
	r.SetListenerFactory(listeners)
	require.NoError(t, r.AddPeer(settings))
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })
}

// TestRFC4271PeerWithoutPortIsDialedOn179 starts a reactor whose only peer is
// one Ze dials, and reads the endpoint the dialer is asked for.
//
// RFC 4271 Section 8.2.1: "A BGP implementation MUST connect to and listen on TCP port 179 for
// incoming connections in addition to trying to connect to peers."
//
// VALIDATES: the dial goes to TCP port 179 of the peer's address.
// PREVENTS: a default port that keys the peer and never reaches the dial.
//
// RFC requirement: RFC4271-8.2.1-2 positive -- a started reactor whose peer has no configured
// port asks its dialer for TCP port 179 at the peer's address. The dialer stands in for the
// socket (internal/component/bgp/reactor/session_connection.go, Session.Connect).
func TestRFC4271PeerWithoutPortIsDialedOn179(t *testing.T) {
	dialer := requestedDialer{requests: make(chan socketRequest, 1)}
	listeners := &requestedListeners{}
	startWithoutPorts(t,
		map[string]any{"ip": "192.0.2.1"},
		map[string]any{"ip": "auto", "accept": "false"},
		dialer, listeners)

	select {
	case got := <-dialer.requests:
		assert.Equal(t, socketRequest{network: "tcp", address: "192.0.2.1:179"}, got)
	case <-time.After(tcpPortWait):
		require.FailNow(t, "the started reactor never dialed its peer")
	}
}

// TestRFC4271ListensOn179ByDefault starts a reactor whose only peer is one Ze
// answers, and reads the endpoint the listener factory is asked for.
//
// RFC 4271 Section 8.2.1: "A BGP implementation MUST connect to and listen on TCP port 179 for
// incoming connections in addition to trying to connect to peers."
//
// VALIDATES: the reactor asks for one listener, on TCP port 179 of the peer's local address.
// PREVENTS: a default port that keys the peer and never reaches the listener.
//
// RFC requirement: RFC4271-8.2.1-2 positive -- a started reactor with no configured port asks its
// listener factory for TCP port 179 at the local address of a peer it accepts. The factory binds a
// spare port in its place (internal/component/bgp/reactor/reactor_peers.go, listenPortFor).
func TestRFC4271ListensOn179ByDefault(t *testing.T) {
	dialer := requestedDialer{requests: make(chan socketRequest, 1)}
	listeners := &requestedListeners{}
	startWithoutPorts(t,
		map[string]any{"ip": "192.0.2.1", "connect": "false"},
		map[string]any{"ip": "127.0.0.1"},
		dialer, listeners)

	assert.Equal(t, []socketRequest{{network: "tcp", address: "127.0.0.1:179"}}, listeners.requests)
}
