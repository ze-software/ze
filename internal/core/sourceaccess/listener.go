// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: policy.go -- source checks and refusal counts

package sourceaccess

import (
	"net"
	"net/netip"
	"sync/atomic"
)

// Listener checks the transport peer before handing a socket to a service.
// Safe for concurrent use. Callers MUST use NewListener and never copy it.
type Listener struct {
	socket net.Listener
	policy atomic.Pointer[Policy]
	counts *Counters
}

// NewListener wraps one TCP listener. The caller MUST supply a live socket
// and the service's counters. A nil policy refuses every connection.
func NewListener(socket net.Listener, policy *Policy, counts *Counters) *Listener {
	l := &Listener{socket: socket, counts: counts}
	l.SetPolicy(policy)
	return l
}

// SetPolicy applies to subsequent admissions. Open sessions keep their sockets.
func (l *Listener) SetPolicy(p *Policy) { l.policy.Store(p) }

// Addr returns the local socket address.
func (l *Listener) Addr() net.Addr { return l.socket.Addr() }

// Close stops acceptance, including any pending Accept.
func (l *Listener) Close() error { return l.socket.Close() }

// Accept waits for an admitted connection or a listener error.
func (l *Listener) Accept() (net.Conn, error) {
	// Closing the underlying listener ends the loop even under continuous refusals.
	for {
		conn, err := l.socket.Accept()
		if err != nil {
			return nil, err
		}
		var src netip.Addr
		if peer, ok := conn.RemoteAddr().(*net.TCPAddr); ok && peer != nil {
			src = peer.AddrPort().Addr()
		}
		if l.counts.Admit(l.policy.Load(), src) {
			return conn, nil
		}
		// A refused socket is already counted. A peer reset during close
		// cannot be retried and must not stop the service's accept loop.
		_ = conn.Close() //nolint:errcheck // The refused connection cannot be reused.
	}
}
