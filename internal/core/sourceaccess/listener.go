// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: policy.go -- source checks and refusal counts
// Related: limit.go -- how many connections a listener and a source can hold

package sourceaccess

import (
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
)

// Listener checks the transport peer before handing a socket to a service.
// Safe for concurrent use. Callers MUST use NewListener and never copy it.
type Listener struct {
	socket net.Listener
	policy atomic.Pointer[Policy]
	counts *Counters
	// places bounds the open connections, or is nil for a listener with no bound.
	places *places
}

// NewListener wraps one TCP listener. The caller MUST supply a live socket
// and the service's counters. A nil policy refuses every connection. The
// listener holds a bounded number of connections, in all and for each source.
func NewListener(socket net.Listener, policy *Policy, counts *Counters) *Listener {
	l := NewUnboundedListener(socket, policy, counts)
	l.places = &places{}
	return l
}

// NewUnboundedListener is NewListener with no bound on the open connections. It
// is for a listener whose valid clients can be many and share one source, such as
// a fleet of devices behind one NAT address, and that bounds the connections that
// did not log in by itself.
func NewUnboundedListener(socket net.Listener, policy *Policy, counts *Counters) *Listener {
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
			placed, ok := l.place(conn, src)
			if ok {
				return placed, nil
			}
		}
		// A refused socket is already counted. A peer reset during close
		// cannot be retried and must not stop the service's accept loop.
		_ = conn.Close() //nolint:errcheck // The refused connection cannot be reused.
	}
}

// place claims a place for an admitted connection. It answers false, and counts
// the refusal, when the listener or the source has none left.
func (l *Listener) place(conn net.Conn, src netip.Addr) (net.Conn, bool) {
	if l.places == nil {
		return conn, true
	}
	reason, taken := l.places.take(src)
	if !taken {
		l.counts.overLimit(reason)
		return nil, false
	}
	return &placedConn{Conn: conn, give: sync.OnceFunc(func() { l.places.give(src) })}, true
}
